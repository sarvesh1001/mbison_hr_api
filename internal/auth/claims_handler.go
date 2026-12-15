package auth

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type ClaimsHookHandler struct {
	db             *db.Client
	internalSecret string
}

func NewClaimsHookHandler(dbClient *db.Client, internalSecret string) *ClaimsHookHandler {
	return &ClaimsHookHandler{db: dbClient, internalSecret: internalSecret}
}

type appClaimsReq struct {
	AppCode        string    `json:"app_code"`
	CompanyID      int64     `json:"company_id"`
	CompanyUUID    uuid.UUID `json:"company_uuid"`
	UserID         uuid.UUID `json:"user_id"`
	Username       string    `json:"username"`
	IsCompanyOwner bool      `json:"is_company_owner"`
}

type appClaimsResp struct {
	Allowed           bool     `json:"allowed"`
	DenyCode          string   `json:"deny_code,omitempty"`
	DenyMessage       string   `json:"deny_message,omitempty"`
	RoleName          string   `json:"role_name,omitempty"`
	RoleType          int      `json:"role_type,omitempty"`
	Mask              uint64   `json:"mask,omitempty"`
	PrimaryLocationID int64    `json:"primary_location_id,omitempty"`
	LocationScope     string   `json:"location_scope,omitempty"`
	Permissions       []string `json:"permissions,omitempty"`
}

func (h *ClaimsHookHandler) ResolveClaims(w http.ResponseWriter, r *http.Request) {
	if h.internalSecret == "" ||
		subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Internal-Secret")), []byte(h.internalSecret)) != 1 {
		writeJSON(w, http.StatusUnauthorized, appClaimsResp{Allowed: false, DenyCode: "UNAUTHORIZED"})
		return
	}

	var req appClaimsReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, appClaimsResp{Allowed: false, DenyCode: "INVALID_BODY"})
		return
	}

	var (
		compStatus        string
		periodEnd         *time.Time
		graceEndsAt       *time.Time
	)
	err := h.db.DBTX().QueryRow(r.Context(), `
		SELECT status, COALESCE(current_period_end, trial_ends_at), grace_period_ends_at
		FROM hr_companies WHERE company_id = $1
	`, req.CompanyID).Scan(&compStatus, &periodEnd, &graceEndsAt)

	if errors.Is(err, pgx.ErrNoRows) {
		// Company hasn't activated HR yet.
		// Allow only the Company Owner to log in with onboarding permission!
		if req.IsCompanyOwner {
			m := PermHROnboardingManage
			writeJSON(w, http.StatusOK, appClaimsResp{
				Allowed:     true,
				RoleName:    "hr_onboarding",
				RoleType:    4,
				Mask:        uint64(m),
				LocationScope: "all",
				Permissions: NamesFromMask(m),
			})
			return
		}
		writeJSON(w, http.StatusForbidden, appClaimsResp{
			Allowed:     false,
			DenyCode:    "HR_NOT_ACTIVATED",
			DenyMessage: "HR & Attendance is not activated for your company yet.",
		})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, appClaimsResp{Allowed: false, DenyCode: "INTERNAL_ERROR"})
		return
	}

	if compStatus == "suspended" || compStatus == "closed" || compStatus == "expired" ||
		(compStatus == "trial" && periodEnd != nil && time.Now().UTC().After(*periodEnd)) ||
		(compStatus == "past_due" && graceEndsAt != nil && time.Now().UTC().After(*graceEndsAt)) {
		writeJSON(w, http.StatusForbidden, appClaimsResp{
			Allowed:     false,
			DenyCode:    "HR_SUBSCRIPTION_EXPIRED",
			DenyMessage: "HR subscription is inactive or expired.",
		})
		return
	}

	var (
		roleID        uuid.UUID
		roleName      string
		roleType      int
		primaryLocID  int64
		locScope      string
		isActive      bool
	)
	err = h.db.DBTX().QueryRow(r.Context(), `
		SELECT r.role_id, r.role_name, r.role_type, COALESCE(u.primary_location_id, 0), u.location_access_scope, u.is_active
		FROM hr_users u
		JOIN hr_roles r ON r.role_id = u.role_id
		WHERE u.company_id = $1 AND u.user_id = $2
	`, req.CompanyID, req.UserID).Scan(&roleID, &roleName, &roleType, &primaryLocID, &locScope, &isActive)

	if errors.Is(err, pgx.ErrNoRows) || !isActive {
		writeJSON(w, http.StatusForbidden, appClaimsResp{
			Allowed:     false,
			DenyCode:    "NO_HR_ACCESS",
			DenyMessage: "You do not have permission to access the HR module.",
		})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, appClaimsResp{Allowed: false, DenyCode: "INTERNAL_ERROR"})
		return
	}

	rows, err := h.db.DBTX().Query(r.Context(), `
		SELECT p.bit_index
		FROM hr_role_permissions rp
		JOIN hr_permissions p ON p.permission_id = rp.permission_id
		WHERE rp.role_id = $1
	`, roleID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, appClaimsResp{Allowed: false, DenyCode: "INTERNAL_ERROR"})
		return
	}
	defer rows.Close()

	var mask Mask
	for rows.Next() {
		var bit int
		if err := rows.Scan(&bit); err == nil && bit >= 0 && bit < 64 {
			mask |= Mask(1) << uint(bit)
		}
	}

	writeJSON(w, http.StatusOK, appClaimsResp{
		Allowed:           true,
		RoleName:          roleName,
		RoleType:          roleType,
		Mask:              uint64(mask),
		PrimaryLocationID: primaryLocID,
		LocationScope:     locScope,
		Permissions:       NamesFromMask(mask),
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
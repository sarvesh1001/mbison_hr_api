package adapters

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/bhavikachhabra/mbison-hr-api/internal/apperr"
	"github.com/bhavikachhabra/mbison-hr-api/internal/attendance/devices"
	"github.com/bhavikachhabra/mbison-hr-api/internal/attendance/ingest"
	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type KioskHandler struct {
	db      *db.Client
	ingest  *ingest.Service
	devices *devices.Service
}

func NewKioskHandler(dbClient *db.Client, ing *ingest.Service, dev *devices.Service) *KioskHandler {
	return &KioskHandler{db: dbClient, ingest: ing, devices: dev}
}

func (h *KioskHandler) RegisterDeviceRoutes(r chi.Router) {
	r.Post("/events/punch", h.devicePunch)
	r.Post("/heartbeat", h.heartbeat)
	r.Post("/biometric/enroll", h.enrollFace)
	r.Post("/biometric/sync", h.syncEmbeddings)
}

func (h *KioskHandler) RegisterUserRoutes(r chi.Router) {
	r.With(auth.RequirePermission(auth.PermAttendanceSelfPunch)).Post("/self/punch", h.selfPunch)
}

type devicePunchReq struct {
	EmployeeID       *uuid.UUID `json:"employee_id,omitempty"`
	DeviceUserCode   string     `json:"device_user_code,omitempty"` // biometric code, PIN or QR code
	EventType        string     `json:"event_type"`                 // punch, check_in, check_out
	VerificationMode string     `json:"verification_mode"`          // face, fingerprint, pin, qr
	EventTime        *time.Time `json:"event_time,omitempty"`
	LivenessScore    *float64   `json:"liveness_score,omitempty"`
	SnapshotURL      *string    `json:"snapshot_url,omitempty"`
	ClientEventID    string     `json:"client_event_id,omitempty"`
}

func (h *KioskHandler) devicePunch(w http.ResponseWriter, r *http.Request) {
	dc, ok := devices.DeviceFromContext(r.Context())
	if !ok {
		writeErr(w, apperr.Unauthorized("UNAUTHENTICATED", "device auth required"))
		return
	}
	var req devicePunchReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, apperr.Validation("INVALID_BODY", "invalid JSON"))
		return
	}
	t := time.Now().UTC()
	if req.EventTime != nil {
		t = *req.EventTime
	}
	res, err := h.ingest.Ingest(r.Context(), ingest.PunchInput{
		CompanyID:        dc.CompanyID,
		EmployeeID:       req.EmployeeID,
		DeviceUserCode:   req.DeviceUserCode,
		DeviceID:         &dc.DeviceID,
		WorkLocationID:   dc.WorkLocationID,
		SourceType:       dc.SourceType, // android_kiosk or usb_fingerprint
		VerificationMode: req.VerificationMode,
		EventType:        req.EventType,
		EventTime:        t,
		LivenessScore:    req.LivenessScore,
		SnapshotURL:      req.SnapshotURL,
		IPAddress:        r.RemoteAddr,
		ClientEventID:    req.ClientEventID,
		RawPayload:       req,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	h.devices.TouchLastSeen(r.Context(), dc.DeviceID, r.RemoteAddr)
	writeOK(w, http.StatusOK, res)
}

func (h *KioskHandler) heartbeat(w http.ResponseWriter, r *http.Request) {
	dc, _ := devices.DeviceFromContext(r.Context())
	h.devices.TouchLastSeen(r.Context(), dc.DeviceID, r.RemoteAddr)
	writeOK(w, http.StatusOK, map[string]any{"server_time": time.Now().UTC(), "device_id": dc.DeviceID})
}

func (h *KioskHandler) enrollFace(w http.ResponseWriter, r *http.Request) {
	dc, _ := devices.DeviceFromContext(r.Context())
	var req struct {
		EmployeeID      uuid.UUID `json:"employee_id"`
		ModelVersion    string    `json:"model_version"`
		EmbeddingVector []float64 `json:"embedding_vector"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.EmbeddingVector) == 0 {
		writeErr(w, apperr.Validation("INVALID_EMBEDDING", "employee_id and embedding_vector required"))
		return
	}
	if req.ModelVersion == "" {
		req.ModelVersion = "sface_v1"
	}
	_, err := h.db.DBTX().Exec(r.Context(), `
		INSERT INTO face_embeddings (company_id, employee_id, model_version, embedding_dim, embedding_vector)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (company_id, employee_id, model_version) DO UPDATE
			SET embedding_vector = EXCLUDED.embedding_vector,
			    embedding_dim = EXCLUDED.embedding_dim,
			    is_active = true, updated_at = now()
	`, dc.CompanyID, req.EmployeeID, req.ModelVersion, len(req.EmbeddingVector), req.EmbeddingVector)
	if err != nil {
		writeErr(w, apperr.Internal(err))
		return
	}
	writeOK(w, http.StatusOK, map[string]any{"enrolled": true})
}

func (h *KioskHandler) syncEmbeddings(w http.ResponseWriter, r *http.Request) {
	dc, _ := devices.DeviceFromContext(r.Context())
	var req struct {
		ModelVersion string     `json:"model_version"`
		FullSync     bool       `json:"full_sync"`
		LastSyncedAt *time.Time `json:"last_synced_at,omitempty"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.ModelVersion == "" {
		req.ModelVersion = "sface_v1"
	}
	if !req.FullSync && req.LastSyncedAt == nil {
		var t time.Time
		if err := h.db.ReadDBTX().QueryRow(r.Context(), `
			SELECT last_synced_at FROM device_embedding_syncs WHERE device_id = $1 AND model_version = $2
		`, dc.DeviceID, req.ModelVersion).Scan(&t); err == nil {
			req.LastSyncedAt = &t
		}
	}

	since := time.Unix(0, 0).UTC()
	syncType := "full"
	if !req.FullSync && req.LastSyncedAt != nil {
		since = *req.LastSyncedAt
		syncType = "incremental"
	}

	rows, err := h.db.ReadDBTX().Query(r.Context(), `
		SELECT e.employee_id, COALESCE(e.biometric_code, e.employee_code), e.full_name, f.embedding_vector, f.is_active, f.updated_at
		FROM face_embeddings f
		JOIN hr_employees e ON e.employee_id = f.employee_id
		WHERE f.company_id = $1 AND f.model_version = $2 AND f.updated_at > $3
	`, dc.CompanyID, req.ModelVersion, since)
	if err != nil {
		writeErr(w, apperr.Internal(err))
		return
	}
	defer rows.Close()

	type item struct {
		EmployeeID uuid.UUID `json:"employee_id"`
		Code       string    `json:"code"`
		FullName   string    `json:"full_name"`
		Vector     []float64 `json:"embedding_vector"`
		IsActive   bool      `json:"is_active"`
		UpdatedAt  time.Time `json:"updated_at"`
	}
	items := []item{}
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.EmployeeID, &it.Code, &it.FullName, &it.Vector, &it.IsActive, &it.UpdatedAt); err != nil {
			writeErr(w, apperr.Internal(err))
			return
		}
		items = append(items, it)
	}
	now := time.Now().UTC()
	_, _ = h.db.DBTX().Exec(r.Context(), `
		INSERT INTO device_embedding_syncs (company_id, device_id, model_version, last_synced_at)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (device_id, model_version) DO UPDATE SET last_synced_at = EXCLUDED.last_synced_at
	`, dc.CompanyID, dc.DeviceID, req.ModelVersion, now)

	writeOK(w, http.StatusOK, map[string]any{"sync_type": syncType, "server_time": now, "embeddings": items})
}

func (h *KioskHandler) selfPunch(w http.ResponseWriter, r *http.Request) {
	a := auth.MustFromContext(r.Context())
	var req struct {
		EventType     string   `json:"event_type"`
		Latitude      *float64 `json:"latitude,omitempty"`
		Longitude     *float64 `json:"longitude,omitempty"`
		SnapshotURL   *string  `json:"snapshot_url,omitempty"`
		ClientEventID string   `json:"client_event_id,omitempty"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	var empID uuid.UUID
	if err := h.db.ReadDBTX().QueryRow(r.Context(), `
		SELECT employee_id FROM hr_employees WHERE company_id = $1 AND user_id = $2 AND is_active = true
	`, a.CompanyID, a.UserID).Scan(&empID); err != nil {
		writeErr(w, apperr.NotFound("EMPLOYEE_NOT_LINKED", "user is not linked to an employee record"))
		return
	}
	res, err := h.ingest.Ingest(r.Context(), ingest.PunchInput{
		CompanyID:        a.CompanyID,
		EmployeeID:       &empID,
		SourceType:       "mobile_self",
		VerificationMode: "gps_selfie",
		EventType:        req.EventType,
		EventTime:        time.Now().UTC(),
		Latitude:         req.Latitude,
		Longitude:        req.Longitude,
		SnapshotURL:      req.SnapshotURL,
		IPAddress:        r.RemoteAddr,
		ClientEventID:    req.ClientEventID,
		ActorUserID:      &a.UserID,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, http.StatusOK, res)
}
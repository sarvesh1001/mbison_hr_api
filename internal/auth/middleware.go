package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/apperr"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type SessionValidator interface {
	IsActive(ctx context.Context, a Actor) (bool, error)
}

// HTTPSessionValidator calls mbison-auth /api/v1/internal/auth/sessions/validate
// with a 15-second in-memory cache so revoked sessions stop quickly with zero DB bloat.
type HTTPSessionValidator struct {
	baseURL        string
	internalSecret string
	client         *http.Client
	mu             sync.RWMutex
	cache          map[string]cachedSession
}

type cachedSession struct {
	active    bool
	expiresAt time.Time
}

func NewHTTPSessionValidator(baseURL, internalSecret string) *HTTPSessionValidator {
	return &HTTPSessionValidator{
		baseURL:        strings.TrimRight(baseURL, "/"),
		internalSecret: internalSecret,
		client:         &http.Client{Timeout: 2 * time.Second},
		cache:          make(map[string]cachedSession),
	}
}

func (v *HTTPSessionValidator) IsActive(ctx context.Context, a Actor) (bool, error) {
	if v.baseURL == "" || v.internalSecret == "" {
		return true, nil // fallback to stateless JWT expiry if internal check not configured
	}
	key := a.JTI + ":" + a.DeviceID
	now := time.Now()
	v.mu.RLock()
	if ent, ok := v.cache[key]; ok && now.Before(ent.expiresAt) {
		v.mu.RUnlock()
		return ent.active, nil
	}
	v.mu.RUnlock()

	sessionType := "company_user"
	if a.IsPlatformAdmin {
		sessionType = "platform_admin"
	}
	body, _ := json.Marshal(map[string]string{
		"jti":          a.JTI,
		"device_id":    a.DeviceID,
		"session_type": sessionType,
		"admin_id":     a.AdminID.String(),
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, v.baseURL+"/api/v1/internal/auth/sessions/validate", bytes.NewReader(body))
	if err != nil {
		return true, nil
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Internal-Secret", v.internalSecret)

	resp, err := v.client.Do(req)
	if err != nil {
		return true, nil // fail open on transient network blip; 15m JWT expiry bounds risk
	}
	defer resp.Body.Close()

	var out struct {
		Data struct {
			Active bool `json:"active"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return true, nil
	}
	v.mu.Lock()
	v.cache[key] = cachedSession{active: out.Data.Active, expiresAt: now.Add(15 * time.Second)}
	v.mu.Unlock()
	return out.Data.Active, nil
}

func RequireAuth(verifier *JWTVerifier, validator SessionValidator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hdr := r.Header.Get("Authorization")
			if !strings.HasPrefix(hdr, "Bearer ") {
				writeErr(w, apperr.Unauthorized("UNAUTHENTICATED", "missing bearer token"))
				return
			}
			token := strings.TrimSpace(strings.TrimPrefix(hdr, "Bearer "))
			actor, err := verifier.VerifyHRToken(token)
			if err != nil {
				writeErr(w, apperr.Unauthorized("UNAUTHENTICATED", "invalid or expired token"))
				return
			}
			if validator != nil {
				ok, err := validator.IsActive(r.Context(), actor)
				if err == nil && !ok {
					writeErr(w, apperr.Unauthorized("SESSION_REVOKED", "session has been revoked"))
					return
				}
			}
			next.ServeHTTP(w, r.WithContext(WithActor(r.Context(), actor)))
		})
	}
}

func RequireCompanyUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a, ok := FromContext(r.Context())
		if !ok || a.IsPlatformAdmin || a.CompanyID <= 0 {
			writeErr(w, apperr.Forbidden("COMPANY_USER_REQUIRED", "company user session required"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func RequireDeviceMatch(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a := MustFromContext(r.Context())
		if dev := strings.TrimSpace(r.Header.Get("X-Device-ID")); dev != "" && dev != a.DeviceID {
			writeErr(w, apperr.Unauthorized("DEVICE_MISMATCH", "X-Device-ID does not match session"))
			return
		}
		if cid := strings.TrimSpace(r.Header.Get("X-Company-ID")); cid != "" && cid != a.CompanyUUID.String() {
			writeErr(w, apperr.Forbidden("COMPANY_MISMATCH", "X-Company-ID does not match session"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func RequirePermission(perm Mask) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			a := MustFromContext(r.Context())
			if !a.Mask.Has(perm) {
				writeErr(w, apperr.Forbidden("PERMISSION_DENIED", "insufficient HR permissions"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func RequireAnyPermission(perms ...Mask) func(http.Handler) http.Handler {
	var combined Mask
	for _, p := range perms {
		combined |= p
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			a := MustFromContext(r.Context())
			if !a.Mask.HasAny(combined) {
				writeErr(w, apperr.Forbidden("PERMISSION_DENIED", "insufficient HR permissions"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// HRSubscriptionChecker enforces active/trial HR plan in mbison_hr_db with 15s TTL cache.
type HRSubscriptionChecker struct {
	db    *db.Client
	mu    sync.RWMutex
	cache map[int64]cachedSub
}

type cachedSub struct {
	status      string
	periodEnd   *time.Time
	graceEnd    *time.Time
	cacheExpiry time.Time
}

func NewHRSubscriptionChecker(dbClient *db.Client) *HRSubscriptionChecker {
	return &HRSubscriptionChecker{db: dbClient, cache: make(map[int64]cachedSub)}
}

func (c *HRSubscriptionChecker) Invalidate(companyID int64) {
	c.mu.Lock()
	delete(c.cache, companyID)
	c.mu.Unlock()
}

func (c *HRSubscriptionChecker) RequireUsableSubscription(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a := MustFromContext(r.Context())
		now := time.Now().UTC()

		c.mu.RLock()
		ent, ok := c.cache[a.CompanyID]
		c.mu.RUnlock()

		if !ok || now.After(ent.cacheExpiry) {
			var s cachedSub
			err := c.db.ReadDBTX().QueryRow(r.Context(), `
				SELECT status, COALESCE(current_period_end, trial_ends_at), grace_period_ends_at
				FROM hr_companies WHERE company_id = $1
			`, a.CompanyID).Scan(&s.status, &s.periodEnd, &s.graceEnd)
			if errors.Is(err, pgx.ErrNoRows) {
				writeErr(w, apperr.Forbidden("HR_NOT_ACTIVATED", "activate HR module first"))
				return
			}
			if err != nil {
				writeErr(w, apperr.Internal(err))
				return
			}
			s.cacheExpiry = now.Add(15 * time.Second)
			c.mu.Lock()
			c.cache[a.CompanyID] = s
			c.mu.Unlock()
			ent = s
		}

		isWrite := r.Method != http.MethodGet && r.Method != http.MethodHead
		switch ent.status {
		case "active":
			next.ServeHTTP(w, r)
		case "trial":
			if ent.periodEnd != nil && now.After(*ent.periodEnd) {
				writeErr(w, apperr.PaymentRequired("HR_SUBSCRIPTION_EXPIRED", "HR trial expired"))
				return
			}
			next.ServeHTTP(w, r)
		case "past_due":
			if ent.graceEnd != nil && now.After(*ent.graceEnd) {
				writeErr(w, apperr.PaymentRequired("HR_SUBSCRIPTION_EXPIRED", "HR subscription expired"))
				return
			}
			if isWrite {
				writeErr(w, apperr.PaymentRequired("HR_SUBSCRIPTION_PAST_DUE", "renew HR plan to make changes"))
				return
			}
			next.ServeHTTP(w, r)
		default:
			writeErr(w, apperr.PaymentRequired("HR_SUBSCRIPTION_INACTIVE", "HR subscription inactive"))
		}
	})
}

func writeErr(w http.ResponseWriter, err *apperr.AppError) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(err.Status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"success": false,
		"error":   map[string]any{"code": err.Code, "message": err.Message},
	})
}
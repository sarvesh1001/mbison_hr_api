package resolution

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/bhavikachhabra/mbison-hr-api/internal/apperr"
	"github.com/bhavikachhabra/mbison-hr-api/internal/attendance/ingest"
	"github.com/bhavikachhabra/mbison-hr-api/internal/audit"
	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
	"github.com/bhavikachhabra/mbison-hr-api/internal/handler"
)

type ResolveJobFunc func(
	ctx context.Context,
	actor auth.Actor,
	startDate, endDate string,
	finalize bool,
	allowedLocIDs []int64,
	allLocs bool,
	totalUnits int,
) (any, error)

type Handler struct {
	*handler.Base
	svc            *Service
	ingest         *ingest.Service
	db             *db.Client
	enqueueResolve ResolveJobFunc
}

func NewHandler(svc *Service, ing *ingest.Service, dbClient *db.Client) *Handler {
	return &Handler{Base: &handler.Base{}, svc: svc, ingest: ing, db: dbClient}
}

func (h *Handler) SetResolveEnqueuer(fn ResolveJobFunc) {
	h.enqueueResolve = fn
}

func (h *Handler) GetRoster(w http.ResponseWriter, r *http.Request) {
	actor := h.MustActor(r.Context())
	var locID *int64
	if n := h.QueryInt(r, "work_location_id", 0); n > 0 {
		v := int64(n)
		locID = &v
	}
	items, err := h.svc.GetRoster(
		r.Context(),
		actor,
		h.QueryString(r, "date", ""),
		h.QueryUUIDPtr(r, "department_id"),
		locID,
	)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

func (h *Handler) MarkManual(w http.ResponseWriter, r *http.Request) {
	var req ManualMarkRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.MarkManualAttendance(r.Context(), actor, req, RequestMeta{
		IPAddress: audit.ExtractIP(r),
		UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, map[string]any{"marked": len(res), "summaries": res})
}

func (h *Handler) ResolvePeriod(w http.ResponseWriter, r *http.Request) {
	var req ResolvePeriodRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	sd, err1 := time.Parse("2006-01-02", req.StartDate)
	ed, err2 := time.Parse("2006-01-02", req.EndDate)
	if err1 != nil || err2 != nil || ed.Before(sd) {
		h.Fail(w, ErrInvalidDates)
		return
	}
	actor := h.MustActor(r.Context())

	ids, all, err := auth.AllowedLocationIDs(r.Context(), h.db.ReadDBTX(), actor)
	if err != nil {
		h.Fail(w, apperr.Internal(err))
		return
	}
	if !all && len(ids) == 0 {
		h.Success(w, map[string]int{"resolved_summaries": 0})
		return
	}

	days := int(ed.Sub(sd).Hours()/24) + 1
	empCount := 0
	countQ := `SELECT COUNT(*) FROM hr_employees WHERE company_id = $1 AND is_active = true`
	countArgs := []any{actor.CompanyID}
	if !all {
		countQ += ` AND work_location_id = ANY($2::bigint[])`
		countArgs = append(countArgs, ids)
	}
	_ = h.db.ReadDBTX().QueryRow(r.Context(), countQ, countArgs...).Scan(&empCount)
	totalUnits := empCount * days

	// Enqueue onto durable hr_attendance_jobs pool for large runs (> 150 employee-days or ?async=true)
	if h.enqueueResolve != nil && (totalUnits > 150 || r.URL.Query().Get("async") == "true") {
		job, jErr := h.enqueueResolve(r.Context(), actor, req.StartDate, req.EndDate, req.Finalize, ids, all, totalUnits)
		if jErr != nil {
			h.Fail(w, jErr)
			return
		}
		h.WriteJSON(w, http.StatusAccepted, map[string]any{
			"success": true,
			"data": map[string]any{
				"queued":        true,
				"job":           job,
				"poll_after_ms": 1000,
			},
		})
		return
	}

	n, err := h.svc.ResolveCompanyPeriodForLocations(r.Context(), actor.CompanyID, sd, ed, req.Finalize, ids, all)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.svc.AuditResolvePeriod(r.Context(), actor, req.StartDate, req.EndDate, req.Finalize, n, RequestMeta{
		IPAddress: audit.ExtractIP(r),
		UserAgent: r.UserAgent(),
	})
	h.Success(w, map[string]int{"resolved_summaries": n})
}

// DeletePeriod removes attendance events and unlocked summaries for an
// inclusive date range (optionally scoped to a single employee).
//
//	DELETE /api/v1/attendance/period?from=YYYY-MM-DD&to=YYYY-MM-DD[&employee_id=...]
func (h *Handler) DeletePeriod(w http.ResponseWriter, r *http.Request) {
	actor := h.MustActor(r.Context())
	from := h.QueryString(r, "from", "")
	to := h.QueryString(r, "to", "")
	empID := h.QueryUUIDPtr(r, "employee_id")
	evDel, sumDel, err := h.svc.DeletePeriod(r.Context(), actor, from, to, empID, RequestMeta{
		IPAddress: audit.ExtractIP(r), UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, map[string]int64{
		"events_deleted":    evDel,
		"summaries_deleted": sumDel,
	})
}

func (h *Handler) ManualCorrection(w http.ResponseWriter, r *http.Request) {
	var req ManualCorrectionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	if err := h.svc.CheckEmployeeLocationAccess(r.Context(), actor, req.EmployeeID); err != nil {
		h.Fail(w, err)
		return
	}
	res, err := h.ingest.Ingest(r.Context(), ingest.PunchInput{
		CompanyID:        actor.CompanyID,
		EmployeeID:       &req.EmployeeID,
		SourceType:       "manual_correction",
		VerificationMode: "admin",
		EventType:        req.EventType,
		EventTime:        req.EventTime,
		ActorUserID:      &actor.UserID,
		RawPayload:       map[string]string{"reason": req.Reason},
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	d, _ := time.Parse("2006-01-02", res.EventDateLocal)
	_, _ = h.svc.ResolveEmployeeDay(r.Context(), actor.CompanyID, req.EmployeeID, d, false)
	h.svc.AuditManualCorrection(r.Context(), actor, req, res, RequestMeta{
		IPAddress: audit.ExtractIP(r),
		UserAgent: r.UserAgent(),
	})
	h.Created(w, "", res)
}

func (h *Handler) ListSummaries(w http.ResponseWriter, r *http.Request) {
	actor := h.MustActor(r.Context())
	var locID *int64
	if n := h.QueryInt(r, "work_location_id", 0); n > 0 {
		v := int64(n)
		locID = &v
	}
	items, err := h.svc.ListSummaries(
		r.Context(),
		actor,
		h.QueryString(r, "from", ""),
		h.QueryString(r, "to", ""),
		h.QueryUUIDPtr(r, "department_id"),
		locID,
	)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

// GetEffectivePolicy returns the resolved attendance + shift configuration for
// an employee on a given date — HR's "policy preview" endpoint.
//
//	GET /api/v1/attendance/policies/effective?employee_id=...&date=YYYY-MM-DD
func (h *Handler) GetEffectivePolicy(w http.ResponseWriter, r *http.Request) {
	actor := h.MustActor(r.Context())

	empIDPtr := h.QueryUUIDPtr(r, "employee_id")
	if empIDPtr == nil || *empIDPtr == uuidNil() {
		h.FailMsg(w, http.StatusBadRequest, "MISSING_PARAM", "employee_id is required")
		return
	}
	if err := h.svc.CheckEmployeeLocationAccess(r.Context(), actor, *empIDPtr); err != nil {
		h.Fail(w, err)
		return
	}

	dateStr := h.QueryString(r, "date", "")
	if dateStr == "" {
		dateStr = time.Now().UTC().Format("2006-01-02")
	}
	dt, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		h.Fail(w, ErrInvalidDate)
		return
	}

	cfg, err := h.svc.ResolveEffectiveConfig(r.Context(), actor.CompanyID, *empIDPtr, dt)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, cfg)
}
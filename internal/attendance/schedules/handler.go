package schedules

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/bhavikachhabra/mbison-hr-api/internal/audit"
	"github.com/bhavikachhabra/mbison-hr-api/internal/handler"
)

type Handler struct {
	*handler.Base
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{Base: &handler.Base{}, svc: svc} }

// -----------------------------------------------------------------------------
// Shifts
// -----------------------------------------------------------------------------

func (h *Handler) ListShifts(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ListShifts(r.Context(), h.MustActor(r.Context()).CompanyID)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

func (h *Handler) CreateShift(w http.ResponseWriter, r *http.Request) {
	var req CreateShiftRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	res, err := h.svc.CreateShift(r.Context(), h.MustActor(r.Context()), req, RequestMeta{
		IPAddress: audit.ExtractIP(r), UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, fmt.Sprintf("/api/v1/attendance/shifts/%s", res.ShiftID), res)
}

func (h *Handler) UpdateShift(w http.ResponseWriter, r *http.Request) {
	id, ok := h.UUIDParam(w, r, "shiftID")
	if !ok {
		return
	}
	var req UpdateShiftRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	res, err := h.svc.UpdateShift(r.Context(), h.MustActor(r.Context()), id, req, RequestMeta{
		IPAddress: audit.ExtractIP(r), UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) AssignShift(w http.ResponseWriter, r *http.Request) {
	var req AssignShiftRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	if err := h.svc.AssignShift(r.Context(), h.MustActor(r.Context()), req, RequestMeta{
		IPAddress: audit.ExtractIP(r), UserAgent: r.UserAgent(),
	}); err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, map[string]bool{"assigned": true})
}

// -----------------------------------------------------------------------------
// Holidays
// -----------------------------------------------------------------------------

func (h *Handler) ListHolidays(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ListHolidays(r.Context(), h.MustActor(r.Context()).CompanyID)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

func (h *Handler) AddHoliday(w http.ResponseWriter, r *http.Request) {
	var req Holiday
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	res, err := h.svc.AddHoliday(r.Context(), h.MustActor(r.Context()), req, RequestMeta{
		IPAddress: audit.ExtractIP(r), UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, fmt.Sprintf("/api/v1/attendance/holidays/%s", res.HolidayID), res)
}

func (h *Handler) DeleteHoliday(w http.ResponseWriter, r *http.Request) {
	id, ok := h.UUIDParam(w, r, "holidayID")
	if !ok {
		return
	}
	if err := h.svc.DeleteHoliday(r.Context(), h.MustActor(r.Context()), id, RequestMeta{
		IPAddress: audit.ExtractIP(r), UserAgent: r.UserAgent(),
	}); err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, map[string]bool{"deleted": true})
}

// -----------------------------------------------------------------------------
// Attendance Policies
// -----------------------------------------------------------------------------

func (h *Handler) ListPolicies(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ListPolicies(r.Context(), h.MustActor(r.Context()).CompanyID)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

func (h *Handler) UpsertPolicy(w http.ResponseWriter, r *http.Request) {
	var req UpsertAttendancePolicyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	res, err := h.svc.UpsertPolicy(r.Context(), h.MustActor(r.Context()), req, RequestMeta{
		IPAddress: audit.ExtractIP(r), UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) DeletePolicy(w http.ResponseWriter, r *http.Request) {
	id, ok := h.UUIDParam(w, r, "policyID")
	if !ok {
		return
	}
	if err := h.svc.DeletePolicy(r.Context(), h.MustActor(r.Context()), id, RequestMeta{
		IPAddress: audit.ExtractIP(r), UserAgent: r.UserAgent(),
	}); err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, map[string]bool{"deleted": true})
}
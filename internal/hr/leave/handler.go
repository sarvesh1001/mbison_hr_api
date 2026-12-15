package leave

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

func NewHandler(svc *Service) *Handler {
	return &Handler{Base: &handler.Base{}, svc: svc}
}

func (h *Handler) ListTypes(w http.ResponseWriter, r *http.Request) {
	actor := h.MustActor(r.Context())
	includeInactive := false
	if b := h.QueryBoolPtr(r, "include_inactive"); b != nil {
		includeInactive = *b
	}
	items, err := h.svc.ListLeaveTypes(r.Context(), actor.CompanyID, includeInactive)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

func (h *Handler) CreateType(w http.ResponseWriter, r *http.Request) {
	var req CreateLeaveTypeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.CreateLeaveType(r.Context(), actor, req, RequestMeta{
		IPAddress: audit.ExtractIP(r),
		UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, fmt.Sprintf("/api/v1/hr/leave/types/%s", res.LeaveTypeID), res)
}

func (h *Handler) UpdateType(w http.ResponseWriter, r *http.Request) {
	id, ok := h.UUIDParam(w, r, "typeID")
	if !ok {
		return
	}
	var req UpdateLeaveTypeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.UpdateLeaveType(r.Context(), actor, id, req, RequestMeta{
		IPAddress: audit.ExtractIP(r),
		UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) ListPolicies(w http.ResponseWriter, r *http.Request) {
	actor := h.MustActor(r.Context())
	items, err := h.svc.ListPolicyRules(r.Context(), actor.CompanyID, h.QueryUUIDPtr(r, "leave_type_id"))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

func (h *Handler) UpsertPolicy(w http.ResponseWriter, r *http.Request) {
	var req UpsertPolicyRuleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.UpsertPolicyRule(r.Context(), actor, req, RequestMeta{
		IPAddress: audit.ExtractIP(r),
		UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, fmt.Sprintf("/api/v1/hr/leave/policies/%s", res.RuleID), res)
}

func (h *Handler) DeletePolicy(w http.ResponseWriter, r *http.Request) {
	id, ok := h.UUIDParam(w, r, "ruleID")
	if !ok {
		return
	}
	actor := h.MustActor(r.Context())
	if err := h.svc.DeletePolicyRule(r.Context(), actor, id, RequestMeta{
		IPAddress: audit.ExtractIP(r),
		UserAgent: r.UserAgent(),
	}); err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, map[string]bool{"deleted": true})
}

func (h *Handler) GrantEmployeeLeave(w http.ResponseWriter, r *http.Request) {
	var req GrantEmployeeLeaveRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.GrantEmployeeLeave(r.Context(), actor, req, RequestMeta{
		IPAddress: audit.ExtractIP(r),
		UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) GetBalances(w http.ResponseWriter, r *http.Request) {
	actor := h.MustActor(r.Context())
	res, err := h.svc.GetBalances(r.Context(), actor, h.QueryUUIDPtr(r, "employee_id"), h.QueryInt(r, "year", 0))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) ListRequests(w http.ResponseWriter, r *http.Request) {
	actor := h.MustActor(r.Context())
	f := ListRequestsFilter{
		EmployeeID: h.QueryUUIDPtr(r, "employee_id"),
		Status:     h.QueryString(r, "status", ""),
		Limit:      h.QueryInt(r, "limit", 50),
		Offset:     h.QueryInt(r, "offset", 0),
	}
	res, err := h.svc.ListRequests(r.Context(), actor, f)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) Apply(w http.ResponseWriter, r *http.Request) {
	var req ApplyLeaveRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.Apply(r.Context(), actor, req, RequestMeta{
		IPAddress: audit.ExtractIP(r),
		UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, fmt.Sprintf("/api/v1/hr/leave/requests/%s", res.RequestID), res)
}

func (h *Handler) Review(w http.ResponseWriter, r *http.Request) {
	reqID, ok := h.UUIDParam(w, r, "requestID")
	if !ok {
		return
	}
	var body ReviewLeaveRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.Review(r.Context(), actor, reqID, body, RequestMeta{
		IPAddress: audit.ExtractIP(r),
		UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) Cancel(w http.ResponseWriter, r *http.Request) {
	reqID, ok := h.UUIDParam(w, r, "requestID")
	if !ok {
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.Cancel(r.Context(), actor, reqID, RequestMeta{
		IPAddress: audit.ExtractIP(r),
		UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

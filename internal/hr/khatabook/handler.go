package khatabook

import (
	"encoding/json"
	"net/http"

	"github.com/bhavikachhabra/mbison-hr-api/internal/handler"
)

type Handler struct {
	*handler.Base
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{Base: &handler.Base{}, svc: svc}
}

func (h *Handler) ListOverview(w http.ResponseWriter, r *http.Request) {
	actor := h.MustActor(r.Context())
	res, err := h.svc.ListOverview(r.Context(), actor.CompanyID, r.URL.Query().Get("q"))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) GetEmployeeLedger(w http.ResponseWriter, r *http.Request) {
	empID, ok := h.UUIDParam(w, r, "employeeID")
	if !ok {
		return
	}
	res, err := h.svc.GetEmployeeLedger(r.Context(), h.MustActor(r.Context()).CompanyID, empID)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) UpsertSettings(w http.ResponseWriter, r *http.Request) {
	empID, ok := h.UUIDParam(w, r, "employeeID")
	if !ok {
		return
	}
	var req UpsertSettingsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.UpsertSettings(r.Context(), actor.CompanyID, empID, req, actor, h.ClientIP(r), h.UserAgent(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) CreateEntry(w http.ResponseWriter, r *http.Request) {
	empID, ok := h.UUIDParam(w, r, "employeeID")
	if !ok {
		return
	}
	var req CreateEntryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.CreateEntry(r.Context(), actor.CompanyID, empID, req, actor, h.ClientIP(r), h.UserAgent(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, "", res)
}

func (h *Handler) UpdateEntry(w http.ResponseWriter, r *http.Request) {
	entryID, ok := h.UUIDParam(w, r, "entryID")
	if !ok {
		return
	}
	var req UpdateEntryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.UpdateEntry(r.Context(), actor.CompanyID, entryID, req, actor, h.ClientIP(r), h.UserAgent(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) DeleteEntry(w http.ResponseWriter, r *http.Request) {
	entryID, ok := h.UUIDParam(w, r, "entryID")
	if !ok {
		return
	}
	actor := h.MustActor(r.Context())
	if err := h.svc.DeleteEntry(r.Context(), actor.CompanyID, entryID, actor, h.ClientIP(r), h.UserAgent(r)); err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, map[string]bool{"deleted": true})
}

func (h *Handler) PostInterest(w http.ResponseWriter, r *http.Request) {
	empID, ok := h.UUIDParam(w, r, "employeeID")
	if !ok {
		return
	}
	var req PostInterestRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	actor := h.MustActor(r.Context())
	res, err := h.svc.PostInterest(r.Context(), actor.CompanyID, empID, req, actor, h.ClientIP(r), h.UserAgent(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, "", res)
}
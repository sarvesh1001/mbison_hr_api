package onboarding

import (
	"encoding/json"
	"errors"
	"io"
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

func (h *Handler) GetMyAccess(w http.ResponseWriter, r *http.Request) {
	actor := h.MustActor(r.Context())
	res, err := h.svc.GetMyAccess(r.Context(), actor)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) GetCompanyProfile(w http.ResponseWriter, r *http.Request) {
	actor := h.MustActor(r.Context())
	res, err := h.svc.GetCompanyProfile(r.Context(), actor)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) Activate(w http.ResponseWriter, r *http.Request) {
	var req ActivateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.ActivateCompanyHR(r.Context(), actor, req, reqMeta(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, "/api/v1/hr/me/access", res)
}

func (h *Handler) UpdateCompanyProfile(w http.ResponseWriter, r *http.Request) {
	var req UpdateCompanyProfileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.UpdateCompanyProfile(r.Context(), actor, req, reqMeta(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func reqMeta(r *http.Request) RequestMeta {
	return RequestMeta{
		IPAddress: audit.ExtractIP(r),
		UserAgent: r.UserAgent(),
	}
}
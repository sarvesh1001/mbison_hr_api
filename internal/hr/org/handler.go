package org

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

func (h *Handler) ListLocations(w http.ResponseWriter, r *http.Request) {
	actor := h.MustActor(r.Context())
	includeInactive := false
	if b := h.QueryBoolPtr(r, "include_inactive"); b != nil {
		includeInactive = *b
	}
	items, err := h.svc.ListLocations(r.Context(), actor, includeInactive)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

func (h *Handler) GetLocation(w http.ResponseWriter, r *http.Request) {
	id, ok := h.Int64Param(w, r, "id")
	if !ok {
		return
	}
	actor := h.MustActor(r.Context())
	loc, err := h.svc.GetLocation(r.Context(), actor, id)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, loc)
}

func (h *Handler) CreateLocation(w http.ResponseWriter, r *http.Request) {
	var req CreateLocationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.CreateLocation(r.Context(), actor, req, RequestMeta{
		IPAddress: audit.ExtractIP(r),
		UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, fmt.Sprintf("/api/v1/hr/locations/%d", res.ID), res)
}

func (h *Handler) UpdateLocation(w http.ResponseWriter, r *http.Request) {
	id, ok := h.Int64Param(w, r, "id")
	if !ok {
		return
	}
	var req UpdateLocationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.UpdateLocation(r.Context(), actor, id, req, RequestMeta{
		IPAddress: audit.ExtractIP(r),
		UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}

func (h *Handler) ListOrgUnits(w http.ResponseWriter, r *http.Request) {
	actor := h.MustActor(r.Context())
	includeInactive := false
	if b := h.QueryBoolPtr(r, "include_inactive"); b != nil {
		includeInactive = *b
	}
	items, err := h.svc.ListOrgUnits(r.Context(), actor.CompanyID, h.QueryString(r, "unit_type", ""), includeInactive)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, items)
}

func (h *Handler) GetOrgUnit(w http.ResponseWriter, r *http.Request) {
	id, ok := h.UUIDParam(w, r, "id")
	if !ok {
		return
	}
	actor := h.MustActor(r.Context())
	u, err := h.svc.GetOrgUnit(r.Context(), actor.CompanyID, id)
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, u)
}

func (h *Handler) CreateOrgUnit(w http.ResponseWriter, r *http.Request) {
	var req CreateOrgUnitRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.CreateOrgUnit(r.Context(), actor, req, RequestMeta{
		IPAddress: audit.ExtractIP(r),
		UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Created(w, fmt.Sprintf("/api/v1/hr/org-units/%s", res.OrgUnitID), res)
}

func (h *Handler) UpdateOrgUnit(w http.ResponseWriter, r *http.Request) {
	id, ok := h.UUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req UpdateOrgUnitRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.FailMsg(w, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}
	actor := h.MustActor(r.Context())
	res, err := h.svc.UpdateOrgUnit(r.Context(), actor, id, req, RequestMeta{
		IPAddress: audit.ExtractIP(r),
		UserAgent: r.UserAgent(),
	})
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.Success(w, res)
}
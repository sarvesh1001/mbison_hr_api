package org

import (
	"github.com/go-chi/chi/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
)

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.With(auth.RequirePermission(auth.PermHRLocationView)).Get("/locations", h.ListLocations)
	r.With(auth.RequirePermission(auth.PermHRLocationView)).Get("/locations/{id}", h.GetLocation)
	r.With(auth.RequirePermission(auth.PermHRLocationManage)).Post("/locations", h.CreateLocation)
	r.With(auth.RequirePermission(auth.PermHRLocationManage)).Patch("/locations/{id}", h.UpdateLocation)

	r.With(auth.RequirePermission(auth.PermHREmployeeView)).Get("/org-units", h.ListOrgUnits)
	r.With(auth.RequirePermission(auth.PermHREmployeeView)).Get("/org-units/{id}", h.GetOrgUnit)
	r.With(auth.RequirePermission(auth.PermHROrgManage)).Post("/org-units", h.CreateOrgUnit)
	r.With(auth.RequirePermission(auth.PermHROrgManage)).Patch("/org-units/{id}", h.UpdateOrgUnit)
}
package audit

import (
	"github.com/go-chi/chi/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
)

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.With(auth.RequirePermission(auth.PermHRAuditView)).Get("/audit", h.List)
	r.With(auth.RequirePermission(auth.PermHRAuditView)).Get("/audit/{id}", h.GetByID)
}
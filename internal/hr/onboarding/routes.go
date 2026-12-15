package onboarding

import (
	"github.com/go-chi/chi/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
)

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Get("/me/access", h.GetMyAccess)
	r.With(auth.RequirePermission(auth.PermHROnboardingManage)).Post("/onboarding", h.Activate)
	r.With(auth.RequirePermission(auth.PermHROnboardingManage)).Get("/onboarding/company", h.GetCompanyProfile)
	r.With(auth.RequirePermission(auth.PermHROnboardingManage)).Patch("/onboarding/company", h.UpdateCompanyProfile)
}
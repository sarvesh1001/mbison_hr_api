package employees

import (
	"github.com/go-chi/chi/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
)

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.With(auth.RequirePermission(auth.PermHREmployeeView)).Get("/employees", h.List)
	r.With(auth.RequirePermission(auth.PermHREmployeeView)).Get("/employees/{id}", h.GetByID)
	r.With(auth.RequirePermission(auth.PermHREmployeeView)).Get("/employees/{id}/bank-kyc", h.GetBankKYC)
	r.With(auth.RequirePermission(auth.PermHREmployeeCreate)).Post("/employees", h.Create)
	r.With(auth.RequirePermission(auth.PermHREmployeeCreate)).Post("/employees/bulk", h.BulkCreate)
	r.With(auth.RequirePermission(auth.PermHREmployeeView)).Get("/employees/bulk", h.ListImportJobs)
	r.With(auth.RequirePermission(auth.PermHREmployeeView)).Get("/employees/bulk/{id}", h.GetImportJob)
	r.With(auth.RequirePermission(auth.PermHREmployeeUpdate)).Patch("/employees/{id}", h.Update)
	r.With(auth.RequirePermission(auth.PermHREmployeeUpdate)).Put("/employees/{id}/bank-kyc", h.UpsertBankKYC)
	r.With(auth.RequirePermission(auth.PermHREmployeeExit)).Post("/employees/{id}/exit", h.Exit)
}
package khatabook

import (
	"github.com/go-chi/chi/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
)

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.With(auth.RequirePermission(auth.PermPayrollView)).Get("/", h.ListOverview)
	r.With(auth.RequirePermission(auth.PermPayrollView)).Get("/employees/{employeeID}", h.GetEmployeeLedger)
	r.With(auth.RequirePermission(auth.PermPayrollLoanFineManage)).Put("/employees/{employeeID}/settings", h.UpsertSettings)
	r.With(auth.RequirePermission(auth.PermPayrollLoanFineManage)).Post("/employees/{employeeID}/entries", h.CreateEntry)
	r.With(auth.RequirePermission(auth.PermPayrollLoanFineManage)).Post("/employees/{employeeID}/interest/post", h.PostInterest)
	r.With(auth.RequirePermission(auth.PermPayrollLoanFineManage)).Patch("/entries/{entryID}", h.UpdateEntry)
	r.With(auth.RequirePermission(auth.PermPayrollLoanFineManage)).Delete("/entries/{entryID}", h.DeleteEntry)
}
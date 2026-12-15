// internal/hr/reports/routes.go
package reports

import (
	"github.com/go-chi/chi/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
)

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.With(auth.RequireAnyPermission(auth.PermAttendanceView, auth.PermHREmployeeView, auth.PermLeaveView)).
		Get("/dashboard/today", h.TodayDashboard)
	r.With(auth.RequirePermission(auth.PermAttendanceView)).
		Get("/reports/daily", h.DailyMIS)
	r.With(auth.RequirePermission(auth.PermAttendanceView)).
		Get("/reports/monthly-muster", h.MonthlyMuster)
	r.With(auth.RequireAnyPermission(auth.PermHREmployeeView, auth.PermAttendanceView, auth.PermPayrollView)).
		Get("/reports/employee/{employeeID}", h.EmployeePersonReport)
	r.With(auth.RequirePermission(auth.PermPayrollView)).
		Get("/reports/payroll", h.PayrollMIS)
}
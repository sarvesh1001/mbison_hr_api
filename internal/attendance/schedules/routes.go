package schedules

import (
	"github.com/go-chi/chi/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
)

func (h *Handler) RegisterRoutes(r chi.Router) {
	// Shifts
	r.With(auth.RequirePermission(auth.PermAttendanceView)).Get("/shifts", h.ListShifts)
	r.With(auth.RequirePermission(auth.PermAttendanceScheduleManage)).Post("/shifts", h.CreateShift)
	r.With(auth.RequirePermission(auth.PermAttendanceScheduleManage)).Patch("/shifts/{shiftID}", h.UpdateShift)
	r.With(auth.RequirePermission(auth.PermAttendanceScheduleManage)).Post("/schedules/assign", h.AssignShift)

	// Holidays
	r.With(auth.RequirePermission(auth.PermAttendanceView)).Get("/holidays", h.ListHolidays)
	r.With(auth.RequirePermission(auth.PermAttendanceScheduleManage)).Post("/holidays", h.AddHoliday)
	r.With(auth.RequirePermission(auth.PermAttendanceScheduleManage)).Delete("/holidays/{holidayID}", h.DeleteHoliday)

	// Attendance Policies
	r.With(auth.RequirePermission(auth.PermAttendanceView)).Get("/policies", h.ListPolicies)
	r.With(auth.RequirePermission(auth.PermAttendanceScheduleManage)).Post("/policies", h.UpsertPolicy)
	r.With(auth.RequirePermission(auth.PermAttendanceScheduleManage)).Delete("/policies/{policyID}", h.DeletePolicy)
}
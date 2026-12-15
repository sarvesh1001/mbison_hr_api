package resolution

import (
	"github.com/go-chi/chi/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
)

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.With(auth.RequirePermission(auth.PermAttendanceView)).Get("/summaries", h.ListSummaries)
	r.With(auth.RequirePermission(auth.PermAttendanceView)).Get("/roster", h.GetRoster)
	r.With(auth.RequireAnyPermission(auth.PermAttendanceCorrect, auth.PermAttendanceTeamPunch)).Post("/manual-mark", h.MarkManual)
	r.With(auth.RequirePermission(auth.PermAttendanceScheduleManage)).Post("/resolve/period", h.ResolvePeriod)
	r.With(auth.RequirePermission(auth.PermAttendanceCorrect)).Post("/corrections", h.ManualCorrection)

	// Destructive period delete — must be gated by the same permission as
	// manual corrections (correct attendance), plus the payroll-lock guards
	// in the service prevent touching closed periods.
	r.With(auth.RequirePermission(auth.PermAttendanceCorrect)).Delete("/period", h.DeletePeriod)

	// Policy preview (HR) — resolves employee > designation > department > company
	r.With(auth.RequirePermission(auth.PermAttendanceView)).Get("/policies/effective", h.GetEffectivePolicy)
}
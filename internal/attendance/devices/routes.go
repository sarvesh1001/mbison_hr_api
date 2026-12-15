package devices

import (
	"github.com/go-chi/chi/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
)

func (h *Handler) RegisterAdminRoutes(r chi.Router) {
	r.With(auth.RequirePermission(auth.PermAttendanceDeviceManage)).Get("/devices", h.List)
	r.With(auth.RequirePermission(auth.PermAttendanceDeviceManage)).Post("/devices", h.Register)
	r.With(auth.RequirePermission(auth.PermAttendanceDeviceManage)).Patch("/devices/{deviceID}", h.Update)
	r.With(auth.RequirePermission(auth.PermAttendanceDeviceManage)).Post("/devices/{deviceID}/tokens", h.IssueToken)
	r.With(auth.RequirePermission(auth.PermAttendanceDeviceManage)).Post("/devices/{deviceID}/revoke-tokens", h.RevokeTokens)
}
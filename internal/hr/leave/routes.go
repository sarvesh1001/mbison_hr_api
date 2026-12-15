package leave

import (
	"github.com/go-chi/chi/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
)

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.With(auth.RequireAnyPermission(auth.PermLeaveSelfApply, auth.PermLeaveView, auth.PermLeavePolicyManage)).
		Get("/leave/types", h.ListTypes)
	r.With(auth.RequirePermission(auth.PermLeavePolicyManage)).
		Post("/leave/types", h.CreateType)
	r.With(auth.RequirePermission(auth.PermLeavePolicyManage)).
		Patch("/leave/types/{typeID}", h.UpdateType)

	r.With(auth.RequireAnyPermission(auth.PermLeaveView, auth.PermLeavePolicyManage)).
		Get("/leave/policies", h.ListPolicies)
	r.With(auth.RequirePermission(auth.PermLeavePolicyManage)).
		Post("/leave/policies", h.UpsertPolicy)
	r.With(auth.RequirePermission(auth.PermLeavePolicyManage)).
		Delete("/leave/policies/{ruleID}", h.DeletePolicy)

	r.With(auth.RequireAnyPermission(auth.PermLeavePolicyManage, auth.PermLeaveApprove)).
		Post("/leave/grants", h.GrantEmployeeLeave)

	r.With(auth.RequireAnyPermission(auth.PermLeaveSelfApply, auth.PermLeaveView)).
		Get("/leave/balances", h.GetBalances)

	r.With(auth.RequireAnyPermission(auth.PermLeaveSelfApply, auth.PermLeaveView)).
		Get("/leave/requests", h.ListRequests)
	r.With(auth.RequirePermission(auth.PermLeaveSelfApply)).
		Post("/leave/requests", h.Apply)
	r.With(auth.RequirePermission(auth.PermLeaveApprove)).
		Post("/leave/requests/{requestID}/review", h.Review)
	r.With(auth.RequireAnyPermission(auth.PermLeaveSelfApply, auth.PermLeaveApprove)).
		Post("/leave/requests/{requestID}/cancel", h.Cancel)
}

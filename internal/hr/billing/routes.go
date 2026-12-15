// internal/hr/billing/routes.go
package billing

import (
	"github.com/go-chi/chi/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
)

func (h *Handler) RegisterHRRoutes(r chi.Router) {
	r.With(auth.RequirePermission(auth.PermHRBillingView)).Get("/overview", h.HROverview)
	r.With(auth.RequirePermission(auth.PermHRBillingView)).Get("/invoices", h.HRListInvoices)
	r.With(auth.RequirePermission(auth.PermHRBillingView)).Get("/payments", h.HRListPayments)
	r.With(auth.RequirePermission(auth.PermHRBillingManage)).Post("/coupons/preview", h.HRPreviewCoupon)
	r.With(auth.RequirePermission(auth.PermHRBillingManage)).Post("/checkout", h.HRCheckout)
	r.With(auth.RequirePermission(auth.PermHRBillingManage)).Post("/verify", h.HRVerifyRazorpay)
}

func (h *Handler) RegisterPlatformRoutes(r chi.Router) {
	r.Get("/plans", h.PlatformListPlans)
	r.Get("/companies", h.PlatformListCompanies)
	r.Get("/companies/{companyID}", h.PlatformGetCompany)
	r.Post("/companies/{companyID}/subscription/extend-trial", h.PlatformExtendTrial)
	r.Post("/companies/{companyID}/subscription/renew", h.PlatformRenew)
	r.Post("/companies/{companyID}/subscription/cancel", h.PlatformCancel)
	r.Post("/companies/{companyID}/subscription/reactivate", h.PlatformReactivate)
	r.Get("/companies/{companyID}/invoices", h.PlatformListInvoices)
	r.Get("/companies/{companyID}/payments", h.PlatformListPayments)
	r.Post("/companies/{companyID}/payments/manual", h.PlatformRecordManualPayment)
	r.Post("/companies/provision", h.PlatformProvisionCompany)
	r.Get("/coupons", h.PlatformListCoupons)
	r.Post("/coupons", h.PlatformCreateCoupon)
	r.Patch("/coupons/{couponID}/status", h.PlatformUpdateCouponStatus)
	r.Get("/companies/{companyID}/locations", h.PlatformListLocations)
	r.Post("/companies/{companyID}/locations", h.PlatformCreateLocation)
}

func (h *Handler) RegisterWebhookRoutes(r chi.Router) {
	r.Post("/webhooks/razorpay", h.RazorpayWebhook)
}
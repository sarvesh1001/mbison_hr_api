package billing

import "github.com/bhavikachhabra/mbison-hr-api/internal/apperr"

var (
	ErrCompanyNotFound         = apperr.NotFound("COMPANY_NOT_FOUND", "HR company not found")
	ErrPlanNotFound            = apperr.NotFound("PLAN_NOT_FOUND", "HR plan not found")
	ErrNoActiveSubscription    = apperr.NotFound("NO_ACTIVE_SUBSCRIPTION", "company has no active HR subscription")
	ErrInvoiceNotFound         = apperr.NotFound("INVOICE_NOT_FOUND", "invoice not found")
	ErrPaymentNotFound         = apperr.NotFound("PAYMENT_NOT_FOUND", "payment not found")
	ErrCouponNotFound          = apperr.NotFound("COUPON_NOT_FOUND", "coupon not found")
	ErrPlanInactive            = apperr.Conflict("PLAN_INACTIVE", "plan is not active")
	ErrCouponDuplicateCode     = apperr.Conflict("COUPON_DUPLICATE_CODE", "coupon code already exists")
	ErrCouponExhausted         = apperr.Conflict("COUPON_EXHAUSTED", "coupon redemption limit reached")
	ErrCouponExpired           = apperr.Validation("COUPON_EXPIRED", "coupon is expired or not active")
	ErrCouponAlreadyRedeemed   = apperr.Conflict("COUPON_ALREADY_REDEEMED", "company has already redeemed this coupon")
	ErrCouponNotForPlan        = apperr.Validation("COUPON_NOT_FOR_PLAN", "coupon does not apply to this plan")
	ErrCouponMinCycleNotMet    = apperr.Validation("COUPON_MIN_CYCLE_NOT_MET", "coupon requires yearly billing cycle")
	ErrDuplicatePayment        = apperr.Conflict("DUPLICATE_PAYMENT", "payment with this gateway reference already exists")
	ErrInvoiceAlreadyPaid      = apperr.Conflict("INVOICE_ALREADY_PAID", "invoice is already paid")
	ErrInvoiceNotPayable       = apperr.Conflict("INVOICE_NOT_PAYABLE", "invoice cannot be paid in current status")
	ErrPaymentNotRefundable    = apperr.Conflict("PAYMENT_NOT_REFUNDABLE", "only succeeded or partially refunded payments can be refunded")
	ErrRefundExceedsPayment    = apperr.Validation("REFUND_EXCEEDS_PAYMENT", "refund amount exceeds refundable balance")
	ErrInvalidWebhookSignature = apperr.Unauthorized("INVALID_WEBHOOK_SIGNATURE", "invalid Razorpay signature")
)
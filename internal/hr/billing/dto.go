package billing

import (
	"time"

	"github.com/google/uuid"
)

type CheckoutRequest struct {
	PlanCode     string `json:"plan_code"`
	BillingCycle string `json:"billing_cycle"` // monthly | yearly
	CouponCode   string `json:"coupon_code,omitempty"`
}

type CheckoutResponse struct {
	FreeActivation bool      `json:"free_activation"`
	KeyID          string    `json:"key_id,omitempty"`
	OrderID        string    `json:"order_id,omitempty"`
	AmountPaise    int64     `json:"amount_paise"`
	Currency       string    `json:"currency"`
	InvoiceID      uuid.UUID `json:"invoice_id"`
	InvoiceNumber  string    `json:"invoice_number"`
	PlanCode       string    `json:"plan_code"`
	BillingCycle   string    `json:"billing_cycle"`
	Subtotal       float64   `json:"subtotal"`
	DiscountAmount float64   `json:"discount_amount"`
	Total          float64   `json:"total"`
}

type VerifyRazorpayRequest struct {
	RazorpayOrderID   string `json:"razorpay_order_id"`
	RazorpayPaymentID string `json:"razorpay_payment_id"`
	RazorpaySignature string `json:"razorpay_signature"`
}

type PreviewCouponRequest struct {
	Code         string  `json:"code"`
	PlanCode     string  `json:"plan_code"`
	BillingCycle string  `json:"billing_cycle"`
	BaseAmount   float64 `json:"base_amount"`
}

type CreateCouponRequest struct {
	Code                string     `json:"code"`
	Description         *string    `json:"description,omitempty"`
	DiscountType        string     `json:"discount_type"` // percent | fixed_amount
	DiscountValue       float64    `json:"discount_value"`
	MaxRedemptions      *int       `json:"max_redemptions,omitempty"`
	ValidUntil          *time.Time `json:"valid_until,omitempty"`
	ApplicablePlanCodes []string   `json:"applicable_plan_codes,omitempty"`
	MinBillingCycle     *string    `json:"min_billing_cycle,omitempty"`
}

type ExtendTrialRequest struct {
	Days int `json:"days"`
}

type CancelSubRequest struct {
	Immediate bool   `json:"immediate"`
	Reason    string `json:"reason,omitempty"`
}

type RecordManualPaymentRequest struct {
	InvoiceID         *uuid.UUID `json:"invoice_id,omitempty"`
	Amount            float64    `json:"amount"`
	Method            string     `json:"method"` // upi | bank_transfer | cash | cheque | card
	BillingCycle      string     `json:"billing_cycle,omitempty"`
	ReferenceNumber   *string    `json:"reference_number,omitempty"`
	Notes             *string    `json:"notes,omitempty"`
	RenewSubscription bool       `json:"renew_subscription"`
}

type RefundPaymentRequest struct {
	Amount float64 `json:"amount"`
	Reason string  `json:"reason"`
}

type ProvisionCompanyRequest struct {
	CompanyID       int64     `json:"company_id"`
	CompanyUUID     uuid.UUID `json:"company_uuid"`
	OwnerUserID     uuid.UUID `json:"owner_user_id"`
	CompanyName     string    `json:"company_name"`
	CompanySlug     string    `json:"company_slug"`
	Timezone        string    `json:"timezone,omitempty"`
	DefaultSiteName string    `json:"default_site_name,omitempty"`
	TrialDays       int       `json:"trial_days,omitempty"`
}

type CreateHRLocationRequest struct {
	Name     string  `json:"name"`
	Code     *string `json:"code,omitempty"`
	Timezone string  `json:"timezone,omitempty"`
	Address  *string `json:"address,omitempty"`
}

type HRLocationRow struct {
	ID        int64   `json:"id"`
	CompanyID int64   `json:"company_id"`
	Name      string  `json:"name"`
	Code      *string `json:"code,omitempty"`
	Timezone  string  `json:"timezone"`
	Address   *string `json:"address,omitempty"`
	IsDefault bool    `json:"is_default"`
	IsActive  bool    `json:"is_active"`
}
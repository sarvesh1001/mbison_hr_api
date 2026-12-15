package billing

import (
	"time"

	"github.com/google/uuid"
)

const DefaultHRPlanCode = "hr_pro"

type Plan struct {
	Code            string         `json:"code"`
	Name            string         `json:"name"`
	Description     *string        `json:"description,omitempty"`
	PricingModel    string         `json:"pricing_model"`
	PriceMonthlyINR float64        `json:"price_monthly_inr"`
	PriceYearlyINR  float64        `json:"price_yearly_inr"`
	MaxEmployees    int            `json:"max_employees"`
	MaxDevices      int            `json:"max_devices"`
	TrialDays       int            `json:"trial_days"`
	Features        map[string]any `json:"features"`
	IsPublic        bool           `json:"is_public"`
	IsActive        bool           `json:"is_active"`
}

type CompanyOverviewRow struct {
	CompanyID          int64      `json:"company_id"`
	CompanyUUID        uuid.UUID  `json:"company_uuid"`
	Name               string     `json:"name"`
	Slug               string     `json:"slug"`
	Status             string     `json:"status"`
	PlanCode           string     `json:"plan_code"`
	SubscriptionStatus string     `json:"subscription_status"`
	Timezone           string     `json:"timezone"`
	TrialEndsAt        *time.Time `json:"trial_ends_at,omitempty"`
	CurrentPeriodStart *time.Time `json:"current_period_start,omitempty"`
	CurrentPeriodEnd   *time.Time `json:"current_period_end,omitempty"`
	GracePeriodEndsAt  *time.Time `json:"grace_period_ends_at,omitempty"`
	ActiveEmployees    int64      `json:"active_employees"`
	ActiveDevices      int64      `json:"active_devices"`
	CreatedAt          time.Time  `json:"created_at"`
}

type Subscription struct {
	SubscriptionID    uuid.UUID  `json:"subscription_id"`
	CompanyID         int64      `json:"company_id"`
	PlanCode          string     `json:"plan_code"`
	Status            string     `json:"status"`
	BillingCycle      string     `json:"billing_cycle"`
	DurationDays      int        `json:"duration_days"`
	PeriodStart       time.Time  `json:"period_start"`
	PeriodEnd         time.Time  `json:"period_end"`
	PriceLockedIn     float64    `json:"price_locked_in"`
	Currency          string     `json:"currency"`
	CancelAtPeriodEnd bool       `json:"cancel_at_period_end"`
	CanceledAt        *time.Time `json:"canceled_at,omitempty"`
	CancelReason      *string    `json:"cancel_reason,omitempty"`
	Gateway           *string    `json:"gateway,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

type Coupon struct {
	CouponID            uuid.UUID  `json:"coupon_id"`
	Code                string     `json:"code"`
	Description         *string    `json:"description,omitempty"`
	DiscountType        string     `json:"discount_type"`
	DiscountValue       float64    `json:"discount_value"`
	MaxRedemptions      *int       `json:"max_redemptions,omitempty"`
	CurrentRedemptions  int        `json:"current_redemptions"`
	ValidFrom           time.Time  `json:"valid_from"`
	ValidUntil          *time.Time `json:"valid_until,omitempty"`
	ApplicablePlanCodes []string   `json:"applicable_plan_codes,omitempty"`
	MinBillingCycle     *string    `json:"min_billing_cycle,omitempty"`
	IsActive            bool       `json:"is_active"`
	CreatedAt           time.Time  `json:"created_at"`
}

type Invoice struct {
	InvoiceID      uuid.UUID     `json:"invoice_id"`
	CompanyID      int64         `json:"company_id"`
	SubscriptionID *uuid.UUID    `json:"subscription_id,omitempty"`
	InvoiceNumber  string        `json:"invoice_number"`
	InvoiceDate    time.Time     `json:"invoice_date"`
	PeriodStart    *time.Time    `json:"period_start,omitempty"`
	PeriodEnd      *time.Time    `json:"period_end,omitempty"`
	Currency       string        `json:"currency"`
	Subtotal       float64       `json:"subtotal"`
	DiscountAmount float64       `json:"discount_amount"`
	TaxAmount      float64       `json:"tax_amount"`
	Total          float64       `json:"total"`
	Status         string        `json:"status"`
	PaidAt         *time.Time    `json:"paid_at,omitempty"`
	Notes          *string       `json:"notes,omitempty"`
	Items          []InvoiceItem `json:"items,omitempty"`
	CreatedAt      time.Time     `json:"created_at"`
}

type InvoiceItem struct {
	ItemID      uuid.UUID  `json:"item_id"`
	Description string     `json:"description"`
	PlanCode    *string    `json:"plan_code,omitempty"`
	Quantity    float64    `json:"quantity"`
	UnitPrice   float64    `json:"unit_price"`
	Amount      float64    `json:"amount"`
	PeriodStart *time.Time `json:"period_start,omitempty"`
	PeriodEnd   *time.Time `json:"period_end,omitempty"`
}

type Payment struct {
	PaymentID       uuid.UUID  `json:"payment_id"`
	CompanyID       int64      `json:"company_id"`
	InvoiceID       *uuid.UUID `json:"invoice_id,omitempty"`
	Amount          float64    `json:"amount"`
	Currency        string     `json:"currency"`
	Status          string     `json:"status"`
	Method          *string    `json:"method,omitempty"`
	Gateway         *string    `json:"gateway,omitempty"`
	ReferenceNumber *string    `json:"reference_number,omitempty"`
	Notes           *string    `json:"notes,omitempty"`
	PaidAt          *time.Time `json:"paid_at,omitempty"`
	RefundedAt      *time.Time `json:"refunded_at,omitempty"`
	RefundReason    *string    `json:"refund_reason,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
}
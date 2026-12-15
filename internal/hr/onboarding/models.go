package onboarding

import (
	"time"

	"github.com/google/uuid"
)

type CompanyProfile struct {
	CompanyID        int64      `json:"company_id"`
	CompanyUUID      uuid.UUID  `json:"company_uuid"`
	Name             string     `json:"name"`
	Slug             string     `json:"slug"`
	Status           string     `json:"status"`
	PlanCode         string     `json:"plan_code"`
	Timezone         string     `json:"timezone"`
	TrialEndsAt      *time.Time `json:"trial_ends_at,omitempty"`
	CurrentPeriodEnd *time.Time `json:"current_period_end,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

type AccessSummary struct {
	HRActivated        bool       `json:"hr_activated"`
	SubscriptionStatus string     `json:"subscription_status,omitempty"`
	PlanCode           string     `json:"plan_code,omitempty"`
	HasHRProfile       bool       `json:"has_hr_profile"`
	RoleName           string     `json:"role_name,omitempty"`
	EmployeeID         *uuid.UUID `json:"employee_id,omitempty"`
	Permissions        []string   `json:"permissions"`
}
package leave

import "github.com/google/uuid"

type CreateLeaveTypeRequest struct {
	Code               string  `json:"code"`
	Name               string  `json:"name"`
	Description        *string `json:"description,omitempty"`
	IsPaid             *bool   `json:"is_paid,omitempty"`
	AnnualQuota        float64 `json:"annual_quota"`
	RequiresDocument   bool    `json:"requires_document,omitempty"`
	MaxConsecutiveDays *int    `json:"max_consecutive_days,omitempty"`
	IsRestricted       bool    `json:"is_restricted,omitempty"`
}

type UpdateLeaveTypeRequest struct {
	Code               *string  `json:"code,omitempty"`
	Name               *string  `json:"name,omitempty"`
	Description        *string  `json:"description,omitempty"`
	IsPaid             *bool    `json:"is_paid,omitempty"`
	AnnualQuota        *float64 `json:"annual_quota,omitempty"`
	RequiresDocument   *bool    `json:"requires_document,omitempty"`
	MaxConsecutiveDays *int     `json:"max_consecutive_days,omitempty"`
	ClearMaxDays       bool     `json:"clear_max_consecutive_days,omitempty"`
	IsRestricted       *bool    `json:"is_restricted,omitempty"`
	IsActive           *bool    `json:"is_active,omitempty"`
}

type UpsertPolicyRuleRequest struct {
	LeaveTypeID   uuid.UUID  `json:"leave_type_id"`
	ScopeType     string     `json:"scope_type"` // company | department | designation | employee
	DepartmentID  *uuid.UUID `json:"department_id,omitempty"`
	DesignationID *uuid.UUID `json:"designation_id,omitempty"`
	EmployeeID    *uuid.UUID `json:"employee_id,omitempty"`
	AnnualQuota   float64    `json:"annual_quota"`
	IsEligible    *bool      `json:"is_eligible,omitempty"`
	Notes         *string    `json:"notes,omitempty"`
}

type GrantEmployeeLeaveRequest struct {
	EmployeeID  uuid.UUID `json:"employee_id"`
	LeaveTypeID uuid.UUID `json:"leave_type_id"`
	Days        float64   `json:"days"`
	Year        int       `json:"year,omitempty"`
	Notes       *string   `json:"notes,omitempty"`
}

type ApplyLeaveRequest struct {
	EmployeeID    uuid.UUID `json:"employee_id"`
	LeaveTypeID   uuid.UUID `json:"leave_type_id"`
	StartDate     string    `json:"start_date"`
	EndDate       string    `json:"end_date"`
	Reason        string    `json:"reason"`
	AttachmentURL string    `json:"attachment_url,omitempty"`
}

type ReviewLeaveRequest struct {
	Approve bool   `json:"approve"`
	Note    string `json:"note"`
}

type ListRequestsFilter struct {
	EmployeeID *uuid.UUID
	Status     string
	Limit      int
	Offset     int
}

type RequestMeta struct {
	IPAddress string
	UserAgent string
}

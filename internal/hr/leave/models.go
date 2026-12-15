package leave

import (
	"time"

	"github.com/google/uuid"
)

const (
	StatusPending   = "pending"
	StatusApproved  = "approved"
	StatusRejected  = "rejected"
	StatusCancelled = "cancelled"

	ScopeCompany     = "company"
	ScopeDepartment  = "department"
	ScopeDesignation = "designation"
	ScopeEmployee    = "employee"
)

type LeaveType struct {
	LeaveTypeID        uuid.UUID `json:"leave_type_id"`
	CompanyID          int64     `json:"company_id"`
	Code               string    `json:"code"`
	Name               string    `json:"name"`
	Description        *string   `json:"description,omitempty"`
	IsPaid             bool      `json:"is_paid"`
	AnnualQuota        float64   `json:"annual_quota"`
	RequiresDocument   bool      `json:"requires_document"`
	MaxConsecutiveDays *int      `json:"max_consecutive_days,omitempty"`
	IsRestricted       bool      `json:"is_restricted"`
	IsActive           bool      `json:"is_active"`
	CreatedAt          time.Time `json:"created_at"`
}

type LeavePolicyRule struct {
	RuleID          uuid.UUID  `json:"rule_id"`
	CompanyID       int64      `json:"company_id"`
	LeaveTypeID     uuid.UUID  `json:"leave_type_id"`
	LeaveTypeCode   string     `json:"leave_type_code,omitempty"`
	LeaveTypeName   string     `json:"leave_type_name,omitempty"`
	ScopeType       string     `json:"scope_type"`
	DepartmentID    *uuid.UUID `json:"department_id,omitempty"`
	DepartmentName  *string    `json:"department_name,omitempty"`
	DesignationID   *uuid.UUID `json:"designation_id,omitempty"`
	DesignationName *string    `json:"designation_name,omitempty"`
	EmployeeID      *uuid.UUID `json:"employee_id,omitempty"`
	EmployeeName    *string    `json:"employee_name,omitempty"`
	AnnualQuota     float64    `json:"annual_quota"`
	IsEligible      bool       `json:"is_eligible"`
	Notes           *string    `json:"notes,omitempty"`
	IsActive        bool       `json:"is_active"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type LeaveBalance struct {
	CompanyID          int64     `json:"company_id"`
	EmployeeID         uuid.UUID `json:"employee_id"`
	LeaveTypeID        uuid.UUID `json:"leave_type_id"`
	LeaveTypeCode      string    `json:"leave_type_code"`
	LeaveTypeName      string    `json:"leave_type_name"`
	Description        *string   `json:"description,omitempty"`
	IsPaid             bool      `json:"is_paid"`
	RequiresDocument   bool      `json:"requires_document"`
	MaxConsecutiveDays *int      `json:"max_consecutive_days,omitempty"`
	IsRestricted       bool      `json:"is_restricted"`
	PolicySource       string    `json:"policy_source"` // employee | designation | department | company | default
	Year               int       `json:"year"`
	Allocated          float64   `json:"allocated"`
	Used               float64   `json:"used"`
	Pending            float64   `json:"pending"`
	Available          float64   `json:"available"`
}

type LeaveRequest struct {
	RequestID     uuid.UUID  `json:"request_id"`
	CompanyID     int64      `json:"company_id"`
	EmployeeID    uuid.UUID  `json:"employee_id"`
	EmployeeCode  string     `json:"employee_code,omitempty"`
	EmployeeName  string     `json:"employee_name,omitempty"`
	LeaveTypeID   uuid.UUID  `json:"leave_type_id"`
	LeaveTypeCode string     `json:"leave_type_code,omitempty"`
	LeaveTypeName string     `json:"leave_type_name,omitempty"`
	StartDate     string     `json:"start_date"`
	EndDate       string     `json:"end_date"`
	TotalDays     float64    `json:"total_days"`
	Reason        *string    `json:"reason,omitempty"`
	AttachmentURL *string    `json:"attachment_url,omitempty"`
	Status        string     `json:"status"`
	ReviewedBy    *uuid.UUID `json:"reviewed_by,omitempty"`
	ReviewedAt    *time.Time `json:"reviewed_at,omitempty"`
	ReviewNote    *string    `json:"review_note,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

type employeeMeta struct {
	EmployeeID     uuid.UUID
	UserID         *uuid.UUID
	FullName       string
	WorkLocationID *int64
	DepartmentID   *uuid.UUID
	DesignationID  *uuid.UUID
}

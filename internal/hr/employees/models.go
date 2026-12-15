package employees

import (
	"time"

	"github.com/google/uuid"
)

const (
	StatusActive    = "active"
	StatusOnNotice  = "on_notice"
	StatusExited    = "exited"
	StatusSuspended = "suspended"
)

type Employee struct {
	EmployeeID       uuid.UUID  `json:"employee_id"`
	CompanyID        int64      `json:"company_id"`
	UserID           *uuid.UUID `json:"user_id,omitempty"`
	EmployeeCode     string     `json:"employee_code"`
	BiometricCode    *string    `json:"biometric_code,omitempty"`
	FullName         string     `json:"full_name"`
	Phone            string     `json:"phone,omitempty"`
	HasPhone         bool       `json:"has_phone"`
	Email            *string    `json:"email,omitempty"`
	DepartmentID     *uuid.UUID `json:"department_id,omitempty"`
	DesignationID    *uuid.UUID `json:"designation_id,omitempty"`
	WorkLocationID   *int64     `json:"work_location_id,omitempty"`
	ReportsTo        *uuid.UUID `json:"reports_to,omitempty"`
	HireDate         string     `json:"hire_date"`
	ExitDate         *string    `json:"exit_date,omitempty"`
	EmploymentStatus string     `json:"employment_status"`
	IsActive         bool       `json:"is_active"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

type encryptedPhone struct {
	Hash  *string
	Enc   []byte
	DEK   *string
	KeyID *uuid.UUID
}

const (
	ImportJobQueued     = "queued"
	ImportJobProcessing = "processing"
	ImportJobCompleted  = "completed"
	ImportJobPartial    = "partial"
	ImportJobFailed     = "failed"
)

type ImportJobError struct {
	Row          int    `json:"row"`
	EmployeeCode string `json:"employee_code,omitempty"`
	Error        string `json:"error"`
}

type ImportJob struct {
	JobID        uuid.UUID        `json:"job_id"`
	CompanyID    int64            `json:"company_id"`
	RequestedBy  uuid.UUID        `json:"requested_by"`
	Status       string           `json:"status"`
	TotalRows    int              `json:"total_rows"`
	CreatedCount int              `json:"created_count"`
	FailedCount  int              `json:"failed_count"`
	Errors       []ImportJobError `json:"errors,omitempty"`
	StartedAt    *time.Time       `json:"started_at,omitempty"`
	CompletedAt  *time.Time       `json:"completed_at,omitempty"`
	CreatedAt    time.Time        `json:"created_at"`
	UpdatedAt    time.Time        `json:"updated_at"`
}
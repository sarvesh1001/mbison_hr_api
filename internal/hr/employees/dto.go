package employees

import "github.com/google/uuid"


type CreateEmployeeInput struct {
	EmployeeCode   string     `json:"employee_code"`
	BiometricCode  *string    `json:"biometric_code,omitempty"`
	FullName       string     `json:"full_name"`
	Phone          string     `json:"phone,omitempty"`
	Email          *string    `json:"email,omitempty"`
	DepartmentID   *uuid.UUID `json:"department_id,omitempty"`
	DesignationID  *uuid.UUID `json:"designation_id,omitempty"`
	WorkLocationID *int64     `json:"work_location_id,omitempty"`
	ReportsTo      *uuid.UUID `json:"reports_to,omitempty"`
	HireDate       string     `json:"hire_date,omitempty"` // YYYY-MM-DD

	// Friendly CSV/import resolvers (accepts ID/UUID, Code, or Name)
	WorkLocation string `json:"work_location,omitempty"`
	Department   string `json:"department,omitempty"`
	Designation  string `json:"designation,omitempty"`

	// Optional: set true ONLY if this employee should log into the HR PWA
	CreateLogin bool   `json:"create_login,omitempty"`
	LoginPass   string `json:"login_password,omitempty"`
	HRRoleName  string `json:"hr_role_name,omitempty"` // default "employee"
}

type UpdateEmployeeRequest struct {
	EmployeeCode     *string    `json:"employee_code,omitempty"`
	BiometricCode    *string    `json:"biometric_code,omitempty"`
	FullName         *string    `json:"full_name,omitempty"`
	Phone            *string    `json:"phone,omitempty"`
	Email            *string    `json:"email,omitempty"`
	DepartmentID     *uuid.UUID `json:"department_id,omitempty"`
	ClearDepartment  bool       `json:"clear_department,omitempty"`
	DesignationID    *uuid.UUID `json:"designation_id,omitempty"`
	ClearDesignation bool       `json:"clear_designation,omitempty"`
	WorkLocationID   *int64     `json:"work_location_id,omitempty"`
	ClearLocation    bool       `json:"clear_location,omitempty"`
	ReportsTo        *uuid.UUID `json:"reports_to,omitempty"`
	ClearReportsTo   bool       `json:"clear_reports_to,omitempty"`
	HireDate         *string    `json:"hire_date,omitempty"`
	EmploymentStatus *string    `json:"employment_status,omitempty"`
	IsActive         *bool      `json:"is_active,omitempty"`

	// Optional: link login to an existing biometric-only employee
	CreateLogin bool   `json:"create_login,omitempty"`
	LoginPass   string `json:"login_password,omitempty"`
	HRRoleName  string `json:"hr_role_name,omitempty"`
}

type ExitEmployeeRequest struct {
	ExitDate string `json:"exit_date,omitempty"` // YYYY-MM-DD (default today)
	Reason   string `json:"reason,omitempty"`
}

type ListFilter struct {
	Search         string
	ActiveOnly     bool
	WorkLocationID *int64
	DepartmentID   *uuid.UUID
	Status         string
}

type RequestMeta struct {
	IPAddress string
	UserAgent string
}

type BulkEnqueueResponse struct {
	Job         *ImportJob `json:"job"`
	PollAfterMs int        `json:"poll_after_ms"`
}
package payroll

import (
	"time"

	"github.com/google/uuid"
)

type SalaryComponent struct {
	Code   string  `json:"code"`
	Amount float64 `json:"amount"`
}

type PayrollComponent struct {
	ComponentID   uuid.UUID `json:"component_id"`
	CompanyID     int64     `json:"company_id"`
	ComponentCode string    `json:"component_code"`
	ComponentType string    `json:"component_type"` // earning | deduction | employer_contribution
	Description   string    `json:"description"`
	IsTaxable     bool      `json:"is_taxable"`
	IsSystem      bool      `json:"is_system"`
	IsActive      bool      `json:"is_active"`
}

type SalaryStructure struct {
	SalaryID      uuid.UUID         `json:"salary_id"`
	CompanyID     int64             `json:"company_id"`
	EmployeeID    uuid.UUID         `json:"employee_id"`
	EmployeeCode  string            `json:"employee_code,omitempty"`
	EmployeeName  string            `json:"employee_name,omitempty"`
	EffectiveFrom string            `json:"effective_from"`
	EffectiveTo   *string           `json:"effective_to,omitempty"`
	MonthlyGross  float64           `json:"monthly_gross"`
	Components    []SalaryComponent `json:"components"`
	PFEnabled     bool              `json:"pf_enabled"`
	ESIEnabled    bool              `json:"esi_enabled"`
	PTEnabled     bool              `json:"pt_enabled"`
	TDSEnabled    bool              `json:"tds_enabled"`
	MonthlyTDS    float64           `json:"monthly_tds"`
	CreatedAt     time.Time         `json:"created_at"`
}

// SalaryTemplate is a hierarchical default salary configuration applied to
// employees who do not have an explicit employee_salary_structures row.
// Resolution priority: designation > department > company.
type SalaryTemplate struct {
	TemplateID      uuid.UUID         `json:"template_id"`
	CompanyID       int64             `json:"company_id"`
	ScopeType       string            `json:"scope_type"` // company | department | designation
	DepartmentID    *uuid.UUID        `json:"department_id,omitempty"`
	DepartmentName  *string           `json:"department_name,omitempty"`
	DesignationID   *uuid.UUID        `json:"designation_id,omitempty"`
	DesignationName *string           `json:"designation_name,omitempty"`
	Name            string            `json:"name"`
	MonthlyGross    float64           `json:"monthly_gross"`
	Components      []SalaryComponent `json:"components"`
	PFEnabled       bool              `json:"pf_enabled"`
	ESIEnabled      bool              `json:"esi_enabled"`
	PTEnabled       bool              `json:"pt_enabled"`
	IsActive        bool              `json:"is_active"`
	CreatedAt       time.Time         `json:"created_at"`
}

// UnassignedSalaryEmployee is an active employee with no explicit salary
// structure and no matching salary template — HR must configure them before
// payroll can pay them correctly.
type UnassignedSalaryEmployee struct {
	EmployeeID      uuid.UUID `json:"employee_id"`
	EmployeeCode    string    `json:"employee_code"`
	FullName        string    `json:"full_name"`
	DepartmentName  *string   `json:"department_name,omitempty"`
	DesignationName *string   `json:"designation_name,omitempty"`
}

type AttendanceRule struct {
	RuleID          uuid.UUID `json:"rule_id"`
	CompanyID       int64     `json:"company_id"`
	RuleType        string    `json:"rule_type"`        // overtime | late | absent
	ComponentCode   string    `json:"component_code"`
	CalculationType string    `json:"calculation_type"` // multiplier | percentage | flat
	BasedOn         string    `json:"based_on"`         // daily | hourly
	ThresholdMins   int       `json:"threshold_mins"`
	Value           float64   `json:"value"`
	IsActive        bool      `json:"is_active"`
}

type EmployeeFine struct {
	FineID        uuid.UUID  `json:"fine_id"`
	CompanyID     int64      `json:"company_id"`
	EmployeeID    uuid.UUID  `json:"employee_id"`
	EmployeeCode  string     `json:"employee_code,omitempty"`
	EmployeeName  string     `json:"employee_name,omitempty"`
	FineDate      string     `json:"fine_date"`
	Amount        float64    `json:"amount"`
	Reason        *string    `json:"reason,omitempty"`
	ComponentCode string     `json:"component_code"`
	PayrollRunID  *uuid.UUID `json:"payroll_run_id,omitempty"`
	IsProcessed   bool       `json:"is_processed"`
	CreatedAt     time.Time  `json:"created_at"`
}

type EmployeeLoan struct {
	LoanID        uuid.UUID `json:"loan_id"`
	CompanyID     int64     `json:"company_id"`
	EmployeeID    uuid.UUID `json:"employee_id"`
	EmployeeCode  string    `json:"employee_code,omitempty"`
	EmployeeName  string    `json:"employee_name,omitempty"`
	Principal     float64   `json:"principal"`
	EMIAmount     float64   `json:"emi_amount"`
	TotalEMIs     int       `json:"total_emis"`
	PaidEMIs      int       `json:"paid_emis"`
	ComponentCode string    `json:"component_code"`
	Status        string    `json:"status"` // active | closed
	CreatedAt     time.Time `json:"created_at"`
}

type PayrollRun struct {
	RunID          uuid.UUID  `json:"run_id"`
	CompanyID      int64      `json:"company_id"`
	WorkLocationID *int64     `json:"work_location_id,omitempty"`
	PeriodStart    string     `json:"period_start"`
	PeriodEnd      string     `json:"period_end"`
	Status         string     `json:"status"`
	TotalEmployees int        `json:"total_employees"`
	ProcessedCount int        `json:"processed_count"`
	FailedCount    int        `json:"failed_count"`
	TotalGross     float64    `json:"total_gross"`
	TotalDeduction float64    `json:"total_deduction"`
	TotalNet       float64    `json:"total_net"`
	CreatedBy      *uuid.UUID `json:"created_by,omitempty"`
	ApprovedBy     *uuid.UUID `json:"approved_by,omitempty"`
	ApprovedAt     *time.Time `json:"approved_at,omitempty"`
	PaidAt         *time.Time `json:"paid_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type PayrollItem struct {
	ItemID       uuid.UUID    `json:"item_id"`
	RunID        uuid.UUID    `json:"run_id"`
	CompanyID    int64        `json:"company_id"`
	EmployeeID   uuid.UUID    `json:"employee_id"`
	EmployeeCode string       `json:"employee_code"`
	EmployeeName string       `json:"employee_name"`
	TotalDays    float64      `json:"total_days"`
	PayableDays  float64      `json:"payable_days"`
	UnpaidDays   float64      `json:"unpaid_days"`
	GrossAmount  float64      `json:"gross_amount"`
	Deductions   float64      `json:"deductions"`
	NetAmount    float64      `json:"net_amount"`
	Lines        []LedgerLine `json:"lines,omitempty"`
}
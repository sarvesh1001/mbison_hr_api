package payroll

import "github.com/google/uuid"

type SetSalaryStructureRequest struct {
	EmployeeID    uuid.UUID         `json:"employee_id"`
	EffectiveFrom string            `json:"effective_from"`
	MonthlyGross  float64           `json:"monthly_gross"`
	Components    []SalaryComponent `json:"components"`
	PFEnabled     bool              `json:"pf_enabled"`
	ESIEnabled    bool              `json:"esi_enabled"`
	PTEnabled     bool              `json:"pt_enabled"`
	TDSEnabled    bool              `json:"tds_enabled"`
	MonthlyTDS    float64           `json:"monthly_tds"`
}

// UpsertSalaryTemplateRequest creates (or replaces) the active salary template
// for a given scope. There is at most one active template per
// (scope_type, department_id, designation_id) tuple.
type UpsertSalaryTemplateRequest struct {
	ScopeType     string            `json:"scope_type"` // company | department | designation
	DepartmentID  *uuid.UUID        `json:"department_id,omitempty"`
	DesignationID *uuid.UUID        `json:"designation_id,omitempty"`
	Name          string            `json:"name"`
	MonthlyGross  float64           `json:"monthly_gross"`
	Components    []SalaryComponent `json:"components"`
	PFEnabled     bool              `json:"pf_enabled"`
	ESIEnabled    bool              `json:"esi_enabled"`
	PTEnabled     bool              `json:"pt_enabled"`
}

type CreateComponentRequest struct {
	ComponentCode string `json:"component_code"`
	ComponentType string `json:"component_type"`
	Description   string `json:"description"`
	IsTaxable     bool   `json:"is_taxable"`
}

type CreateAttendanceRuleRequest struct {
	RuleType        string  `json:"rule_type"`        // overtime | late | absent
	ComponentCode   string  `json:"component_code"`
	CalculationType string  `json:"calculation_type"` // multiplier | percentage | flat
	BasedOn         string  `json:"based_on"`         // daily | hourly
	ThresholdMins   int     `json:"threshold_mins"`
	Value           float64 `json:"value"`
}

type CreateFineRequest struct {
	EmployeeID    uuid.UUID `json:"employee_id"`
	FineDate      string    `json:"fine_date"` // YYYY-MM-DD
	Amount        float64   `json:"amount"`
	Reason        string    `json:"reason"`
	ComponentCode string    `json:"component_code,omitempty"`
}

type CreateLoanRequest struct {
	EmployeeID    uuid.UUID `json:"employee_id"`
	Principal     float64   `json:"principal"`
	EMIAmount     float64   `json:"emi_amount"`
	TotalEMIs     int       `json:"total_emis"`
	FirstDueDate  string    `json:"first_due_date,omitempty"` // YYYY-MM-DD
	ComponentCode string    `json:"component_code,omitempty"`
}

type CreateRunRequest struct {
	PeriodStart    string `json:"period_start"`
	PeriodEnd      string `json:"period_end"`
	WorkLocationID *int64 `json:"work_location_id,omitempty"`
}

type RequestMeta struct {
	IPAddress string
	UserAgent string
}
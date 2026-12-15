package payroll

import "github.com/bhavikachhabra/mbison-hr-api/internal/apperr"

var (
	ErrRunNotFound            = apperr.NotFound("RUN_NOT_FOUND", "payroll run not found")
	ErrPayslipNotFound        = apperr.NotFound("PAYSLIP_NOT_FOUND", "payslip not found")
	ErrEmployeeNotFound       = apperr.NotFound("EMPLOYEE_NOT_FOUND", "active employee not found in this company")
	ErrRuleNotFound           = apperr.NotFound("RULE_NOT_FOUND", "payroll attendance rule not found")
	ErrFineNotFound           = apperr.NotFound("FINE_NOT_FOUND", "fine not found or already processed")
	ErrTemplateNotFound       = apperr.NotFound("TEMPLATE_NOT_FOUND", "salary template not found")
	ErrInvalidPeriod          = apperr.Validation("INVALID_PERIOD", "valid period_start and period_end (end >= start) required")
	ErrPeriodLocked           = apperr.Conflict("PERIOD_LOCKED", "payroll period overlaps an already locked payroll period")
	ErrInvalidState           = apperr.Conflict("INVALID_STATE", "payroll run is not in a valid state for this action")
	ErrNoEligibleEmployees    = apperr.Validation("NO_ELIGIBLE_EMPLOYEES", "no active employees with salary structures or salary templates found")
	ErrRunHasFailedJobs       = apperr.Conflict("RUN_HAS_FAILED_JOBS", "resolve or re-execute failed employee jobs before approving")
	ErrInvalidSalaryInput     = apperr.Validation("INVALID_SALARY", "employee_id and non-negative monthly_gross (or non-empty components) are required")
	ErrInvalidTemplateInput   = apperr.Validation("INVALID_TEMPLATE", "valid scope_type, name, and matching department/designation are required")
	ErrInvalidRuleInput       = apperr.Validation("INVALID_RULE", "valid rule_type, component_code, calculation_type, and based_on are required")
	ErrInvalidFineInput       = apperr.Validation("INVALID_FINE", "employee_id, fine_date, and positive amount are required")
	ErrInvalidLoanInput       = apperr.Validation("INVALID_LOAN", "employee_id, positive principal, positive emi_amount, and total_emis >= 1 are required")
	ErrForbiddenPayslipAccess = apperr.Forbidden("FORBIDDEN", "you can only view your own payslip")
)
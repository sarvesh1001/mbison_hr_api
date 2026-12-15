package resolution

import "github.com/bhavikachhabra/mbison-hr-api/internal/apperr"

var (
	ErrPayrollLocked     = apperr.Conflict("PAYROLL_LOCKED", "attendance for this day is locked by payroll")
	ErrInvalidDate       = apperr.Validation("INVALID_DATE", "valid date (YYYY-MM-DD) is required")
	ErrInvalidDates      = apperr.Validation("INVALID_DATES", "valid start_date and end_date (end >= start) are required")
	ErrInvalidMarkStatus = apperr.Validation("INVALID_STATUS", "status must be present, absent, half_day, late, or exempt")
	ErrEmptyMarkBatch    = apperr.Validation("EMPTY_ENTRIES", "entries array must contain between 1 and 500 items")
	ErrEmployeeNotFound  = apperr.NotFound("EMPLOYEE_NOT_FOUND", "active employee not found in this company")
)
package reports

import "github.com/bhavikachhabra/mbison-hr-api/internal/apperr"

var (
	ErrInvalidDate      = apperr.Validation("INVALID_DATE", "date must be YYYY-MM-DD")
	ErrInvalidMonth     = apperr.Validation("INVALID_MONTH", "month must be YYYY-MM")
	ErrEmployeeNotFound = apperr.NotFound("EMPLOYEE_NOT_FOUND", "employee not found")
	ErrRunNotFound      = apperr.NotFound("RUN_NOT_FOUND", "payroll run not found")
	ErrForbiddenReport  = apperr.Forbidden("FORBIDDEN", "you do not have access to this employee report")
)
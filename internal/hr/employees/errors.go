package employees

import "github.com/bhavikachhabra/mbison-hr-api/internal/apperr"

var (
	ErrEmployeeNotFound    = apperr.NotFound("EMPLOYEE_NOT_FOUND", "employee not found")
	ErrInvalidInput        = apperr.Validation("INVALID_INPUT", "employee_code and full_name are required")
	ErrInvalidPhone        = apperr.Validation("INVALID_PHONE", "phone must be a valid +91 mobile number")
	ErrPhoneRequired       = apperr.Validation("PHONE_REQUIRED", "phone is required when create_login=true")
	ErrInvalidHireDate     = apperr.Validation("INVALID_HIRE_DATE", "hire_date must be YYYY-MM-DD")
	ErrInvalidExitDate     = apperr.Validation("INVALID_EXIT_DATE", "exit_date must be YYYY-MM-DD")
	ErrInvalidStatus       = apperr.Validation("INVALID_STATUS", "employment_status must be active, on_notice, suspended, or exited")
	ErrInvalidRole         = apperr.Validation("INVALID_ROLE", "hr role not found")
	ErrInvalidLocation     = apperr.Validation("INVALID_LOCATION", "work_location_id not found in this company")
	ErrInvalidOrgUnit      = apperr.Validation("INVALID_ORG_UNIT", "department_id or designation_id not found in this company")
	ErrInvalidManager      = apperr.Validation("INVALID_MANAGER", "reports_to employee not found or cannot reference self")
	ErrEmployeeCodeExists  = apperr.Conflict("EMPLOYEE_CODE_EXISTS", "an employee with this employee_code already exists")
	ErrBiometricCodeExists = apperr.Conflict("BIOMETRIC_CODE_EXISTS", "this biometric_code is already assigned to another employee")
	ErrUserAlreadyLinked   = apperr.Conflict("USER_ALREADY_LINKED", "this login user is already linked to another employee")
	ErrAlreadyExited       = apperr.Conflict("ALREADY_EXITED", "employee has already exited")
	ErrImportJobNotFound  = apperr.NotFound("IMPORT_JOB_NOT_FOUND", "employee import job not found")
	ErrInvalidBulkSize    = apperr.Validation("INVALID_BULK_SIZE", "bulk import must contain between 1 and 5000 rows")
)
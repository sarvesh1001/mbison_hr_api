package onboarding

import "github.com/bhavikachhabra/mbison-hr-api/internal/apperr"

var (
	ErrAlreadyActivated   = apperr.Conflict("ALREADY_ACTIVATED", "HR is already activated for this company")
	ErrCompanyNotFound    = apperr.NotFound("HR_NOT_ACTIVATED", "HR is not activated for this company")
	ErrInvalidPlan        = apperr.Validation("INVALID_PLAN", "invalid HR plan_code")
	ErrInvalidTimezone    = apperr.Validation("INVALID_TIMEZONE", "timezone must be a valid IANA timezone (e.g. Asia/Kolkata)")
	ErrInvalidCompanyName = apperr.Validation("INVALID_COMPANY_NAME", "company_name must not be empty")
)
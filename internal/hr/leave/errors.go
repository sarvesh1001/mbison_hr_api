package leave

import "github.com/bhavikachhabra/mbison-hr-api/internal/apperr"

var (
	ErrLeaveTypeNotFound     = apperr.NotFound("LEAVE_TYPE_NOT_FOUND", "leave type not found")
	ErrLeaveTypeExists       = apperr.Conflict("LEAVE_TYPE_EXISTS", "a leave type with this code already exists")
	ErrInvalidLeaveTypeInput = apperr.Validation("INVALID_INPUT", "code, name, and non-negative annual_quota are required")
	ErrLeaveTypeInactive     = apperr.Validation("LEAVE_TYPE_INACTIVE", "this leave type is inactive")

	ErrPolicyRuleNotFound   = apperr.NotFound("POLICY_RULE_NOT_FOUND", "leave policy rule not found")
	ErrInvalidPolicyScope   = apperr.Validation("INVALID_POLICY_SCOPE", "valid scope_type (company, department, designation, employee) and matching target ID are required")
	ErrNotEligibleForLeave  = apperr.Forbidden("NOT_ELIGIBLE_FOR_LEAVE", "employee is not eligible for this leave type under current policy")
	ErrMaxConsecutiveDays   = apperr.Validation("MAX_CONSECUTIVE_DAYS_EXCEEDED", "requested days exceed max consecutive days allowed for this leave type")

	ErrEmployeeNotFound     = apperr.NotFound("EMPLOYEE_NOT_FOUND", "employee not found in this company")
	ErrInvalidDates         = apperr.Validation("INVALID_DATES", "valid start_date and end_date (YYYY-MM-DD, end >= start) are required")
	ErrCrossYearLeave       = apperr.Validation("CROSS_YEAR_LEAVE", "leave request must start and end within the same calendar year")
	ErrInsufficientBalance  = apperr.Conflict("INSUFFICIENT_LEAVE_BALANCE", "not enough leave balance")
	ErrOverlappingLeave     = apperr.Conflict("OVERLAPPING_LEAVE", "employee already has a pending or approved leave overlapping these dates")
	ErrLeaveRequestNotFound = apperr.NotFound("LEAVE_REQUEST_NOT_FOUND", "leave request not found")
	ErrAlreadyReviewed      = apperr.Conflict("ALREADY_REVIEWED", "leave request has already been processed")
	ErrForbiddenSelfOnly    = apperr.Forbidden("FORBIDDEN", "you can only manage your own leave requests")
)

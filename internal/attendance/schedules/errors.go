package schedules

import "github.com/bhavikachhabra/mbison-hr-api/internal/apperr"

var (
	// Shifts
	ErrShiftNotFound = apperr.NotFound("SHIFT_NOT_FOUND", "shift not found")
	ErrInvalidShift  = apperr.Validation("INVALID_SHIFT", "shift name, start time and end time are required")
	ErrShiftExists   = apperr.Validation("DUPLICATE_SHIFT_NAME", "a shift with this name already exists in your company")

	// Holidays
	ErrHolidayNotFound = apperr.NotFound("HOLIDAY_NOT_FOUND", "holiday not found")
	ErrInvalidHoliday  = apperr.Validation("INVALID_HOLIDAY", "holiday date and name are required")
	ErrHolidayExists   = apperr.Validation("DUPLICATE_HOLIDAY", "a holiday for this date already exists")

	// Policies
	ErrPolicyNotFound     = apperr.NotFound("ATTENDANCE_POLICY_NOT_FOUND", "attendance policy not found")
	ErrInvalidPolicyScope = apperr.Validation("INVALID_POLICY_SCOPE", "valid scope_type (company, department, designation, employee) and matching target ID are required")
)
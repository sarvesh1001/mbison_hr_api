package schedules

import "github.com/google/uuid"

type RequestMeta struct {
	IPAddress string
	UserAgent string
}

type CreateShiftRequest struct {
	Name                  string  `json:"name"`
	StartTime             string  `json:"start_time"`
	EndTime               string  `json:"end_time"`
	IsOvernight           bool    `json:"is_overnight"`
	BreakMinutes          int     `json:"break_minutes"`
	ExpectedMinutes       int     `json:"expected_minutes"`
	GraceLateMinutes      int     `json:"grace_late_minutes"`
	EarlyExitGraceMins    int     `json:"early_exit_grace_mins"`
	HalfDayMinMinutes     int     `json:"half_day_min_minutes"`
	FullDayMinMinutes     int     `json:"full_day_min_minutes"`
	AllowOvertime         *bool   `json:"allow_overtime"`
	OvertimeThresholdMins int     `json:"overtime_threshold_mins"`
	MaxOvertimeMinsPerDay *int    `json:"max_overtime_mins_per_day"`
	WeeklyOffDays         []int16 `json:"weekly_off_days"`
	IsDefault             bool    `json:"is_default"`
}

type UpdateShiftRequest struct {
	Name                  *string  `json:"name"`
	StartTime             *string  `json:"start_time"`
	EndTime               *string  `json:"end_time"`
	IsOvernight           *bool    `json:"is_overnight"`
	BreakMinutes          *int     `json:"break_minutes"`
	ExpectedMinutes       *int     `json:"expected_minutes"`
	GraceLateMinutes      *int     `json:"grace_late_minutes"`
	EarlyExitGraceMins    *int     `json:"early_exit_grace_mins"`
	HalfDayMinMinutes     *int     `json:"half_day_min_minutes"`
	FullDayMinMinutes     *int     `json:"full_day_min_minutes"`
	AllowOvertime         *bool    `json:"allow_overtime"`
	OvertimeThresholdMins *int     `json:"overtime_threshold_mins"`
	MaxOvertimeMinsPerDay *int     `json:"max_overtime_mins_per_day"`
	ClearMaxOvertime      bool     `json:"clear_max_overtime"`
	WeeklyOffDays         *[]int16 `json:"weekly_off_days"`
	IsDefault             *bool    `json:"is_default"`
	IsActive              *bool    `json:"is_active"`
}

type AssignShiftRequest struct {
	EmployeeID    uuid.UUID `json:"employee_id"`
	ShiftID       uuid.UUID `json:"shift_id"`
	EffectiveFrom string    `json:"effective_from"`
}

type UpsertAttendancePolicyRequest struct {
	ScopeType             string     `json:"scope_type"`
	DepartmentID          *uuid.UUID `json:"department_id,omitempty"`
	DesignationID         *uuid.UUID `json:"designation_id,omitempty"`
	EmployeeID            *uuid.UUID `json:"employee_id,omitempty"`
	ShiftID               *uuid.UUID `json:"shift_id,omitempty"`
	AttendanceRequired    *bool      `json:"attendance_required,omitempty"`
	AllowedLateMinutes    *int       `json:"allowed_late_minutes,omitempty"`
	EarlyExitGraceMins    *int       `json:"early_exit_grace_mins,omitempty"`
	AllowOvertime         *bool      `json:"allow_overtime,omitempty"`
	OvertimeThresholdMins *int       `json:"overtime_threshold_mins,omitempty"`
	MaxOvertimeMinsPerDay *int       `json:"max_overtime_mins_per_day,omitempty"`
	MinHalfDayMinutes     *int       `json:"min_half_day_minutes,omitempty"`
	MinFullDayMinutes     *int       `json:"min_full_day_minutes,omitempty"`
	SingleLateMaxMins     *int       `json:"single_late_max_mins,omitempty"`
	WeeklyOffDays         []int16    `json:"weekly_off_days,omitempty"`
	Notes                 *string    `json:"notes,omitempty"`
}
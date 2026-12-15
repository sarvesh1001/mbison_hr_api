package resolution

import (
	"time"

	"github.com/google/uuid"
)

type PairedEvent struct {
	CheckInEventID  uuid.UUID  `json:"check_in_event_id"`
	CheckOutEventID *uuid.UUID `json:"check_out_event_id,omitempty"`
	CheckInTime     time.Time  `json:"check_in_time"`
	CheckOutTime    *time.Time `json:"check_out_time,omitempty"`
	WorkedMinutes   int        `json:"worked_minutes"`
}

type DailySummary struct {
	SummaryID       uuid.UUID `json:"summary_id"`
	EmployeeID      uuid.UUID `json:"employee_id"`
	EmployeeCode    string    `json:"employee_code,omitempty"`
	EmployeeName    string    `json:"employee_name,omitempty"`
	DepartmentName  *string   `json:"department_name,omitempty"`
	AttendanceDate  string    `json:"attendance_date"`
	Timezone        string    `json:"timezone"`
	Status          string    `json:"status"`
	WorkedMinutes   int       `json:"worked_minutes"`
	ExpectedMinutes int       `json:"expected_minutes"`
	OvertimeMinutes int       `json:"overtime_minutes"`
	LateMinutes     int       `json:"late_minutes"`
	EarlyExitMins   int       `json:"early_exit_mins,omitempty"`
	IsPayable       bool      `json:"is_payable"`
	PayableFraction float64   `json:"payable_fraction"`
	IsFinalized     bool      `json:"is_finalized"`
	IsPayrollLocked bool      `json:"is_payroll_locked"`
	Source          string    `json:"source,omitempty"`
	Notes           string    `json:"notes,omitempty"`
}

type RosterItem struct {
	EmployeeID         uuid.UUID `json:"employee_id"`
	EmployeeCode       string    `json:"employee_code"`
	BiometricCode      *string   `json:"biometric_code,omitempty"`
	FullName           string    `json:"full_name"`
	DepartmentID       *string   `json:"department_id,omitempty"`
	DepartmentName     *string   `json:"department_name,omitempty"`
	WorkLocationID     *int64    `json:"work_location_id,omitempty"`
	WorkLocationName   *string   `json:"work_location_name,omitempty"`
	Status             string    `json:"status"` // "unmarked" or summary status
	WorkedMinutes      int       `json:"worked_minutes"`
	ExpectedMinutes    int       `json:"expected_minutes"`
	LateMinutes        int       `json:"late_minutes"`
	PayableFraction    float64   `json:"payable_fraction"`
	IsFinalized        bool      `json:"is_finalized"`
	IsPayrollLocked    bool      `json:"is_payroll_locked"`
	PunchCount         int       `json:"punch_count"`
	AttendanceRequired bool      `json:"attendance_required"`
	Source             string    `json:"source,omitempty"`
	Notes              string    `json:"notes,omitempty"`
}

// EffectiveConfig is the merged, resolved attendance + shift configuration for
// an employee on a given date. Precedence:
//   employee policy > designation policy > department policy > company policy > defaults
// with the base shift resolved as:
//   employee schedule > policy shift_id > company default shift.
type EffectiveConfig struct {
	EmployeeID            uuid.UUID  `json:"employee_id"`
	PolicySource          string     `json:"policy_source"` // employee | designation | department | company | default
	AttendanceRequired    bool       `json:"attendance_required"`
	ShiftID               *uuid.UUID `json:"shift_id,omitempty"`
	ShiftName             string     `json:"shift_name"`
	StartTime             string     `json:"start_time"`
	EndTime               string     `json:"end_time"`
	IsOvernight           bool       `json:"is_overnight"`
	BreakMinutes          int        `json:"break_minutes"`
	ExpectedMinutes       int        `json:"expected_minutes"`
	AllowedLateMinutes    int        `json:"allowed_late_minutes"`
	EarlyExitGraceMins    int        `json:"early_exit_grace_mins"`
	HalfDayMinMinutes     int        `json:"half_day_min_minutes"`
	FullDayMinMinutes     int        `json:"full_day_min_minutes"`
	AllowOvertime         bool       `json:"allow_overtime"`
	OvertimeThresholdMins int        `json:"overtime_threshold_mins"`
	MaxOvertimeMinsPerDay *int       `json:"max_overtime_mins_per_day,omitempty"`
	SingleLateMaxMins     *int       `json:"single_late_max_mins,omitempty"`
	WeeklyOffDays         []int16    `json:"weekly_off_days"`
}
package schedules

import (
	"time"

	"github.com/google/uuid"
)

const (
	ScopeCompany     = "company"
	ScopeDepartment  = "department"
	ScopeDesignation = "designation"
	ScopeEmployee    = "employee"
)

type Shift struct {
	ShiftID               uuid.UUID `json:"shift_id"`
	CompanyID             int64     `json:"company_id"`
	Name                  string    `json:"name"`
	StartTime             string    `json:"start_time"`
	EndTime               string    `json:"end_time"`
	IsOvernight           bool      `json:"is_overnight"`
	BreakMinutes          int       `json:"break_minutes"`
	ExpectedMinutes       int       `json:"expected_minutes"`
	GraceLateMinutes      int       `json:"grace_late_minutes"`
	EarlyExitGraceMins    int       `json:"early_exit_grace_mins"`
	HalfDayMinMinutes     int       `json:"half_day_min_minutes"`
	FullDayMinMinutes     int       `json:"full_day_min_minutes"`
	AllowOvertime         bool      `json:"allow_overtime"`
	OvertimeThresholdMins int       `json:"overtime_threshold_mins"`
	MaxOvertimeMinsPerDay *int      `json:"max_overtime_mins_per_day,omitempty"`
	WeeklyOffDays         []int16   `json:"weekly_off_days"`
	IsDefault             bool      `json:"is_default"`
	IsActive              bool      `json:"is_active"`
}

type AttendancePolicy struct {
	PolicyID              uuid.UUID  `json:"policy_id"`
	CompanyID             int64      `json:"company_id"`
	ScopeType             string     `json:"scope_type"`
	DepartmentID          *uuid.UUID `json:"department_id,omitempty"`
	DepartmentName        *string    `json:"department_name,omitempty"`
	DesignationID         *uuid.UUID `json:"designation_id,omitempty"`
	DesignationName       *string    `json:"designation_name,omitempty"`
	EmployeeID            *uuid.UUID `json:"employee_id,omitempty"`
	EmployeeName          *string    `json:"employee_name,omitempty"`
	ShiftID               *uuid.UUID `json:"shift_id,omitempty"`
	ShiftName             *string    `json:"shift_name,omitempty"`
	AttendanceRequired    bool       `json:"attendance_required"`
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
	IsActive              bool       `json:"is_active"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at"`
}

type Holiday struct {
	HolidayID      uuid.UUID `json:"holiday_id"`
	CompanyID      int64     `json:"company_id"`
	WorkLocationID *int64    `json:"work_location_id,omitempty"`
	HolidayDate    string    `json:"holiday_date"`
	Name           string    `json:"name"`
	IsPaid         bool      `json:"is_paid"`
}
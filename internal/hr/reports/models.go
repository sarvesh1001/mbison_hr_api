package reports

import "github.com/google/uuid"

type DashboardKPIs struct {
	Date                 string `json:"date"`
	TotalActiveEmployees int    `json:"total_active_employees"`
	PresentCount         int    `json:"present_count"`
	LateCount            int    `json:"late_count"`
	HalfDayCount         int    `json:"half_day_count"`
	AbsentCount          int    `json:"absent_count"`
	OnLeaveCount         int    `json:"on_leave_count"`
	ExemptCount          int    `json:"exempt_count"`
	HolidayWeeklyOff     int    `json:"holiday_weekly_off_count"`
	UnmarkedCount        int    `json:"unmarked_count"`
	PendingLeaveRequests int    `json:"pending_leave_requests"`
	OfflineDevicesCount  int    `json:"offline_devices_count"`
}

type DashboardPersonRow struct {
	EmployeeID     uuid.UUID `json:"employee_id"`
	EmployeeCode   string    `json:"employee_code"`
	FullName       string    `json:"full_name"`
	DepartmentName *string   `json:"department_name,omitempty"`
	LocationName   *string   `json:"location_name,omitempty"`
	Status         string    `json:"status"`
	LateMinutes    int       `json:"late_minutes,omitempty"`
	LeaveTypeName  *string   `json:"leave_type_name,omitempty"`
}

type DepartmentBreakdown struct {
	DepartmentName string `json:"department_name"`
	Total          int    `json:"total"`
	Present        int    `json:"present"`
	Late           int    `json:"late"`
	HalfDay        int    `json:"half_day"`
	Absent         int    `json:"absent"`
	OnLeave        int    `json:"on_leave"`
	Exempt         int    `json:"exempt"`
	Unmarked       int    `json:"unmarked"`
}

type LatestRunBrief struct {
	RunID       uuid.UUID `json:"run_id"`
	PeriodStart string    `json:"period_start"`
	PeriodEnd   string    `json:"period_end"`
	Status      string    `json:"status"`
	TotalNet    float64   `json:"total_net"`
}

type TodayDashboard struct {
	KPIs                 DashboardKPIs         `json:"kpis"`
	DepartmentBreakdown  []DepartmentBreakdown `json:"department_breakdown"`
	AbsentOrUnmarked     []DashboardPersonRow  `json:"absent_or_unmarked"`
	LateEmployees        []DashboardPersonRow  `json:"late_employees"`
	OnLeaveEmployees     []DashboardPersonRow  `json:"on_leave_employees"`
	LatestPayrollRun     *LatestRunBrief       `json:"latest_payroll_run,omitempty"`
}

type DailyMISRow struct {
	EmployeeID      uuid.UUID `json:"employee_id"`
	EmployeeCode    string    `json:"employee_code"`
	BiometricCode   *string   `json:"biometric_code,omitempty"`
	FullName        string    `json:"full_name"`
	DepartmentName  *string   `json:"department_name,omitempty"`
	LocationName    *string   `json:"location_name,omitempty"`
	Status          string    `json:"status"`
	WorkedMinutes   int       `json:"worked_minutes"`
	ExpectedMinutes int       `json:"expected_minutes"`
	LateMinutes     int       `json:"late_minutes"`
	OvertimeMinutes int       `json:"overtime_minutes"`
	PayableFraction float64   `json:"payable_fraction"`
	Source          string    `json:"source,omitempty"`
}

type MusterRow struct {
	EmployeeID      uuid.UUID `json:"employee_id"`
	EmployeeCode    string    `json:"employee_code"`
	FullName        string    `json:"full_name"`
	DepartmentName  *string   `json:"department_name,omitempty"`
	DesignationName *string   `json:"designation_name,omitempty"`
	DailyCodes      []string  `json:"daily_codes"` // length = days in month: P, A, L, HD, LV, H, WO, EX, -
	PresentDays     int       `json:"present_days"`
	LateDays        int       `json:"late_days"`
	HalfDays        int       `json:"half_days"`
	AbsentDays      int       `json:"absent_days"`
	LeaveDays       int       `json:"leave_days"`
	ExemptDays      int       `json:"exempt_days"`
	HolidayWODays   int       `json:"holiday_wo_days"`
	PayableDays     float64   `json:"payable_days"`
	WorkedHours     float64   `json:"worked_hours"`
	OvertimeHours   float64   `json:"overtime_hours"`
	TotalLateMins   int       `json:"total_late_minutes"`
}

type MonthlyMusterResponse struct {
	Month       string      `json:"month"`
	DaysInMonth int         `json:"days_in_month"`
	Rows        []MusterRow `json:"rows"`
}

type EmployeeReportProfile struct {
	EmployeeID       uuid.UUID `json:"employee_id"`
	EmployeeCode     string    `json:"employee_code"`
	BiometricCode    *string   `json:"biometric_code,omitempty"`
	FullName         string    `json:"full_name"`
	Email            *string   `json:"email,omitempty"`
	DepartmentName   *string   `json:"department_name,omitempty"`
	DesignationName  *string   `json:"designation_name,omitempty"`
	LocationName     *string   `json:"location_name,omitempty"`
	HireDate         string    `json:"hire_date"`
	EmploymentStatus string    `json:"employment_status"`
}

type PersonDayRow struct {
	Date            string  `json:"date"`
	Status          string  `json:"status"`
	WorkedMinutes   int     `json:"worked_minutes"`
	LateMinutes     int     `json:"late_minutes"`
	OvertimeMinutes int     `json:"overtime_minutes"`
	PayableFraction float64 `json:"payable_fraction"`
	Source          string  `json:"source,omitempty"`
}

type PersonLeaveBalance struct {
	Code      string  `json:"code"`
	Name      string  `json:"name"`
	Allocated float64 `json:"allocated"`
	Used      float64 `json:"used"`
	Pending   float64 `json:"pending"`
	Available float64 `json:"available"`
}

type PersonPayslipBrief struct {
	RunID       uuid.UUID `json:"run_id"`
	PeriodStart string    `json:"period_start"`
	PeriodEnd   string    `json:"period_end"`
	Status      string    `json:"status"`
	PayableDays float64   `json:"payable_days"`
	GrossAmount float64   `json:"gross_amount"`
	Deductions  float64   `json:"deductions"`
	NetAmount   float64   `json:"net_amount"`
}

type EmployeePersonReport struct {
	Month         string                 `json:"month"`
	Profile       EmployeeReportProfile  `json:"profile"`
	MusterSummary MusterRow              `json:"muster_summary"`
	DailyLogs     []PersonDayRow         `json:"daily_logs"`
	LeaveBalances []PersonLeaveBalance   `json:"leave_balances"`
	MonthlyGross  *float64               `json:"monthly_gross,omitempty"`
	Payslips      []PersonPayslipBrief   `json:"payslips"`
}

type PayrollDeptSummary struct {
	DepartmentName string  `json:"department_name"`
	EmployeeCount  int     `json:"employee_count"`
	TotalGross     float64 `json:"total_gross"`
	TotalDeduction float64 `json:"total_deduction"`
	TotalNet       float64 `json:"total_net"`
}

type PayrollRegisterRow struct {
	EmployeeID     uuid.UUID `json:"employee_id"`
	EmployeeCode   string    `json:"employee_code"`
	EmployeeName   string    `json:"employee_name"`
	DepartmentName string    `json:"department_name"`
	TotalDays      float64   `json:"total_days"`
	PayableDays    float64   `json:"payable_days"`
	UnpaidDays     float64   `json:"unpaid_days"`
	GrossAmount    float64   `json:"gross_amount"`
	Deductions     float64   `json:"deductions"`
	NetAmount      float64   `json:"net_amount"`
}

type PayrollMISReport struct {
	Run               LatestRunBrief       `json:"run"`
	DepartmentSummary []PayrollDeptSummary `json:"department_summary"`
	Rows              []PayrollRegisterRow `json:"rows"`
}
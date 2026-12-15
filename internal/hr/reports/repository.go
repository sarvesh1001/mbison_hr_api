package reports

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/apperr"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type Repository struct{}

func NewRepository() *Repository { return &Repository{} }

func (r *Repository) GetTodayDashboard(ctx context.Context, q db.DBTX, companyID int64, date time.Time, allowedLocIDs []int64, all bool) (*TodayDashboard, error) {
	out := &TodayDashboard{
		KPIs:                DashboardKPIs{Date: date.Format("2006-01-02")},
		DepartmentBreakdown: []DepartmentBreakdown{},
		AbsentOrUnmarked:    []DashboardPersonRow{},
		LateEmployees:       []DashboardPersonRow{},
		OnLeaveEmployees:    []DashboardPersonRow{},
	}
	if !all && len(allowedLocIDs) == 0 {
		return out, nil
	}

	where := "e.company_id = $1 AND e.is_active = true"
	args := []any{companyID, date}
	if !all {
		where += " AND e.work_location_id = ANY($3::bigint[])"
		args = append(args, allowedLocIDs)
	}

	rows, err := q.Query(ctx, `
		SELECT e.employee_id, e.employee_code, e.full_name,
		       dept.name AS department_name, loc.name AS location_name,
		       COALESCE(ads.status, 'unmarked') AS status,
		       COALESCE(ads.late_minutes, 0) AS late_minutes,
		       (
		           SELECT lt.name FROM leave_requests lr
		           JOIN leave_types lt ON lt.leave_type_id = lr.leave_type_id
		           WHERE lr.company_id = e.company_id AND lr.employee_id = e.employee_id
		             AND lr.status = 'approved' AND $2::date BETWEEN lr.start_date AND lr.end_date
		           LIMIT 1
		       ) AS leave_type_name
		FROM hr_employees e
		LEFT JOIN hr_org_units dept ON dept.org_unit_id = e.department_id
		LEFT JOIN hr_locations loc ON loc.id = e.work_location_id
		LEFT JOIN attendance_daily_summaries ads
		  ON ads.company_id = e.company_id AND ads.employee_id = e.employee_id AND ads.attendance_date = $2
		WHERE `+where+`
		ORDER BY e.employee_code ASC
	`, args...)
	if err != nil {
		return nil, fmt.Errorf("dashboard employees: %w", err)
	}
	defer rows.Close()

	deptMap := map[string]*DepartmentBreakdown{}
	for rows.Next() {
		var p DashboardPersonRow
		if err := rows.Scan(&p.EmployeeID, &p.EmployeeCode, &p.FullName, &p.DepartmentName, &p.LocationName, &p.Status, &p.LateMinutes, &p.LeaveTypeName); err != nil {
			return nil, err
		}
		if p.Status == "unmarked" && p.LeaveTypeName != nil {
			p.Status = "on_leave"
		}

		out.KPIs.TotalActiveEmployees++
		dName := "Unassigned"
		if p.DepartmentName != nil && *p.DepartmentName != "" {
			dName = *p.DepartmentName
		}
		dbRow, ok := deptMap[dName]
		if !ok {
			dbRow = &DepartmentBreakdown{DepartmentName: dName}
			deptMap[dName] = dbRow
		}
		dbRow.Total++

		switch p.Status {
		case "present":
			out.KPIs.PresentCount++
			dbRow.Present++
		case "late":
			out.KPIs.LateCount++
			dbRow.Late++
			out.LateEmployees = append(out.LateEmployees, p)
		case "half_day":
			out.KPIs.HalfDayCount++
			dbRow.HalfDay++
		case "absent":
			out.KPIs.AbsentCount++
			dbRow.Absent++
			out.AbsentOrUnmarked = append(out.AbsentOrUnmarked, p)
		case "on_leave":
			out.KPIs.OnLeaveCount++
			dbRow.OnLeave++
			out.OnLeaveEmployees = append(out.OnLeaveEmployees, p)
		case "exempt":
			out.KPIs.ExemptCount++
			dbRow.Exempt++
		case "holiday", "weekly_off":
			out.KPIs.HolidayWeeklyOff++
		default:
			out.KPIs.UnmarkedCount++
			dbRow.Unmarked++
			out.AbsentOrUnmarked = append(out.AbsentOrUnmarked, p)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for _, v := range deptMap {
		out.DepartmentBreakdown = append(out.DepartmentBreakdown, *v)
	}

	if all {
		_ = q.QueryRow(ctx, `SELECT COUNT(*) FROM leave_requests WHERE company_id = $1 AND status = 'pending'`, companyID).
			Scan(&out.KPIs.PendingLeaveRequests)
		_ = q.QueryRow(ctx, `
			SELECT COUNT(*) FROM attendance_devices
			WHERE company_id = $1 AND is_active = true AND (last_seen_at IS NULL OR last_seen_at < now() - INTERVAL '24 hours')
		`, companyID).Scan(&out.KPIs.OfflineDevicesCount)
	} else {
		_ = q.QueryRow(ctx, `
			SELECT COUNT(*)
			FROM leave_requests lr
			JOIN hr_employees e ON e.employee_id = lr.employee_id
			WHERE lr.company_id = $1 AND lr.status = 'pending'
			  AND e.work_location_id = ANY($2::bigint[])
		`, companyID, allowedLocIDs).Scan(&out.KPIs.PendingLeaveRequests)
		_ = q.QueryRow(ctx, `
			SELECT COUNT(*) FROM attendance_devices
			WHERE company_id = $1 AND is_active = true
			  AND work_location_id = ANY($2::bigint[])
			  AND (last_seen_at IS NULL OR last_seen_at < now() - INTERVAL '24 hours')
		`, companyID, allowedLocIDs).Scan(&out.KPIs.OfflineDevicesCount)
	}

	var run LatestRunBrief
	var ps, pe time.Time
	runQuery := `
		SELECT run_id, period_start, period_end, status, total_net
		FROM payroll_runs WHERE company_id = $1`
	runArgs := []any{companyID}
	if !all {
		runQuery += ` AND work_location_id = ANY($2::bigint[])`
		runArgs = append(runArgs, allowedLocIDs)
	}
	runQuery += ` ORDER BY created_at DESC LIMIT 1`
	if err := q.QueryRow(ctx, runQuery, runArgs...).Scan(&run.RunID, &ps, &pe, &run.Status, &run.TotalNet); err == nil {
		run.PeriodStart = ps.Format("2006-01-02")
		run.PeriodEnd = pe.Format("2006-01-02")
		out.LatestPayrollRun = &run
	}
	return out, nil
}

func (r *Repository) GetDailyMIS(ctx context.Context, q db.DBTX, companyID int64, date time.Time, f DailyFilter, allowedLocIDs []int64, all bool) ([]DailyMISRow, error) {
	where := []string{"e.company_id = $1", "e.is_active = true"}
	args := []any{companyID, date}
	idx := 3

	if !all {
		where = append(where, fmt.Sprintf("e.work_location_id = ANY($%d::bigint[])", idx))
		args = append(args, allowedLocIDs)
		idx++
	}
	if f.DepartmentID != nil && *f.DepartmentID != uuid.Nil {
		where = append(where, fmt.Sprintf("e.department_id = $%d", idx))
		args = append(args, *f.DepartmentID)
		idx++
	}
	if f.WorkLocationID != nil && *f.WorkLocationID > 0 {
		where = append(where, fmt.Sprintf("e.work_location_id = $%d", idx))
		args = append(args, *f.WorkLocationID)
		idx++
	}
	if f.Status != "" {
		where = append(where, fmt.Sprintf("COALESCE(ads.status, 'unmarked') = $%d", idx))
		args = append(args, f.Status)
		idx++
	}

	rows, err := q.Query(ctx, fmt.Sprintf(`
		SELECT e.employee_id, e.employee_code, e.biometric_code, e.full_name,
		       dept.name, loc.name,
		       COALESCE(ads.status, 'unmarked') AS status,
		       COALESCE(ads.worked_minutes, 0),
		       COALESCE(ads.expected_minutes, 480),
		       COALESCE(ads.late_minutes, 0),
		       COALESCE(ads.overtime_minutes, 0),
		       COALESCE(ads.payable_fraction, 0),
		       COALESCE(ads.metadata->>'source', '')
		FROM hr_employees e
		LEFT JOIN hr_org_units dept ON dept.org_unit_id = e.department_id
		LEFT JOIN hr_locations loc ON loc.id = e.work_location_id
		LEFT JOIN attendance_daily_summaries ads
		  ON ads.company_id = e.company_id AND ads.employee_id = e.employee_id AND ads.attendance_date = $2
		WHERE %s
		ORDER BY dept.name NULLS LAST, e.employee_code ASC
	`, strings.Join(where, " AND ")), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []DailyMISRow{}
	for rows.Next() {
		var row DailyMISRow
		if err := rows.Scan(
			&row.EmployeeID, &row.EmployeeCode, &row.BiometricCode, &row.FullName,
			&row.DepartmentName, &row.LocationName,
			&row.Status, &row.WorkedMinutes, &row.ExpectedMinutes,
			&row.LateMinutes, &row.OvertimeMinutes, &row.PayableFraction, &row.Source,
		); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (r *Repository) GetMonthlyMuster(ctx context.Context, q db.DBTX, companyID int64, start, end time.Time, daysInMonth int, f MusterFilter, allowedLocIDs []int64, all bool) ([]MusterRow, error) {
	where := []string{"e.company_id = $1", "e.is_active = true"}
	args := []any{companyID}
	idx := 2

	if !all {
		where = append(where, fmt.Sprintf("e.work_location_id = ANY($%d::bigint[])", idx))
		args = append(args, allowedLocIDs)
		idx++
	}
	if f.DepartmentID != nil && *f.DepartmentID != uuid.Nil {
		where = append(where, fmt.Sprintf("e.department_id = $%d", idx))
		args = append(args, *f.DepartmentID)
		idx++
	}
	if f.WorkLocationID != nil && *f.WorkLocationID > 0 {
		where = append(where, fmt.Sprintf("e.work_location_id = $%d", idx))
		args = append(args, *f.WorkLocationID)
		idx++
	}

	eRows, err := q.Query(ctx, fmt.Sprintf(`
		SELECT e.employee_id, e.employee_code, e.full_name, dept.name, desig.name
		FROM hr_employees e
		LEFT JOIN hr_org_units dept ON dept.org_unit_id = e.department_id
		LEFT JOIN hr_org_units desig ON desig.org_unit_id = e.designation_id
		WHERE %s
		ORDER BY dept.name NULLS LAST, e.employee_code ASC
	`, strings.Join(where, " AND ")), args...)
	if err != nil {
		return nil, err
	}

	out := []MusterRow{}
	idxByEmp := map[uuid.UUID]int{}
	for eRows.Next() {
		var mr MusterRow
		if err := eRows.Scan(&mr.EmployeeID, &mr.EmployeeCode, &mr.FullName, &mr.DepartmentName, &mr.DesignationName); err != nil {
			eRows.Close()
			return nil, err
		}
		mr.DailyCodes = make([]string, daysInMonth)
		for i := range mr.DailyCodes {
			mr.DailyCodes[i] = "-"
		}
		idxByEmp[mr.EmployeeID] = len(out)
		out = append(out, mr)
	}
	eRows.Close()
	if len(out) == 0 {
		return out, nil
	}

	sRows, err := q.Query(ctx, `
		SELECT employee_id, attendance_date, status, worked_minutes, overtime_minutes, late_minutes, payable_fraction
		FROM attendance_daily_summaries
		WHERE company_id = $1 AND attendance_date BETWEEN $2 AND $3
	`, companyID, start, end)
	if err != nil {
		return nil, err
	}
	defer sRows.Close()

	for sRows.Next() {
		var eid uuid.UUID
		var dt time.Time
		var status string
		var worked, ot, late int
		var frac float64
		if err := sRows.Scan(&eid, &dt, &status, &worked, &ot, &late, &frac); err != nil {
			return nil, err
		}
		pos, ok := idxByEmp[eid]
		if !ok {
			continue
		}
		dayIdx := dt.Day() - 1
		if dayIdx < 0 || dayIdx >= daysInMonth {
			continue
		}
		mr := &out[pos]
		mr.DailyCodes[dayIdx] = shortCode(status)
		mr.PayableDays += frac
		mr.WorkedHours += float64(worked) / 60.0
		mr.OvertimeHours += float64(ot) / 60.0
		mr.TotalLateMins += late

		switch status {
		case "present":
			mr.PresentDays++
		case "late":
			mr.LateDays++
		case "half_day":
			mr.HalfDays++
		case "absent":
			mr.AbsentDays++
		case "on_leave":
			mr.LeaveDays++
		case "exempt":
			mr.ExemptDays++
		case "holiday", "weekly_off":
			mr.HolidayWODays++
		}
	}
	return out, sRows.Err()
}

func (r *Repository) GetEmployeePersonReport(ctx context.Context, q db.DBTX, companyID int64, empID uuid.UUID, start, end time.Time, daysInMonth int, monthStr string) (*EmployeePersonReport, error) {
	var prof EmployeeReportProfile
	var hire time.Time
	err := q.QueryRow(ctx, `
		SELECT e.employee_id, e.employee_code, e.biometric_code, e.full_name, e.email,
		       dept.name, desig.name, loc.name, e.hire_date, e.employment_status
		FROM hr_employees e
		LEFT JOIN hr_org_units dept ON dept.org_unit_id = e.department_id
		LEFT JOIN hr_org_units desig ON desig.org_unit_id = e.designation_id
		LEFT JOIN hr_locations loc ON loc.id = e.work_location_id
		WHERE e.company_id = $1 AND e.employee_id = $2
	`, companyID, empID).Scan(
		&prof.EmployeeID, &prof.EmployeeCode, &prof.BiometricCode, &prof.FullName, &prof.Email,
		&prof.DepartmentName, &prof.DesignationName, &prof.LocationName, &hire, &prof.EmploymentStatus,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrEmployeeNotFound
	}
	if err != nil {
		return nil, err
	}
	prof.HireDate = hire.Format("2006-01-02")

	muster := MusterRow{
		EmployeeID:      prof.EmployeeID,
		EmployeeCode:    prof.EmployeeCode,
		FullName:        prof.FullName,
		DepartmentName:  prof.DepartmentName,
		DesignationName: prof.DesignationName,
		DailyCodes:      make([]string, daysInMonth),
	}
	for i := range muster.DailyCodes {
		muster.DailyCodes[i] = "-"
	}

	dailyLogs := []PersonDayRow{}
	dRows, err := q.Query(ctx, `
		SELECT attendance_date, status, worked_minutes, late_minutes, overtime_minutes, payable_fraction,
		       COALESCE(metadata->>'source', '')
		FROM attendance_daily_summaries
		WHERE company_id = $1 AND employee_id = $2 AND attendance_date BETWEEN $3 AND $4
		ORDER BY attendance_date ASC
	`, companyID, empID, start, end)
	if err == nil {
		defer dRows.Close()
		for dRows.Next() {
			var dr PersonDayRow
			var dt time.Time
			if dRows.Scan(&dt, &dr.Status, &dr.WorkedMinutes, &dr.LateMinutes, &dr.OvertimeMinutes, &dr.PayableFraction, &dr.Source) == nil {
				dr.Date = dt.Format("2006-01-02")
				dailyLogs = append(dailyLogs, dr)
				dayIdx := dt.Day() - 1
				if dayIdx >= 0 && dayIdx < daysInMonth {
					muster.DailyCodes[dayIdx] = shortCode(dr.Status)
				}
				muster.PayableDays += dr.PayableFraction
				muster.WorkedHours += float64(dr.WorkedMinutes) / 60.0
				muster.OvertimeHours += float64(dr.OvertimeMinutes) / 60.0
				muster.TotalLateMins += dr.LateMinutes
				switch dr.Status {
				case "present":
					muster.PresentDays++
				case "late":
					muster.LateDays++
				case "half_day":
					muster.HalfDays++
				case "absent":
					muster.AbsentDays++
				case "on_leave":
					muster.LeaveDays++
				case "exempt":
					muster.ExemptDays++
				case "holiday", "weekly_off":
					muster.HolidayWODays++
				}
			}
		}
	}

	balances := []PersonLeaveBalance{}
	bRows, err := q.Query(ctx, `
		SELECT lt.code, lt.name, lb.allocated, lb.used, lb.pending
		FROM leave_balances lb
		JOIN leave_types lt ON lt.leave_type_id = lb.leave_type_id
		WHERE lb.company_id = $1 AND lb.employee_id = $2 AND lb.year = $3
		ORDER BY lt.code ASC
	`, companyID, empID, start.Year())
	if err == nil {
		defer bRows.Close()
		for bRows.Next() {
			var b PersonLeaveBalance
			if bRows.Scan(&b.Code, &b.Name, &b.Allocated, &b.Used, &b.Pending) == nil {
				b.Available = b.Allocated - b.Used - b.Pending
				balances = append(balances, b)
			}
		}
	}

	var monthlyGross *float64
	var mg float64
	if err := q.QueryRow(ctx, `
		SELECT monthly_gross FROM employee_salary_structures
		WHERE company_id = $1 AND employee_id = $2
		ORDER BY effective_from DESC, created_at DESC LIMIT 1
	`, companyID, empID).Scan(&mg); err == nil {
		monthlyGross = &mg
	}

	payslips := []PersonPayslipBrief{}
	pRows, err := q.Query(ctx, `
		SELECT r.run_id, r.period_start, r.period_end, r.status,
		       pi.payable_days, pi.gross_amount, pi.deductions, pi.net_amount
		FROM payroll_items pi
		JOIN payroll_runs r ON r.run_id = pi.run_id
		WHERE pi.company_id = $1 AND pi.employee_id = $2
		ORDER BY r.period_start DESC
		LIMIT 12
	`, companyID, empID)
	if err == nil {
		defer pRows.Close()
		for pRows.Next() {
			var pb PersonPayslipBrief
			var ps, pe time.Time
			if pRows.Scan(&pb.RunID, &ps, &pe, &pb.Status, &pb.PayableDays, &pb.GrossAmount, &pb.Deductions, &pb.NetAmount) == nil {
				pb.PeriodStart = ps.Format("2006-01-02")
				pb.PeriodEnd = pe.Format("2006-01-02")
				payslips = append(payslips, pb)
			}
		}
	}

	return &EmployeePersonReport{
		Month:         monthStr,
		Profile:       prof,
		MusterSummary: muster,
		DailyLogs:     dailyLogs,
		LeaveBalances: balances,
		MonthlyGross:  monthlyGross,
		Payslips:      payslips,
	}, nil
}

func (r *Repository) GetPayrollMIS(ctx context.Context, q db.DBTX, companyID int64, runID uuid.UUID, allowedLocIDs []int64, all bool) (*PayrollMISReport, error) {
	var run LatestRunBrief
	var ps, pe time.Time
	var runLocID *int64
	err := q.QueryRow(ctx, `
		SELECT run_id, period_start, period_end, status, total_net, work_location_id
		FROM payroll_runs WHERE company_id = $1 AND run_id = $2
	`, companyID, runID).Scan(&run.RunID, &ps, &pe, &run.Status, &run.TotalNet, &runLocID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrRunNotFound
	}
	if err != nil {
		return nil, err
	}
	if !all && runLocID != nil && !slices.Contains(allowedLocIDs, *runLocID) {
		return nil, apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this payroll run's location")
	}
	run.PeriodStart = ps.Format("2006-01-02")
	run.PeriodEnd = pe.Format("2006-01-02")

	if !all && len(allowedLocIDs) == 0 {
		run.TotalNet = 0
		return &PayrollMISReport{
			Run:               run,
			DepartmentSummary: []PayrollDeptSummary{},
			Rows:              []PayrollRegisterRow{},
		}, nil
	}

	itemWhere := "pi.company_id = $1 AND pi.run_id = $2"
	itemArgs := []any{companyID, runID}
	if !all {
		itemWhere += " AND e.work_location_id = ANY($3::bigint[])"
		itemArgs = append(itemArgs, allowedLocIDs)
	}

	rows, err := q.Query(ctx, `
		SELECT pi.employee_id, e.employee_code, e.full_name, COALESCE(dept.name, 'Unassigned'),
		       pi.total_days, pi.payable_days, pi.unpaid_days,
		       pi.gross_amount, pi.deductions, pi.net_amount
		FROM payroll_items pi
		JOIN hr_employees e ON e.employee_id = pi.employee_id
		LEFT JOIN hr_org_units dept ON dept.org_unit_id = e.department_id
		WHERE `+itemWhere+`
		ORDER BY dept.name NULLS LAST, e.employee_code ASC
	`, itemArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []PayrollRegisterRow{}
	deptMap := map[string]*PayrollDeptSummary{}
	scopedNet := 0.0
	for rows.Next() {
		var rr PayrollRegisterRow
		if err := rows.Scan(
			&rr.EmployeeID, &rr.EmployeeCode, &rr.EmployeeName, &rr.DepartmentName,
			&rr.TotalDays, &rr.PayableDays, &rr.UnpaidDays,
			&rr.GrossAmount, &rr.Deductions, &rr.NetAmount,
		); err != nil {
			return nil, err
		}
		list = append(list, rr)
		scopedNet += rr.NetAmount
		d, ok := deptMap[rr.DepartmentName]
		if !ok {
			d = &PayrollDeptSummary{DepartmentName: rr.DepartmentName}
			deptMap[rr.DepartmentName] = d
		}
		d.EmployeeCount++
		d.TotalGross += rr.GrossAmount
		d.TotalDeduction += rr.Deductions
		d.TotalNet += rr.NetAmount
	}
	if !all {
		run.TotalNet = scopedNet
	}

	deptSummaries := make([]PayrollDeptSummary, 0, len(deptMap))
	for _, d := range deptMap {
		deptSummaries = append(deptSummaries, *d)
	}
	return &PayrollMISReport{
		Run:               run,
		DepartmentSummary: deptSummaries,
		Rows:              list,
	}, nil
}

func (r *Repository) GetEmployeeLocationID(ctx context.Context, q db.DBTX, companyID int64, empID uuid.UUID) (*int64, error) {
	var locID *int64
	err := q.QueryRow(ctx, `SELECT work_location_id FROM hr_employees WHERE company_id = $1 AND employee_id = $2`, companyID, empID).Scan(&locID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrEmployeeNotFound
	}
	return locID, err
}

func (r *Repository) GetEmployeeIDByUser(ctx context.Context, q db.DBTX, companyID int64, userID uuid.UUID) (*uuid.UUID, error) {
	var id uuid.UUID
	err := q.QueryRow(ctx, `SELECT employee_id FROM hr_employees WHERE company_id = $1 AND user_id = $2 AND is_active = true`, companyID, userID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &id, err
}

func shortCode(status string) string {
	switch status {
	case "present":
		return "P"
	case "absent":
		return "A"
	case "late":
		return "L"
	case "half_day":
		return "HD"
	case "on_leave":
		return "LV"
	case "holiday":
		return "H"
	case "weekly_off":
		return "WO"
	case "exempt":
		return "EX"
	case "incomplete":
		return "INC"
	default:
		return "-"
	}
}
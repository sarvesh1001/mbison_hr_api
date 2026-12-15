package resolution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type Repository struct{}

func NewRepository() *Repository { return &Repository{} }

// -----------------------------------------------------------------------------
// Roster
// -----------------------------------------------------------------------------

func (r *Repository) GetRoster(
	ctx context.Context,
	q db.DBTX,
	companyID int64,
	date time.Time,
	departmentID *uuid.UUID,
	workLocationID *int64,
	allowedLocIDs []int64,
	all bool,
) ([]RosterItem, error) {
	where := []string{"e.company_id = $1", "e.is_active = true"}
	args := []any{companyID, date}
	idx := 3

	if !all {
		where = append(where, fmt.Sprintf("e.work_location_id = ANY($%d::bigint[])", idx))
		args = append(args, allowedLocIDs)
		idx++
	}
	if departmentID != nil && *departmentID != uuid.Nil {
		where = append(where, fmt.Sprintf("e.department_id = $%d", idx))
		args = append(args, *departmentID)
		idx++
	}
	if workLocationID != nil && *workLocationID > 0 {
		where = append(where, fmt.Sprintf("e.work_location_id = $%d", idx))
		args = append(args, *workLocationID)
		idx++
	}

	rows, err := q.Query(ctx, fmt.Sprintf(`
		SELECT e.employee_id,
		       e.employee_code,
		       e.biometric_code,
		       e.full_name,
		       e.department_id::text,
		       dept.name,
		       e.work_location_id,
		       loc.name,
		       COALESCE(ads.status, 'unmarked') AS status,
		       COALESCE(ads.worked_minutes, 0),
		       COALESCE(ads.expected_minutes, 480),
		       COALESCE(ads.late_minutes, 0),
		       COALESCE(ads.payable_fraction, 0),
		       COALESCE(ads.is_finalized, false),
		       COALESCE(ads.is_payroll_locked, false),
		       COALESCE(ads.metadata->>'source', ''),
		       COALESCE(ads.metadata->>'notes', ''),
		       (
		           SELECT COUNT(*)::int FROM attendance_events ae
		           WHERE ae.company_id = e.company_id
		             AND ae.employee_id = e.employee_id
		             AND ae.event_date_local = $2
		       ) AS punch_count,
		       -- Most-specific active policy determines attendance_required.
		       COALESCE((
		           SELECT p.attendance_required
		           FROM hr_attendance_policies p
		           WHERE p.company_id = e.company_id AND p.is_active = true
		             AND (
		                 (p.scope_type = 'employee'    AND p.employee_id    = e.employee_id)
		                 OR (p.scope_type = 'designation' AND p.designation_id = e.designation_id)
		                 OR (p.scope_type = 'department'  AND p.department_id  = e.department_id)
		                 OR (p.scope_type = 'company')
		             )
		           ORDER BY
		               CASE p.scope_type
		                   WHEN 'employee'    THEN 1
		                   WHEN 'designation' THEN 2
		                   WHEN 'department'  THEN 3
		                   ELSE 4
		               END
		           LIMIT 1
		       ), true) AS attendance_required
		FROM hr_employees e
		LEFT JOIN hr_org_units dept ON dept.org_unit_id = e.department_id
		LEFT JOIN hr_locations loc ON loc.id = e.work_location_id
		LEFT JOIN attendance_daily_summaries ads
		  ON ads.company_id = e.company_id
		 AND ads.employee_id = e.employee_id
		 AND ads.attendance_date = $2
		WHERE %s
		ORDER BY dept.name NULLS LAST, e.employee_code ASC
	`, strings.Join(where, " AND ")), args...)
	if err != nil {
		return nil, fmt.Errorf("get attendance roster: %w", err)
	}
	defer rows.Close()

	out := []RosterItem{}
	for rows.Next() {
		var it RosterItem
		if err := rows.Scan(
			&it.EmployeeID, &it.EmployeeCode, &it.BiometricCode, &it.FullName,
			&it.DepartmentID, &it.DepartmentName, &it.WorkLocationID, &it.WorkLocationName,
			&it.Status, &it.WorkedMinutes, &it.ExpectedMinutes, &it.LateMinutes,
			&it.PayableFraction, &it.IsFinalized, &it.IsPayrollLocked,
			&it.Source, &it.Notes, &it.PunchCount, &it.AttendanceRequired,
		); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// -----------------------------------------------------------------------------
// Summaries
// -----------------------------------------------------------------------------

func (r *Repository) ListSummaries(
	ctx context.Context,
	q db.DBTX,
	companyID int64,
	from, to string,
	departmentID *uuid.UUID,
	workLocationID *int64,
	allowedLocIDs []int64,
	all bool,
) ([]DailySummary, error) {
	where := []string{
		"ads.company_id = $1",
		"ads.attendance_date BETWEEN $2::date AND $3::date",
	}
	args := []any{companyID, from, to}
	idx := 4

	if !all {
		where = append(where, fmt.Sprintf("e.work_location_id = ANY($%d::bigint[])", idx))
		args = append(args, allowedLocIDs)
		idx++
	}
	if departmentID != nil && *departmentID != uuid.Nil {
		where = append(where, fmt.Sprintf("e.department_id = $%d", idx))
		args = append(args, *departmentID)
		idx++
	}
	if workLocationID != nil && *workLocationID > 0 {
		where = append(where, fmt.Sprintf("e.work_location_id = $%d", idx))
		args = append(args, *workLocationID)
		idx++
	}

	rows, err := q.Query(ctx, fmt.Sprintf(`
		SELECT ads.summary_id, ads.employee_id, e.employee_code, e.full_name, dept.name,
		       ads.attendance_date, ads.timezone, ads.status,
		       ads.worked_minutes, ads.expected_minutes, ads.overtime_minutes, ads.late_minutes,
		       COALESCE(ads.early_exit_mins, 0),
		       ads.is_payable, ads.payable_fraction, ads.is_finalized, ads.is_payroll_locked,
		       COALESCE(ads.metadata->>'source', ''),
		       COALESCE(ads.metadata->>'notes', '')
		FROM attendance_daily_summaries ads
		JOIN hr_employees e ON e.employee_id = ads.employee_id
		LEFT JOIN hr_org_units dept ON dept.org_unit_id = e.department_id
		WHERE %s
		ORDER BY ads.attendance_date DESC, e.employee_code ASC
	`, strings.Join(where, " AND ")), args...)
	if err != nil {
		return nil, fmt.Errorf("list summaries: %w", err)
	}
	defer rows.Close()

	out := []DailySummary{}
	for rows.Next() {
		var d DailySummary
		var dt time.Time
		if err := rows.Scan(
			&d.SummaryID, &d.EmployeeID, &d.EmployeeCode, &d.EmployeeName, &d.DepartmentName,
			&dt, &d.Timezone, &d.Status,
			&d.WorkedMinutes, &d.ExpectedMinutes, &d.OvertimeMinutes, &d.LateMinutes,
			&d.EarlyExitMins,
			&d.IsPayable, &d.PayableFraction, &d.IsFinalized, &d.IsPayrollLocked,
			&d.Source, &d.Notes,
		); err != nil {
			return nil, err
		}
		d.AttendanceDate = dt.Format("2006-01-02")
		out = append(out, d)
	}
	return out, rows.Err()
}

// -----------------------------------------------------------------------------
// Manual summary upsert
// -----------------------------------------------------------------------------

func (r *Repository) UpsertManualSummaryInTx(
	ctx context.Context,
	q db.DBTX,
	companyID int64,
	empID uuid.UUID,
	locID *int64,
	date time.Time,
	tz string,
	offsetMins int16,
	status string,
	workedMins, expectedMins, lateMins int,
	isPayable bool,
	payableFraction float64,
	finalize bool,
	markedBy uuid.UUID,
	notes string,
) (*DailySummary, error) {
	metaBytes, _ := json.Marshal(map[string]any{
		"source":    "manual_mark",
		"marked_by": markedBy.String(),
		"notes":     strings.TrimSpace(notes),
	})

	var summaryID uuid.UUID
	err := q.QueryRow(ctx, `
		INSERT INTO attendance_daily_summaries (
			company_id, employee_id, work_location_id, attendance_date, timezone, offset_minutes,
			status, worked_minutes, expected_minutes, overtime_minutes, late_minutes, early_exit_mins,
			is_payable, payable_fraction, is_finalized, metadata, generated_at
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,0,$10,0,$11,$12,$13,$14, now()
		)
		ON CONFLICT (company_id, employee_id, attendance_date) DO UPDATE SET
			work_location_id = EXCLUDED.work_location_id,
			status           = EXCLUDED.status,
			worked_minutes   = EXCLUDED.worked_minutes,
			expected_minutes = EXCLUDED.expected_minutes,
			overtime_minutes = 0,
			late_minutes     = EXCLUDED.late_minutes,
			early_exit_mins  = 0,
			is_payable       = EXCLUDED.is_payable,
			payable_fraction = EXCLUDED.payable_fraction,
			is_finalized     = attendance_daily_summaries.is_finalized OR EXCLUDED.is_finalized,
			metadata         = EXCLUDED.metadata,
			generated_at     = now()
		WHERE attendance_daily_summaries.is_payroll_locked = false
		RETURNING summary_id
	`, companyID, empID, locID, date, tz, offsetMins,
		status, workedMins, expectedMins, lateMins,
		isPayable, payableFraction, finalize, metaBytes,
	).Scan(&summaryID)
	if err != nil {
		return nil, err
	}

	return &DailySummary{
		SummaryID:       summaryID,
		EmployeeID:      empID,
		AttendanceDate:  date.Format("2006-01-02"),
		Timezone:        tz,
		Status:          status,
		WorkedMinutes:   workedMins,
		ExpectedMinutes: expectedMins,
		LateMinutes:     lateMins,
		IsPayable:       isPayable,
		PayableFraction: payableFraction,
		IsFinalized:     finalize,
		Source:          "manual_mark",
		Notes:           strings.TrimSpace(notes),
	}, nil
}

// -----------------------------------------------------------------------------
// Policy resolver helper
// -----------------------------------------------------------------------------

// PolicyOverride is the merged policy row resolved for an employee.
type PolicyOverride struct {
	ScopeType             string
	ShiftID               *uuid.UUID
	AttendanceRequired    *bool
	AllowedLateMinutes    *int
	EarlyExitGraceMins    *int
	AllowOvertime         *bool
	OvertimeThresholdMins *int
	MaxOvertimeMinsPerDay *int
	MinHalfDayMinutes     *int
	MinFullDayMinutes     *int
	SingleLateMaxMins     *int
	WeeklyOffDays         []int16
}

// GetMostSpecificPolicy returns the highest-priority active policy for an
// employee, or (nil, nil) if no policy matches. Priority:
// employee > designation > department > company.
func (r *Repository) GetMostSpecificPolicy(
	ctx context.Context,
	q db.DBTX,
	companyID int64,
	empID uuid.UUID,
	deptID, desigID *uuid.UUID,
) (*PolicyOverride, error) {
	row := q.QueryRow(ctx, `
		SELECT scope_type,
		       shift_id,
		       attendance_required,
		       allowed_late_minutes,
		       early_exit_grace_mins,
		       allow_overtime,
		       overtime_threshold_mins,
		       max_overtime_mins_per_day,
		       min_half_day_minutes,
		       min_full_day_minutes,
		       single_late_max_mins,
		       weekly_off_days
		FROM hr_attendance_policies
		WHERE company_id = $1 AND is_active = true
		  AND (
		      (scope_type = 'employee'    AND employee_id    = $2)
		      OR (scope_type = 'designation' AND designation_id = $3)
		      OR (scope_type = 'department'  AND department_id  = $4)
		      OR (scope_type = 'company')
		  )
		ORDER BY
		    CASE scope_type
		        WHEN 'employee'    THEN 1
		        WHEN 'designation' THEN 2
		        WHEN 'department'  THEN 3
		        WHEN 'company'     THEN 4
		        ELSE 5
		    END
		LIMIT 1
	`, companyID, empID, desigID, deptID)

	var p PolicyOverride
	err := row.Scan(
		&p.ScopeType,
		&p.ShiftID,
		&p.AttendanceRequired,
		&p.AllowedLateMinutes,
		&p.EarlyExitGraceMins,
		&p.AllowOvertime,
		&p.OvertimeThresholdMins,
		&p.MaxOvertimeMinsPerDay,
		&p.MinHalfDayMinutes,
		&p.MinFullDayMinutes,
		&p.SingleLateMaxMins,
		&p.WeeklyOffDays,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}
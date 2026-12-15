package schedules

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type queryer interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

type Repository struct{}

func NewRepository() *Repository { return &Repository{} }

// -----------------------------------------------------------------------------
// Shifts
// -----------------------------------------------------------------------------

const shiftColumns = `
	shift_id, company_id, name, start_time::text, end_time::text, is_overnight,
	break_minutes, expected_minutes, grace_late_minutes, early_exit_grace_mins,
	half_day_min_minutes, full_day_min_minutes, allow_overtime, overtime_threshold_mins,
	max_overtime_mins_per_day, weekly_off_days, is_default, is_active
`

func scanShift(row pgx.Row) (*Shift, error) {
	var s Shift
	err := row.Scan(
		&s.ShiftID, &s.CompanyID, &s.Name, &s.StartTime, &s.EndTime, &s.IsOvernight,
		&s.BreakMinutes, &s.ExpectedMinutes, &s.GraceLateMinutes, &s.EarlyExitGraceMins,
		&s.HalfDayMinMinutes, &s.FullDayMinMinutes, &s.AllowOvertime, &s.OvertimeThresholdMins,
		&s.MaxOvertimeMinsPerDay, &s.WeeklyOffDays, &s.IsDefault, &s.IsActive,
	)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *Repository) ListShifts(ctx context.Context, q queryer, companyID int64) ([]Shift, error) {
	rows, err := q.Query(ctx,
		`SELECT `+shiftColumns+` FROM hr_shifts WHERE company_id = $1 AND is_active = true ORDER BY is_default DESC, name ASC`,
		companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Shift{}
	for rows.Next() {
		s, err := scanShift(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

func (r *Repository) GetShift(ctx context.Context, q queryer, companyID int64, shiftID uuid.UUID) (*Shift, error) {
	row := q.QueryRow(ctx,
		`SELECT `+shiftColumns+` FROM hr_shifts WHERE company_id = $1 AND shift_id = $2`,
		companyID, shiftID)
	s, err := scanShift(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrShiftNotFound
	}
	return s, err
}

func (r *Repository) InsertShiftInTx(ctx context.Context, tx pgx.Tx, s Shift) (*Shift, error) {
	if s.IsDefault {
		if _, err := tx.Exec(ctx, `UPDATE hr_shifts SET is_default = false WHERE company_id = $1 AND is_default = true`, s.CompanyID); err != nil {
			return nil, err
		}
	}
	row := tx.QueryRow(ctx, `
		INSERT INTO hr_shifts (
			company_id, name, start_time, end_time, is_overnight, break_minutes, expected_minutes,
			grace_late_minutes, early_exit_grace_mins, half_day_min_minutes, full_day_min_minutes,
			allow_overtime, overtime_threshold_mins, max_overtime_mins_per_day, weekly_off_days, is_default
		) VALUES ($1,$2,$3::time,$4::time,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
		RETURNING `+shiftColumns,
		s.CompanyID, s.Name, s.StartTime, s.EndTime, s.IsOvernight, s.BreakMinutes, s.ExpectedMinutes,
		s.GraceLateMinutes, s.EarlyExitGraceMins, s.HalfDayMinMinutes, s.FullDayMinMinutes,
		s.AllowOvertime, s.OvertimeThresholdMins, s.MaxOvertimeMinsPerDay, s.WeeklyOffDays, s.IsDefault,
	)
	created, err := scanShift(row)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrShiftExists
		}
		return nil, err
	}
	return created, nil
}

func (r *Repository) UpdateShiftInTx(ctx context.Context, tx pgx.Tx, s Shift) (*Shift, error) {
	if s.IsDefault {
		if _, err := tx.Exec(ctx, `UPDATE hr_shifts SET is_default = false WHERE company_id = $1 AND shift_id <> $2 AND is_default = true`, s.CompanyID, s.ShiftID); err != nil {
			return nil, err
		}
	}
	row := tx.QueryRow(ctx, `
		UPDATE hr_shifts SET
			name = $3, start_time = $4::time, end_time = $5::time, is_overnight = $6,
			break_minutes = $7, expected_minutes = $8, grace_late_minutes = $9,
			early_exit_grace_mins = $10, half_day_min_minutes = $11, full_day_min_minutes = $12,
			allow_overtime = $13, overtime_threshold_mins = $14, max_overtime_mins_per_day = $15,
			weekly_off_days = $16, is_default = $17, is_active = $18, updated_at = now()
		WHERE company_id = $1 AND shift_id = $2
		RETURNING `+shiftColumns,
		s.CompanyID, s.ShiftID, s.Name, s.StartTime, s.EndTime, s.IsOvernight,
		s.BreakMinutes, s.ExpectedMinutes, s.GraceLateMinutes, s.EarlyExitGraceMins,
		s.HalfDayMinMinutes, s.FullDayMinMinutes, s.AllowOvertime, s.OvertimeThresholdMins,
		s.MaxOvertimeMinsPerDay, s.WeeklyOffDays, s.IsDefault, s.IsActive,
	)
	sh, err := scanShift(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrShiftNotFound
	}
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrShiftExists
		}
		return nil, err
	}
	return sh, nil
}

// -----------------------------------------------------------------------------
// Holidays
// -----------------------------------------------------------------------------

func (r *Repository) ListHolidays(ctx context.Context, q queryer, companyID int64) ([]Holiday, error) {
	rows, err := q.Query(ctx, `
		SELECT holiday_id, company_id, work_location_id, holiday_date::text, name, is_paid
		FROM hr_holidays
		WHERE company_id = $1
		ORDER BY holiday_date DESC
	`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Holiday{}
	for rows.Next() {
		var h Holiday
		if err := rows.Scan(&h.HolidayID, &h.CompanyID, &h.WorkLocationID, &h.HolidayDate, &h.Name, &h.IsPaid); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (r *Repository) InsertHolidayInTx(ctx context.Context, tx pgx.Tx, h Holiday) (*Holiday, error) {
	row := tx.QueryRow(ctx, `
		INSERT INTO hr_holidays (company_id, work_location_id, holiday_date, name, is_paid)
		VALUES ($1, $2, $3::date, $4, $5)
		RETURNING holiday_id, company_id, work_location_id, holiday_date::text, name, is_paid
	`, h.CompanyID, h.WorkLocationID, h.HolidayDate, h.Name, h.IsPaid)

	var out Holiday
	if err := row.Scan(&out.HolidayID, &out.CompanyID, &out.WorkLocationID, &out.HolidayDate, &out.Name, &out.IsPaid); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrHolidayExists
		}
		return nil, err
	}
	return &out, nil
}

func (r *Repository) DeleteHolidayInTx(ctx context.Context, tx pgx.Tx, companyID int64, holidayID uuid.UUID) error {
	tag, err := tx.Exec(ctx,
		`DELETE FROM hr_holidays WHERE company_id = $1 AND holiday_id = $2`,
		companyID, holidayID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrHolidayNotFound
	}
	return nil
}

// -----------------------------------------------------------------------------
// Attendance Policies
// -----------------------------------------------------------------------------

const policySelect = `
	SELECT
		p.policy_id, p.company_id, p.scope_type,
		p.department_id, p.designation_id, p.employee_id,
		p.shift_id, p.attendance_required,
		p.allowed_late_minutes, p.early_exit_grace_mins,
		p.allow_overtime, p.overtime_threshold_mins, p.max_overtime_mins_per_day,
		p.min_half_day_minutes, p.min_full_day_minutes, p.single_late_max_mins,
		p.weekly_off_days, p.notes, p.is_active, p.created_at, p.updated_at,
		ou_d.name AS department_name, ou_g.name AS designation_name,
		e.full_name AS employee_name,
		s.name AS shift_name
	FROM hr_attendance_policies p
	LEFT JOIN hr_org_units ou_d ON ou_d.org_unit_id = p.department_id
	LEFT JOIN hr_org_units ou_g ON ou_g.org_unit_id = p.designation_id
	LEFT JOIN hr_employees e    ON e.employee_id   = p.employee_id
	LEFT JOIN hr_shifts    s    ON s.shift_id      = p.shift_id
`

func scanPolicy(row pgx.Row) (*AttendancePolicy, error) {
	var p AttendancePolicy
	err := row.Scan(
		&p.PolicyID, &p.CompanyID, &p.ScopeType,
		&p.DepartmentID, &p.DesignationID, &p.EmployeeID,
		&p.ShiftID, &p.AttendanceRequired,
		&p.AllowedLateMinutes, &p.EarlyExitGraceMins,
		&p.AllowOvertime, &p.OvertimeThresholdMins, &p.MaxOvertimeMinsPerDay,
		&p.MinHalfDayMinutes, &p.MinFullDayMinutes, &p.SingleLateMaxMins,
		&p.WeeklyOffDays, &p.Notes, &p.IsActive, &p.CreatedAt, &p.UpdatedAt,
		&p.DepartmentName, &p.DesignationName, &p.EmployeeName, &p.ShiftName,
	)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *Repository) ListPolicies(ctx context.Context, q queryer, companyID int64) ([]AttendancePolicy, error) {
	rows, err := q.Query(ctx, policySelect+`
		WHERE p.company_id = $1 AND p.is_active = true
		ORDER BY
			CASE p.scope_type
				WHEN 'employee'    THEN 1
				WHEN 'designation' THEN 2
				WHEN 'department'  THEN 3
				WHEN 'company'     THEN 4
				ELSE 5
			END,
			p.updated_at DESC
	`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []AttendancePolicy{}
	for rows.Next() {
		p, err := scanPolicy(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (r *Repository) GetPolicy(ctx context.Context, q queryer, companyID int64, policyID uuid.UUID) (*AttendancePolicy, error) {
	row := q.QueryRow(ctx, policySelect+` WHERE p.company_id = $1 AND p.policy_id = $2`, companyID, policyID)
	p, err := scanPolicy(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrPolicyNotFound
	}
	return p, err
}

func (r *Repository) ValidateOrgUnit(ctx context.Context, tx pgx.Tx, companyID int64, id uuid.UUID, unitType string) (bool, error) {
	var exists bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM hr_org_units
			WHERE company_id = $1 AND org_unit_id = $2 AND unit_type = $3 AND is_active = true
		)
	`, companyID, id, unitType).Scan(&exists)
	return exists, err
}

func (r *Repository) ValidateEmployee(ctx context.Context, tx pgx.Tx, companyID int64, id uuid.UUID) (bool, error) {
	var exists bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM hr_employees
			WHERE company_id = $1 AND employee_id = $2 AND is_active = true
		)
	`, companyID, id).Scan(&exists)
	return exists, err
}

func (r *Repository) ValidateShift(ctx context.Context, tx pgx.Tx, companyID int64, id uuid.UUID) (bool, error) {
	var exists bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM hr_shifts
			WHERE company_id = $1 AND shift_id = $2 AND is_active = true
		)
	`, companyID, id).Scan(&exists)
	return exists, err
}

func findActivePolicyForScope(ctx context.Context, tx pgx.Tx, p AttendancePolicy) (uuid.UUID, error) {
	var id uuid.UUID
	var err error
	switch p.ScopeType {
	case ScopeCompany:
		err = tx.QueryRow(ctx, `
			SELECT policy_id FROM hr_attendance_policies
			WHERE company_id = $1 AND scope_type = 'company' AND is_active = true
		`, p.CompanyID).Scan(&id)
	case ScopeDepartment:
		err = tx.QueryRow(ctx, `
			SELECT policy_id FROM hr_attendance_policies
			WHERE company_id = $1 AND scope_type = 'department'
			  AND department_id = $2 AND is_active = true
		`, p.CompanyID, p.DepartmentID).Scan(&id)
	case ScopeDesignation:
		err = tx.QueryRow(ctx, `
			SELECT policy_id FROM hr_attendance_policies
			WHERE company_id = $1 AND scope_type = 'designation'
			  AND designation_id = $2 AND is_active = true
		`, p.CompanyID, p.DesignationID).Scan(&id)
	case ScopeEmployee:
		err = tx.QueryRow(ctx, `
			SELECT policy_id FROM hr_attendance_policies
			WHERE company_id = $1 AND scope_type = 'employee'
			  AND employee_id = $2 AND is_active = true
		`, p.CompanyID, p.EmployeeID).Scan(&id)
	}
	return id, err
}

func (r *Repository) UpsertPolicyInTx(ctx context.Context, tx pgx.Tx, p AttendancePolicy) (*AttendancePolicy, error) {
	existingID, findErr := findActivePolicyForScope(ctx, tx, p)
	if findErr != nil && !errors.Is(findErr, pgx.ErrNoRows) {
		return nil, findErr
	}

	var row pgx.Row
	if findErr == nil {
		row = tx.QueryRow(ctx, `
			UPDATE hr_attendance_policies SET
				shift_id                  = $2,
				attendance_required       = $3,
				allowed_late_minutes      = $4,
				early_exit_grace_mins     = $5,
				allow_overtime            = $6,
				overtime_threshold_mins   = $7,
				max_overtime_mins_per_day = $8,
				min_half_day_minutes      = $9,
				min_full_day_minutes      = $10,
				single_late_max_mins      = $11,
				weekly_off_days           = $12,
				notes                     = $13,
				updated_at                = now()
			WHERE policy_id = $1 AND is_active = true
			RETURNING policy_id
		`, existingID, p.ShiftID, p.AttendanceRequired, p.AllowedLateMinutes,
			p.EarlyExitGraceMins, p.AllowOvertime, p.OvertimeThresholdMins,
			p.MaxOvertimeMinsPerDay, p.MinHalfDayMinutes, p.MinFullDayMinutes,
			p.SingleLateMaxMins, p.WeeklyOffDays, p.Notes)
	} else {
		row = tx.QueryRow(ctx, `
			INSERT INTO hr_attendance_policies (
				company_id, scope_type, department_id, designation_id, employee_id,
				shift_id, attendance_required, allowed_late_minutes, early_exit_grace_mins,
				allow_overtime, overtime_threshold_mins, max_overtime_mins_per_day,
				min_half_day_minutes, min_full_day_minutes, single_late_max_mins,
				weekly_off_days, notes
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)
			RETURNING policy_id
		`, p.CompanyID, p.ScopeType, p.DepartmentID, p.DesignationID, p.EmployeeID,
			p.ShiftID, p.AttendanceRequired, p.AllowedLateMinutes, p.EarlyExitGraceMins,
			p.AllowOvertime, p.OvertimeThresholdMins, p.MaxOvertimeMinsPerDay,
			p.MinHalfDayMinutes, p.MinFullDayMinutes, p.SingleLateMaxMins,
			p.WeeklyOffDays, p.Notes)
	}

	var newID uuid.UUID
	if err := row.Scan(&newID); err != nil {
		return nil, err
	}
	return r.GetPolicy(ctx, tx, p.CompanyID, newID)
}

func (r *Repository) DeactivatePolicyInTx(ctx context.Context, tx pgx.Tx, companyID int64, policyID uuid.UUID) (*AttendancePolicy, error) {
	before, err := r.GetPolicy(ctx, tx, companyID, policyID)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE hr_attendance_policies
		SET is_active = false, updated_at = now()
		WHERE company_id = $1 AND policy_id = $2
	`, companyID, policyID); err != nil {
		return nil, err
	}
	return before, nil
}
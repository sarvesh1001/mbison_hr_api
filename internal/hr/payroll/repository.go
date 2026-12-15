package payroll

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type Repository struct{}

func NewRepository() *Repository { return &Repository{} }

func (r *Repository) ValidateActiveEmployee(ctx context.Context, q db.DBTX, companyID int64, empID uuid.UUID) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM hr_employees WHERE company_id = $1 AND employee_id = $2 AND is_active = true)
	`, companyID, empID).Scan(&ok)
	return ok, err
}

func (r *Repository) GetEmployeeLocationID(ctx context.Context, q db.DBTX, companyID int64, empID uuid.UUID) (*int64, error) {
	var locID *int64
	err := q.QueryRow(ctx, `
		SELECT work_location_id FROM hr_employees WHERE company_id = $1 AND employee_id = $2
	`, companyID, empID).Scan(&locID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrEmployeeNotFound
	}
	return locID, err
}

func (r *Repository) ValidateLocationInCompany(ctx context.Context, q db.DBTX, companyID, locID int64) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM hr_locations WHERE company_id = $1 AND id = $2 AND is_active = true)
	`, companyID, locID).Scan(&ok)
	return ok, err
}

func (r *Repository) GetEmployeeIDByUserID(ctx context.Context, q db.DBTX, companyID int64, userID uuid.UUID) (*uuid.UUID, error) {
	var empID uuid.UUID
	err := q.QueryRow(ctx, `
		SELECT employee_id FROM hr_employees WHERE company_id = $1 AND user_id = $2 AND is_active = true
	`, companyID, userID).Scan(&empID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &empID, err
}

func (r *Repository) ListComponents(ctx context.Context, q db.DBTX, companyID int64) ([]PayrollComponent, error) {
	rows, err := q.Query(ctx, `
		SELECT component_id, company_id, component_code, component_type, description, is_taxable, is_system, is_active
		FROM payroll_components
		WHERE company_id = $1 AND is_active = true
		ORDER BY is_system DESC, component_type, component_code
	`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PayrollComponent{}
	for rows.Next() {
		var c PayrollComponent
		if err := rows.Scan(&c.ComponentID, &c.CompanyID, &c.ComponentCode, &c.ComponentType, &c.Description, &c.IsTaxable, &c.IsSystem, &c.IsActive); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *Repository) ListSalaryStructures(ctx context.Context, q db.DBTX, companyID int64, allowedLocIDs []int64, all bool) ([]SalaryStructure, error) {
	where := "ess.company_id = $1 AND e.is_active = true"
	args := []any{companyID}
	if !all {
		where += " AND e.work_location_id = ANY($2::bigint[])"
		args = append(args, allowedLocIDs)
	}

	rows, err := q.Query(ctx, `
		SELECT DISTINCT ON (ess.employee_id)
		       ess.salary_id, ess.company_id, ess.employee_id, e.employee_code, e.full_name,
		       ess.effective_from, ess.effective_to, ess.monthly_gross, ess.components,
		       ess.pf_enabled, ess.esi_enabled, ess.pt_enabled, ess.tds_enabled, ess.monthly_tds, ess.created_at
		FROM employee_salary_structures ess
		JOIN hr_employees e ON e.employee_id = ess.employee_id
		WHERE `+where+`
		ORDER BY ess.employee_id, ess.effective_from DESC, ess.created_at DESC
	`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SalaryStructure{}
	for rows.Next() {
		var s SalaryStructure
		var effFrom time.Time
		var effTo *time.Time
		var rawComps []byte
		if err := rows.Scan(
			&s.SalaryID, &s.CompanyID, &s.EmployeeID, &s.EmployeeCode, &s.EmployeeName,
			&effFrom, &effTo, &s.MonthlyGross, &rawComps,
			&s.PFEnabled, &s.ESIEnabled, &s.PTEnabled, &s.TDSEnabled, &s.MonthlyTDS, &s.CreatedAt,
		); err != nil {
			return nil, err
		}
		s.EffectiveFrom = effFrom.Format("2006-01-02")
		if effTo != nil {
			t := effTo.Format("2006-01-02")
			s.EffectiveTo = &t
		}
		_ = json.Unmarshal(rawComps, &s.Components)
		out = append(out, s)
	}
	return out, rows.Err()
}

// ListSalaryTemplates returns all salary templates (active + historical) for a
// company, with resolved department / designation names for HR review.
func (r *Repository) ListSalaryTemplates(ctx context.Context, q db.DBTX, companyID int64) ([]SalaryTemplate, error) {
	rows, err := q.Query(ctx, `
		SELECT st.template_id, st.company_id, st.scope_type,
		       st.department_id, dept.name,
		       st.designation_id, desig.name,
		       st.name, st.monthly_gross, st.components,
		       st.pf_enabled, st.esi_enabled, st.pt_enabled, st.is_active, st.created_at
		FROM hr_salary_templates st
		LEFT JOIN hr_org_units dept  ON dept.org_unit_id  = st.department_id
		LEFT JOIN hr_org_units desig ON desig.org_unit_id = st.designation_id
		WHERE st.company_id = $1
		ORDER BY st.is_active DESC, st.scope_type, st.name
	`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SalaryTemplate{}
	for rows.Next() {
		var t SalaryTemplate
		var rawComps []byte
		if err := rows.Scan(
			&t.TemplateID, &t.CompanyID, &t.ScopeType,
			&t.DepartmentID, &t.DepartmentName,
			&t.DesignationID, &t.DesignationName,
			&t.Name, &t.MonthlyGross, &rawComps,
			&t.PFEnabled, &t.ESIEnabled, &t.PTEnabled, &t.IsActive, &t.CreatedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(rawComps, &t.Components)
		out = append(out, t)
	}
	return out, rows.Err()
}

// ListUnassignedEmployees returns active employees who have neither an
// employee_salary_structures row nor a matching hr_salary_templates row.
func (r *Repository) ListUnassignedEmployees(ctx context.Context, q db.DBTX, companyID int64, allowedLocIDs []int64, all bool) ([]UnassignedSalaryEmployee, error) {
	where := "e.company_id = $1 AND e.is_active = true"
	args := []any{companyID}
	if !all {
		where += " AND e.work_location_id = ANY($2::bigint[])"
		args = append(args, allowedLocIDs)
	}

	rows, err := q.Query(ctx, `
		SELECT e.employee_id, e.employee_code, e.full_name, dept.name, desig.name
		FROM hr_employees e
		LEFT JOIN hr_org_units dept  ON dept.org_unit_id  = e.department_id
		LEFT JOIN hr_org_units desig ON desig.org_unit_id = e.designation_id
		WHERE `+where+`
		  AND NOT EXISTS (
		      SELECT 1 FROM employee_salary_structures ess
		      WHERE ess.company_id = e.company_id AND ess.employee_id = e.employee_id
		  )
		  AND NOT EXISTS (
		      SELECT 1 FROM hr_salary_templates st
		      WHERE st.company_id = e.company_id AND st.is_active = true
		        AND (
		            (st.scope_type = 'designation' AND st.designation_id = e.designation_id) OR
		            (st.scope_type = 'department'  AND st.department_id  = e.department_id) OR
		            (st.scope_type = 'company')
		        )
		  )
		ORDER BY e.employee_code ASC
	`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UnassignedSalaryEmployee{}
	for rows.Next() {
		var u UnassignedSalaryEmployee
		if err := rows.Scan(&u.EmployeeID, &u.EmployeeCode, &u.FullName, &u.DepartmentName, &u.DesignationName); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (r *Repository) ListAttendanceRules(ctx context.Context, q db.DBTX, companyID int64) ([]AttendanceRule, error) {
	rows, err := q.Query(ctx, `
		SELECT rule_id, company_id, rule_type, component_code, calculation_type, based_on, threshold_mins, value, is_active
		FROM payroll_attendance_rules
		WHERE company_id = $1 AND is_active = true
		ORDER BY rule_type, created_at DESC
	`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AttendanceRule{}
	for rows.Next() {
		var ar AttendanceRule
		if err := rows.Scan(&ar.RuleID, &ar.CompanyID, &ar.RuleType, &ar.ComponentCode, &ar.CalculationType, &ar.BasedOn, &ar.ThresholdMins, &ar.Value, &ar.IsActive); err != nil {
			return nil, err
		}
		out = append(out, ar)
	}
	return out, rows.Err()
}

func (r *Repository) ListFines(ctx context.Context, q db.DBTX, companyID int64, allowedLocIDs []int64, all bool) ([]EmployeeFine, error) {
	where := "f.company_id = $1"
	args := []any{companyID}
	if !all {
		where += " AND e.work_location_id = ANY($2::bigint[])"
		args = append(args, allowedLocIDs)
	}

	rows, err := q.Query(ctx, `
		SELECT f.fine_id, f.company_id, f.employee_id, e.employee_code, e.full_name,
		       f.fine_date, f.amount, f.reason, f.component_code, f.payroll_run_id, f.is_processed, f.created_at
		FROM employee_fines f
		JOIN hr_employees e ON e.employee_id = f.employee_id
		WHERE `+where+`
		ORDER BY f.is_processed ASC, f.fine_date DESC
		LIMIT 200
	`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EmployeeFine{}
	for rows.Next() {
		var f EmployeeFine
		var dt time.Time
		if err := rows.Scan(&f.FineID, &f.CompanyID, &f.EmployeeID, &f.EmployeeCode, &f.EmployeeName,
			&dt, &f.Amount, &f.Reason, &f.ComponentCode, &f.PayrollRunID, &f.IsProcessed, &f.CreatedAt); err != nil {
			return nil, err
		}
		f.FineDate = dt.Format("2006-01-02")
		out = append(out, f)
	}
	return out, rows.Err()
}

func (r *Repository) ListLoans(ctx context.Context, q db.DBTX, companyID int64, allowedLocIDs []int64, all bool) ([]EmployeeLoan, error) {
	where := "l.company_id = $1"
	args := []any{companyID}
	if !all {
		where += " AND e.work_location_id = ANY($2::bigint[])"
		args = append(args, allowedLocIDs)
	}

	rows, err := q.Query(ctx, `
		SELECT l.loan_id, l.company_id, l.employee_id, e.employee_code, e.full_name,
		       l.principal, l.emi_amount, l.total_emis, l.paid_emis, l.component_code, l.status, l.created_at
		FROM employee_loans l
		JOIN hr_employees e ON e.employee_id = l.employee_id
		WHERE `+where+`
		ORDER BY l.status ASC, l.created_at DESC
		LIMIT 200
	`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EmployeeLoan{}
	for rows.Next() {
		var l EmployeeLoan
		if err := rows.Scan(&l.LoanID, &l.CompanyID, &l.EmployeeID, &l.EmployeeCode, &l.EmployeeName,
			&l.Principal, &l.EMIAmount, &l.TotalEMIs, &l.PaidEMIs, &l.ComponentCode, &l.Status, &l.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (r *Repository) ListRuns(ctx context.Context, q db.DBTX, companyID int64, limit int, allowedLocIDs []int64, all bool) ([]PayrollRun, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	where := "company_id = $1"
	args := []any{companyID}
	limitIdx := 2
	if !all {
		where += " AND work_location_id = ANY($2::bigint[])"
		args = append(args, allowedLocIDs)
		limitIdx = 3
	}
	args = append(args, limit)

	rows, err := q.Query(ctx, fmt.Sprintf(`
		SELECT run_id, company_id, work_location_id, period_start, period_end, status,
		       total_employees, processed_count, failed_count,
		       total_gross, total_deduction, total_net,
		       created_by, approved_by, approved_at, paid_at, created_at, updated_at
		FROM payroll_runs
		WHERE %s
		ORDER BY created_at DESC
		LIMIT $%d
	`, where, limitIdx), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PayrollRun{}
	for rows.Next() {
		pr, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *pr)
	}
	return out, rows.Err()
}

func (r *Repository) GetRun(ctx context.Context, q db.DBTX, companyID int64, runID uuid.UUID) (*PayrollRun, error) {
	row := q.QueryRow(ctx, `
		SELECT run_id, company_id, work_location_id, period_start, period_end, status,
		       total_employees, processed_count, failed_count,
		       total_gross, total_deduction, total_net,
		       created_by, approved_by, approved_at, paid_at, created_at, updated_at
		FROM payroll_runs
		WHERE company_id = $1 AND run_id = $2
	`, companyID, runID)
	pr, err := scanRun(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrRunNotFound
	}
	return pr, err
}

func (r *Repository) ListRunItems(ctx context.Context, q db.DBTX, companyID int64, runID uuid.UUID, allowedLocIDs []int64, all bool) ([]PayrollItem, error) {
	where := "pi.company_id = $1 AND pi.run_id = $2"
	args := []any{companyID, runID}
	if !all {
		where += " AND e.work_location_id = ANY($3::bigint[])"
		args = append(args, allowedLocIDs)
	}

	rows, err := q.Query(ctx, `
		SELECT pi.item_id, pi.run_id, pi.company_id, pi.employee_id, e.employee_code, e.full_name,
		       pi.total_days, pi.payable_days, pi.unpaid_days, pi.gross_amount, pi.deductions, pi.net_amount
		FROM payroll_items pi
		JOIN hr_employees e ON e.employee_id = pi.employee_id
		WHERE `+where+`
		ORDER BY e.employee_code ASC
	`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []PayrollItem{}
	for rows.Next() {
		var it PayrollItem
		if err := rows.Scan(
			&it.ItemID, &it.RunID, &it.CompanyID, &it.EmployeeID, &it.EmployeeCode, &it.EmployeeName,
			&it.TotalDays, &it.PayableDays, &it.UnpaidDays, &it.GrossAmount, &it.Deductions, &it.NetAmount,
		); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range out {
		lRows, err := q.Query(ctx, `
			SELECT component_code, component_type, amount
			FROM payroll_ledger WHERE item_id = $1
			ORDER BY component_type, component_code
		`, out[i].ItemID)
		if err != nil {
			return nil, fmt.Errorf("load ledger lines: %w", err)
		}
		for lRows.Next() {
			var ll LedgerLine
			if lRows.Scan(&ll.Code, &ll.Type, &ll.Amount) == nil {
				out[i].Lines = append(out[i].Lines, ll)
			}
		}
		lRows.Close()
	}
	return out, nil
}

func scanRun(row interface{ Scan(...any) error }) (*PayrollRun, error) {
	var pr PayrollRun
	var ps, pe time.Time
	err := row.Scan(
		&pr.RunID, &pr.CompanyID, &pr.WorkLocationID, &ps, &pe, &pr.Status,
		&pr.TotalEmployees, &pr.ProcessedCount, &pr.FailedCount,
		&pr.TotalGross, &pr.TotalDeduction, &pr.TotalNet,
		&pr.CreatedBy, &pr.ApprovedBy, &pr.ApprovedAt, &pr.PaidAt, &pr.CreatedAt, &pr.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	pr.PeriodStart = ps.Format("2006-01-02")
	pr.PeriodEnd = pe.Format("2006-01-02")
	return &pr, nil
}
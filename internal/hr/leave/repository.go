package leave

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type Repository struct{}

func NewRepository() *Repository { return &Repository{} }

// ── Leave Types ──────────────────────────────────────────────────────────────

const selectLeaveTypeCols = `
	leave_type_id, company_id, code, name, description,
	is_paid, annual_quota, requires_document, max_consecutive_days, is_restricted,
	is_active, created_at
`

func (r *Repository) ListLeaveTypes(ctx context.Context, q db.DBTX, companyID int64, includeInactive bool) ([]LeaveType, error) {
	where := "company_id = $1"
	if !includeInactive {
		where += " AND is_active = true"
	}
	rows, err := q.Query(ctx, `
		SELECT `+selectLeaveTypeCols+`
		FROM leave_types
		WHERE `+where+`
		ORDER BY is_active DESC, code ASC
	`, companyID)
	if err != nil {
		return nil, fmt.Errorf("list leave_types: %w", err)
	}
	defer rows.Close()

	out := []LeaveType{}
	for rows.Next() {
		lt, err := scanLeaveType(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *lt)
	}
	return out, rows.Err()
}

func (r *Repository) GetLeaveType(ctx context.Context, q db.DBTX, companyID int64, leaveTypeID uuid.UUID) (*LeaveType, error) {
	row := q.QueryRow(ctx, `
		SELECT `+selectLeaveTypeCols+`
		FROM leave_types
		WHERE company_id = $1 AND leave_type_id = $2
	`, companyID, leaveTypeID)
	return scanLeaveType(row)
}

func (r *Repository) InsertLeaveTypeInTx(ctx context.Context, tx pgx.Tx, lt LeaveType) (*LeaveType, error) {
	row := tx.QueryRow(ctx, `
		INSERT INTO leave_types (
			company_id, code, name, description, is_paid, annual_quota,
			requires_document, max_consecutive_days, is_restricted
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		RETURNING `+selectLeaveTypeCols,
		lt.CompanyID, lt.Code, lt.Name, lt.Description, lt.IsPaid, lt.AnnualQuota,
		lt.RequiresDocument, lt.MaxConsecutiveDays, lt.IsRestricted,
	)
	created, err := scanLeaveType(row)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrLeaveTypeExists
		}
		return nil, fmt.Errorf("insert leave_type: %w", err)
	}
	return created, nil
}

func (r *Repository) UpdateLeaveTypeInTx(ctx context.Context, tx pgx.Tx, lt LeaveType) (*LeaveType, error) {
	row := tx.QueryRow(ctx, `
		UPDATE leave_types
		SET code                 = $3,
		    name                 = $4,
		    description          = $5,
		    is_paid              = $6,
		    annual_quota         = $7,
		    requires_document    = $8,
		    max_consecutive_days = $9,
		    is_restricted        = $10,
		    is_active            = $11
		WHERE company_id = $1 AND leave_type_id = $2
		RETURNING `+selectLeaveTypeCols,
		lt.CompanyID, lt.LeaveTypeID, lt.Code, lt.Name, lt.Description, lt.IsPaid, lt.AnnualQuota,
		lt.RequiresDocument, lt.MaxConsecutiveDays, lt.IsRestricted, lt.IsActive,
	)
	updated, err := scanLeaveType(row)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrLeaveTypeExists
		}
		return nil, err
	}
	return updated, nil
}

func scanLeaveType(row interface{ Scan(...any) error }) (*LeaveType, error) {
	var lt LeaveType
	err := row.Scan(
		&lt.LeaveTypeID, &lt.CompanyID, &lt.Code, &lt.Name, &lt.Description,
		&lt.IsPaid, &lt.AnnualQuota, &lt.RequiresDocument, &lt.MaxConsecutiveDays, &lt.IsRestricted,
		&lt.IsActive, &lt.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrLeaveTypeNotFound
	}
	if err != nil {
		return nil, err
	}
	return &lt, nil
}

// ── Policy Rules (Company / Department / Designation / Employee) ─────────────

func (r *Repository) ListPolicyRules(ctx context.Context, q db.DBTX, companyID int64, leaveTypeID *uuid.UUID) ([]LeavePolicyRule, error) {
	where := []string{"lpr.company_id = $1", "lpr.is_active = true"}
	args := []any{companyID}
	if leaveTypeID != nil && *leaveTypeID != uuid.Nil {
		where = append(where, "lpr.leave_type_id = $2")
		args = append(args, *leaveTypeID)
	}

	rows, err := q.Query(ctx, `
		SELECT lpr.rule_id, lpr.company_id, lpr.leave_type_id, lt.code, lt.name,
		       lpr.scope_type, lpr.department_id, dept.name,
		       lpr.designation_id, desig.name,
		       lpr.employee_id, emp.full_name,
		       lpr.annual_quota, lpr.is_eligible, lpr.notes, lpr.is_active, lpr.created_at, lpr.updated_at
		FROM leave_policy_rules lpr
		JOIN leave_types lt ON lt.leave_type_id = lpr.leave_type_id
		LEFT JOIN hr_org_units dept ON dept.org_unit_id = lpr.department_id
		LEFT JOIN hr_org_units desig ON desig.org_unit_id = lpr.designation_id
		LEFT JOIN hr_employees emp ON emp.employee_id = lpr.employee_id
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY lt.code ASC,
		         CASE lpr.scope_type WHEN 'employee' THEN 1 WHEN 'designation' THEN 2 WHEN 'department' THEN 3 ELSE 4 END,
		         lpr.created_at DESC
	`, args...)
	if err != nil {
		return nil, fmt.Errorf("list leave_policy_rules: %w", err)
	}
	defer rows.Close()

	out := []LeavePolicyRule{}
	for rows.Next() {
		rule, err := scanPolicyRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *rule)
	}
	return out, rows.Err()
}

func (r *Repository) GetPolicyRule(ctx context.Context, q db.DBTX, companyID int64, ruleID uuid.UUID) (*LeavePolicyRule, error) {
	row := q.QueryRow(ctx, `
		SELECT lpr.rule_id, lpr.company_id, lpr.leave_type_id, lt.code, lt.name,
		       lpr.scope_type, lpr.department_id, dept.name,
		       lpr.designation_id, desig.name,
		       lpr.employee_id, emp.full_name,
		       lpr.annual_quota, lpr.is_eligible, lpr.notes, lpr.is_active, lpr.created_at, lpr.updated_at
		FROM leave_policy_rules lpr
		JOIN leave_types lt ON lt.leave_type_id = lpr.leave_type_id
		LEFT JOIN hr_org_units dept ON dept.org_unit_id = lpr.department_id
		LEFT JOIN hr_org_units desig ON desig.org_unit_id = lpr.designation_id
		LEFT JOIN hr_employees emp ON emp.employee_id = lpr.employee_id
		WHERE lpr.company_id = $1 AND lpr.rule_id = $2
	`, companyID, ruleID)
	return scanPolicyRule(row)
}

func (r *Repository) UpsertPolicyRuleInTx(ctx context.Context, tx pgx.Tx, in LeavePolicyRule) (*LeavePolicyRule, error) {
	// Deactivate any existing active rule for the exact same scope target so upsert is clean across all 4 partial unique indexes
	_, err := tx.Exec(ctx, `
		UPDATE leave_policy_rules
		SET is_active = false, updated_at = now()
		WHERE company_id = $1
		  AND leave_type_id = $2
		  AND scope_type = $3
		  AND is_active = true
		  AND (department_id  IS NOT DISTINCT FROM $4)
		  AND (designation_id IS NOT DISTINCT FROM $5)
		  AND (employee_id    IS NOT DISTINCT FROM $6)
	`, in.CompanyID, in.LeaveTypeID, in.ScopeType, in.DepartmentID, in.DesignationID, in.EmployeeID)
	if err != nil {
		return nil, err
	}

	var ruleID uuid.UUID
	err = tx.QueryRow(ctx, `
		INSERT INTO leave_policy_rules (
			company_id, leave_type_id, scope_type, department_id, designation_id, employee_id,
			annual_quota, is_eligible, notes, is_active
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,true)
		RETURNING rule_id
	`, in.CompanyID, in.LeaveTypeID, in.ScopeType, in.DepartmentID, in.DesignationID, in.EmployeeID,
		in.AnnualQuota, in.IsEligible, in.Notes,
	).Scan(&ruleID)
	if err != nil {
		return nil, err
	}
	return r.GetPolicyRule(ctx, tx, in.CompanyID, ruleID)
}

func (r *Repository) DeactivatePolicyRuleInTx(ctx context.Context, tx pgx.Tx, companyID int64, ruleID uuid.UUID) (*LeavePolicyRule, error) {
	before, err := r.GetPolicyRule(ctx, tx, companyID, ruleID)
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `
		UPDATE leave_policy_rules SET is_active = false, updated_at = now()
		WHERE company_id = $1 AND rule_id = $2
	`, companyID, ruleID)
	if err != nil {
		return nil, err
	}
	return before, nil
}

func scanPolicyRule(row interface{ Scan(...any) error }) (*LeavePolicyRule, error) {
	var r LeavePolicyRule
	err := row.Scan(
		&r.RuleID, &r.CompanyID, &r.LeaveTypeID, &r.LeaveTypeCode, &r.LeaveTypeName,
		&r.ScopeType, &r.DepartmentID, &r.DepartmentName,
		&r.DesignationID, &r.DesignationName,
		&r.EmployeeID, &r.EmployeeName,
		&r.AnnualQuota, &r.IsEligible, &r.Notes, &r.IsActive, &r.CreatedAt, &r.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrPolicyRuleNotFound
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// ── Employee Meta, Effective Policy Resolution & Balances ────────────────────

func (r *Repository) GetEmployeeMeta(ctx context.Context, q db.DBTX, companyID int64, empID uuid.UUID) (*employeeMeta, error) {
	var m employeeMeta
	err := q.QueryRow(ctx, `
		SELECT employee_id, user_id, full_name, work_location_id, department_id, designation_id
		FROM hr_employees
		WHERE company_id = $1 AND employee_id = $2 AND is_active = true
	`, companyID, empID).Scan(&m.EmployeeID, &m.UserID, &m.FullName, &m.WorkLocationID, &m.DepartmentID, &m.DesignationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrEmployeeNotFound
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *Repository) GetEmployeeIDByUserID(ctx context.Context, q db.DBTX, companyID int64, userID uuid.UUID) (*uuid.UUID, error) {
	var empID uuid.UUID
	err := q.QueryRow(ctx, `
		SELECT employee_id FROM hr_employees
		WHERE company_id = $1 AND user_id = $2 AND is_active = true
	`, companyID, userID).Scan(&empID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &empID, nil
}

func (r *Repository) ValidateOrgUnitInCompany(ctx context.Context, q db.DBTX, companyID int64, orgUnitID uuid.UUID, unitType string) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM hr_org_units WHERE company_id = $1 AND org_unit_id = $2 AND unit_type = $3 AND is_active = true)
	`, companyID, orgUnitID, unitType).Scan(&ok)
	return ok, err
}

// ResolveEffectivePolicy picks the highest-priority rule for (employee, leaveType):
// employee > designation > department > company > leave_types default (if not restricted).
func (r *Repository) ResolveEffectivePolicyInTx(
	ctx context.Context,
	q db.DBTX,
	companyID int64,
	emp *employeeMeta,
	lt *LeaveType,
) (quota float64, eligible bool, source string, err error) {
	var (
		ruleQuota    float64
		ruleEligible bool
		ruleScope    string
	)
	err = q.QueryRow(ctx, `
		SELECT annual_quota, is_eligible, scope_type
		FROM leave_policy_rules
		WHERE company_id = $1
		  AND leave_type_id = $2
		  AND is_active = true
		  AND (
		      (scope_type = 'employee'    AND employee_id = $3) OR
		      (scope_type = 'designation' AND designation_id = $4) OR
		      (scope_type = 'department'  AND department_id = $5) OR
		      (scope_type = 'company')
		  )
		ORDER BY CASE scope_type
		    WHEN 'employee'    THEN 1
		    WHEN 'designation' THEN 2
		    WHEN 'department'  THEN 3
		    ELSE 4
		END ASC
		LIMIT 1
	`, companyID, lt.LeaveTypeID, emp.EmployeeID, emp.DesignationID, emp.DepartmentID).
		Scan(&ruleQuota, &ruleEligible, &ruleScope)
	if err == nil {
		return ruleQuota, ruleEligible, ruleScope, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, false, "", err
	}
	if lt.IsRestricted {
		return 0, false, "restricted", nil
	}
	return lt.AnnualQuota, true, "default", nil
}

func (r *Repository) ListBalances(ctx context.Context, q db.DBTX, companyID int64, emp *employeeMeta, year int) ([]LeaveBalance, error) {
	rows, err := q.Query(ctx, `
		WITH matched_rule AS (
			SELECT DISTINCT ON (lpr.leave_type_id)
			       lpr.leave_type_id, lpr.annual_quota, lpr.is_eligible, lpr.scope_type
			FROM leave_policy_rules lpr
			WHERE lpr.company_id = $1
			  AND lpr.is_active = true
			  AND (
			      (lpr.scope_type = 'employee'    AND lpr.employee_id = $2) OR
			      (lpr.scope_type = 'designation' AND lpr.designation_id = $3) OR
			      (lpr.scope_type = 'department'  AND lpr.department_id = $4) OR
			      (lpr.scope_type = 'company')
			  )
			ORDER BY lpr.leave_type_id,
			         CASE lpr.scope_type
			             WHEN 'employee'    THEN 1
			             WHEN 'designation' THEN 2
			             WHEN 'department'  THEN 3
			             ELSE 4
			         END ASC
		)
		SELECT lt.company_id,
		       $2::uuid AS employee_id,
		       lt.leave_type_id,
		       lt.code,
		       lt.name,
		       lt.description,
		       lt.is_paid,
		       lt.requires_document,
		       lt.max_consecutive_days,
		       lt.is_restricted,
		       COALESCE(mr.scope_type, 'default') AS policy_source,
		       $5::int AS year,
		       COALESCE(lb.allocated, mr.annual_quota, lt.annual_quota) AS allocated,
		       COALESCE(lb.used, 0)    AS used,
		       COALESCE(lb.pending, 0) AS pending
		FROM leave_types lt
		LEFT JOIN matched_rule mr ON mr.leave_type_id = lt.leave_type_id
		LEFT JOIN leave_balances lb
		  ON lb.company_id = lt.company_id
		 AND lb.leave_type_id = lt.leave_type_id
		 AND lb.employee_id = $2
		 AND lb.year = $5
		WHERE lt.company_id = $1
		  AND lt.is_active = true
		  AND COALESCE(mr.is_eligible, NOT lt.is_restricted OR lb.allocated IS NOT NULL) = true
		ORDER BY lt.code ASC
	`, companyID, emp.EmployeeID, emp.DesignationID, emp.DepartmentID, year)
	if err != nil {
		return nil, fmt.Errorf("list leave_balances: %w", err)
	}
	defer rows.Close()

	out := []LeaveBalance{}
	for rows.Next() {
		var b LeaveBalance
		if err := rows.Scan(
			&b.CompanyID, &b.EmployeeID, &b.LeaveTypeID, &b.LeaveTypeCode, &b.LeaveTypeName,
			&b.Description, &b.IsPaid, &b.RequiresDocument, &b.MaxConsecutiveDays, &b.IsRestricted,
			&b.PolicySource, &b.Year, &b.Allocated, &b.Used, &b.Pending,
		); err != nil {
			return nil, err
		}
		b.Available = b.Allocated - b.Used - b.Pending
		out = append(out, b)
	}
	return out, rows.Err()
}

func (r *Repository) UpsertBalanceGrantInTx(ctx context.Context, tx pgx.Tx, companyID int64, empID, leaveTypeID uuid.UUID, year int, days float64) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO leave_balances (company_id, employee_id, leave_type_id, year, allocated)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (company_id, employee_id, leave_type_id, year) DO UPDATE SET
			allocated  = EXCLUDED.allocated,
			updated_at = now()
	`, companyID, empID, leaveTypeID, year, days)
	return err
}

func (r *Repository) EnsureAndLockBalanceInTx(
	ctx context.Context,
	tx pgx.Tx,
	companyID int64,
	emp *employeeMeta,
	lt *LeaveType,
	year int,
) (allocated, used, pending float64, err error) {
	quota, eligible, _, err := r.ResolveEffectivePolicyInTx(ctx, tx, companyID, emp, lt)
	if err != nil {
		return 0, 0, 0, err
	}

	// Check if an explicit balance row already exists (e.g. granted manually)
	err = tx.QueryRow(ctx, `
		SELECT allocated, used, pending
		FROM leave_balances
		WHERE company_id = $1 AND employee_id = $2 AND leave_type_id = $3 AND year = $4
		FOR UPDATE
	`, companyID, emp.EmployeeID, lt.LeaveTypeID, year).Scan(&allocated, &used, &pending)
	if err == nil {
		if !eligible && allocated <= 0 {
			return 0, 0, 0, ErrNotEligibleForLeave
		}
		return allocated, used, pending, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, 0, err
	}

	if !eligible {
		return 0, 0, 0, ErrNotEligibleForLeave
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO leave_balances (company_id, employee_id, leave_type_id, year, allocated)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT DO NOTHING
	`, companyID, emp.EmployeeID, lt.LeaveTypeID, year, quota)
	if err != nil {
		return 0, 0, 0, err
	}

	err = tx.QueryRow(ctx, `
		SELECT allocated, used, pending
		FROM leave_balances
		WHERE company_id = $1 AND employee_id = $2 AND leave_type_id = $3 AND year = $4
		FOR UPDATE
	`, companyID, emp.EmployeeID, lt.LeaveTypeID, year).Scan(&allocated, &used, &pending)
	return allocated, used, pending, err
}

func (r *Repository) HasOverlappingRequestInTx(ctx context.Context, tx pgx.Tx, companyID int64, empID uuid.UUID, startDate, endDate string) (bool, error) {
	var overlap bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM leave_requests
			WHERE company_id = $1
			  AND employee_id = $2
			  AND status IN ('pending', 'approved')
			  AND daterange(start_date, end_date, '[]') && daterange($3::date, $4::date, '[]')
		)
	`, companyID, empID, startDate, endDate).Scan(&overlap)
	return overlap, err
}

func (r *Repository) AddPendingBalanceInTx(ctx context.Context, tx pgx.Tx, companyID int64, empID, leaveTypeID uuid.UUID, year int, delta float64) error {
	_, err := tx.Exec(ctx, `
		UPDATE leave_balances
		SET pending = GREATEST(0, pending + $5), updated_at = now()
		WHERE company_id = $1 AND employee_id = $2 AND leave_type_id = $3 AND year = $4
	`, companyID, empID, leaveTypeID, year, delta)
	return err
}

func (r *Repository) FinalizeBalanceOnReviewInTx(ctx context.Context, tx pgx.Tx, companyID int64, empID, leaveTypeID uuid.UUID, year int, days float64, approve bool) error {
	if approve {
		_, err := tx.Exec(ctx, `
			UPDATE leave_balances
			SET pending    = GREATEST(0, pending - $5),
			    used       = used + $5,
			    updated_at = now()
			WHERE company_id = $1 AND employee_id = $2 AND leave_type_id = $3 AND year = $4
		`, companyID, empID, leaveTypeID, year, days)
		return err
	}
	_, err := tx.Exec(ctx, `
		UPDATE leave_balances
		SET pending    = GREATEST(0, pending - $5),
		    updated_at = now()
		WHERE company_id = $1 AND employee_id = $2 AND leave_type_id = $3 AND year = $4
	`, companyID, empID, leaveTypeID, year, days)
	return err
}

// ── Leave Requests ───────────────────────────────────────────────────────────

func (r *Repository) InsertRequestInTx(ctx context.Context, tx pgx.Tx, companyID int64, empID, leaveTypeID uuid.UUID, startDate, endDate string, days float64, reason, attachmentURL *string) (*LeaveRequest, error) {
	var reqID uuid.UUID
	err := tx.QueryRow(ctx, `
		INSERT INTO leave_requests (company_id, employee_id, leave_type_id, start_date, end_date, total_days, reason, attachment_url)
		VALUES ($1,$2,$3,$4::date,$5::date,$6,$7,$8)
		RETURNING request_id
	`, companyID, empID, leaveTypeID, startDate, endDate, days, reason, attachmentURL).Scan(&reqID)
	if err != nil {
		return nil, err
	}
	return r.GetRequestByID(ctx, tx, companyID, reqID, false)
}

func (r *Repository) GetRequestByID(ctx context.Context, q db.DBTX, companyID int64, reqID uuid.UUID, forUpdate bool) (*LeaveRequest, error) {
	lockSQL := ""
	if forUpdate {
		lockSQL = " FOR UPDATE OF lr"
	}
	row := q.QueryRow(ctx, `
		SELECT lr.request_id, lr.company_id, lr.employee_id, e.employee_code, e.full_name,
		       lr.leave_type_id, lt.code, lt.name,
		       lr.start_date, lr.end_date, lr.total_days, lr.reason, lr.attachment_url, lr.status,
		       lr.reviewed_by, lr.reviewed_at, lr.review_note, lr.created_at, lr.updated_at
		FROM leave_requests lr
		JOIN hr_employees e ON e.employee_id = lr.employee_id
		JOIN leave_types lt ON lt.leave_type_id = lr.leave_type_id
		WHERE lr.company_id = $1 AND lr.request_id = $2
	`+lockSQL, companyID, reqID)
	return scanLeaveRequest(row)
}

func (r *Repository) ListRequests(ctx context.Context, q db.DBTX, companyID int64, f ListRequestsFilter, allowedLocIDs []int64, all bool) ([]LeaveRequest, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	where := []string{"lr.company_id = $1"}
	args := []any{companyID}
	idx := 2

	if !all {
		where = append(where, fmt.Sprintf("e.work_location_id = ANY($%d::bigint[])", idx))
		args = append(args, allowedLocIDs)
		idx++
	}
	if f.EmployeeID != nil {
		where = append(where, fmt.Sprintf("lr.employee_id = $%d", idx))
		args = append(args, *f.EmployeeID)
		idx++
	}
	if f.Status != "" {
		where = append(where, fmt.Sprintf("lr.status = $%d", idx))
		args = append(args, f.Status)
		idx++
	}

	args = append(args, f.Limit, f.Offset)
	rows, err := q.Query(ctx, fmt.Sprintf(`
		SELECT lr.request_id, lr.company_id, lr.employee_id, e.employee_code, e.full_name,
		       lr.leave_type_id, lt.code, lt.name,
		       lr.start_date, lr.end_date, lr.total_days, lr.reason, lr.attachment_url, lr.status,
		       lr.reviewed_by, lr.reviewed_at, lr.review_note, lr.created_at, lr.updated_at
		FROM leave_requests lr
		JOIN hr_employees e ON e.employee_id = lr.employee_id
		JOIN leave_types lt ON lt.leave_type_id = lr.leave_type_id
		WHERE %s
		ORDER BY lr.created_at DESC
		LIMIT $%d OFFSET $%d
	`, strings.Join(where, " AND "), idx, idx+1), args...)
	if err != nil {
		return nil, fmt.Errorf("list leave_requests: %w", err)
	}
	defer rows.Close()

	out := []LeaveRequest{}
	for rows.Next() {
		lr, err := scanLeaveRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *lr)
	}
	return out, rows.Err()
}

func (r *Repository) UpdateRequestStatusInTx(ctx context.Context, tx pgx.Tx, companyID int64, reqID, reviewerUserID uuid.UUID, status string, note *string) (*LeaveRequest, error) {
	_, err := tx.Exec(ctx, `
		UPDATE leave_requests
		SET status      = $3,
		    reviewed_by = $4,
		    reviewed_at = now(),
		    review_note = $5,
		    updated_at  = now()
		WHERE company_id = $1 AND request_id = $2
	`, companyID, reqID, status, reviewerUserID, note)
	if err != nil {
		return nil, err
	}
	return r.GetRequestByID(ctx, tx, companyID, reqID, false)
}

func scanLeaveRequest(row interface{ Scan(...any) error }) (*LeaveRequest, error) {
	var (
		lr LeaveRequest
		sd time.Time
		ed time.Time
	)
	err := row.Scan(
		&lr.RequestID, &lr.CompanyID, &lr.EmployeeID, &lr.EmployeeCode, &lr.EmployeeName,
		&lr.LeaveTypeID, &lr.LeaveTypeCode, &lr.LeaveTypeName,
		&sd, &ed, &lr.TotalDays, &lr.Reason, &lr.AttachmentURL, &lr.Status,
		&lr.ReviewedBy, &lr.ReviewedAt, &lr.ReviewNote, &lr.CreatedAt, &lr.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrLeaveRequestNotFound
	}
	if err != nil {
		return nil, err
	}
	lr.StartDate = sd.Format("2006-01-02")
	lr.EndDate = ed.Format("2006-01-02")
	return &lr, nil
}
package employees

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type Repository struct{}

func NewRepository() *Repository { return &Repository{} }

const selectEmpCols = `
	employee_id, company_id, user_id, employee_code, biometric_code, full_name,
	(phone_hash IS NOT NULL) AS has_phone, email,
	department_id, designation_id, work_location_id, reports_to,
	hire_date, exit_date, employment_status, is_active, created_at, updated_at
`

func (r *Repository) List(ctx context.Context, q db.DBTX, companyID int64, f ListFilter, allowedLocIDs []int64, all bool) ([]Employee, error) {
	where := []string{"company_id = $1"}
	args := []any{companyID}
	idx := 2

	if !all {
		where = append(where, fmt.Sprintf("work_location_id = ANY($%d::bigint[])", idx))
		args = append(args, allowedLocIDs)
		idx++
	}
	if f.ActiveOnly {
		where = append(where, "is_active = true")
	}
	if f.WorkLocationID != nil && *f.WorkLocationID > 0 {
		where = append(where, fmt.Sprintf("work_location_id = $%d", idx))
		args = append(args, *f.WorkLocationID)
		idx++
	}
	if f.DepartmentID != nil && *f.DepartmentID != uuid.Nil {
		where = append(where, fmt.Sprintf("department_id = $%d", idx))
		args = append(args, *f.DepartmentID)
		idx++
	}
	if f.Status != "" {
		where = append(where, fmt.Sprintf("employment_status = $%d", idx))
		args = append(args, f.Status)
		idx++
	}
	if s := strings.TrimSpace(f.Search); s != "" {
		pattern := "%" + escapeLike(s) + "%"
		where = append(where, fmt.Sprintf(`(
			full_name ILIKE $%d ESCAPE '!'
			OR employee_code ILIKE $%d ESCAPE '!'
			OR COALESCE(biometric_code, '') ILIKE $%d ESCAPE '!'
		)`, idx, idx, idx))
		args = append(args, pattern)
		idx++
	}

	rows, err := q.Query(ctx, `
		SELECT `+selectEmpCols+`
		FROM hr_employees
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY is_active DESC, created_at DESC
	`, args...)
	if err != nil {
		return nil, fmt.Errorf("list hr_employees: %w", err)
	}
	defer rows.Close()

	out := []Employee{}
	for rows.Next() {
		e, err := scanEmployee(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *e)
	}
	return out, rows.Err()
}

func (r *Repository) GetByID(ctx context.Context, q db.DBTX, companyID int64, employeeID uuid.UUID) (*Employee, error) {
	row := q.QueryRow(ctx, `
		SELECT `+selectEmpCols+`
		FROM hr_employees
		WHERE company_id = $1 AND employee_id = $2
	`, companyID, employeeID)
	return scanEmployee(row)
}

func (r *Repository) ValidateLocationInCompany(ctx context.Context, q db.DBTX, companyID, locID int64) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM hr_locations WHERE company_id = $1 AND id = $2)`, companyID, locID).Scan(&ok)
	return ok, err
}

func (r *Repository) ValidateOrgUnitInCompany(ctx context.Context, q db.DBTX, companyID int64, orgUnitID uuid.UUID) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM hr_org_units WHERE company_id = $1 AND org_unit_id = $2)`, companyID, orgUnitID).Scan(&ok)
	return ok, err
}

func (r *Repository) ValidateEmployeeInCompany(ctx context.Context, q db.DBTX, companyID int64, empID uuid.UUID) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM hr_employees WHERE company_id = $1 AND employee_id = $2)`, companyID, empID).Scan(&ok)
	return ok, err
}

func (r *Repository) InsertInTx(
	ctx context.Context,
	tx pgx.Tx,
	companyID int64,
	userID *uuid.UUID,
	in CreateEmployeeInput,
	ep encryptedPhone,
) (*Employee, error) {
	row := tx.QueryRow(ctx, `
		INSERT INTO hr_employees (
			company_id, user_id, employee_code, biometric_code, full_name,
			phone_hash, phone_encrypted, phone_encrypted_dek, phone_key_id,
			email, department_id, designation_id, work_location_id, reports_to, hire_date
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15::date)
		RETURNING `+selectEmpCols,
		companyID, userID, in.EmployeeCode, in.BiometricCode, in.FullName,
		ep.Hash, ep.Enc, ep.DEK, ep.KeyID,
		in.Email, in.DepartmentID, in.DesignationID, in.WorkLocationID, in.ReportsTo, in.HireDate,
	)
	emp, err := scanEmployee(row)
	if err != nil {
		return nil, mapPgEmpError(err)
	}
	emp.Phone = in.Phone
	return emp, nil
}

func (r *Repository) UpdateInTx(
	ctx context.Context,
	tx pgx.Tx,
	emp Employee,
	ep *encryptedPhone,
) (*Employee, error) {
	var (
		hasPhoneUpdate bool
		pHash          *string
		pEnc           []byte
		pDEK           *string
		pKeyID         *uuid.UUID
	)
	if ep != nil {
		hasPhoneUpdate = true
		pHash = ep.Hash
		pEnc = ep.Enc
		pDEK = ep.DEK
		pKeyID = ep.KeyID
	}

	row := tx.QueryRow(ctx, `
		UPDATE hr_employees
		SET user_id             = $3,
		    employee_code       = $4,
		    biometric_code      = $5,
		    full_name           = $6,
		    phone_hash          = CASE WHEN $7 THEN $8 ELSE phone_hash END,
		    phone_encrypted     = CASE WHEN $7 THEN $9 ELSE phone_encrypted END,
		    phone_encrypted_dek = CASE WHEN $7 THEN $10 ELSE phone_encrypted_dek END,
		    phone_key_id        = CASE WHEN $7 THEN $11 ELSE phone_key_id END,
		    email               = $12,
		    department_id       = $13,
		    designation_id      = $14,
		    work_location_id    = $15,
		    reports_to          = $16,
		    hire_date           = $17::date,
		    employment_status   = $18,
		    is_active           = $19,
		    updated_at          = now()
		WHERE company_id = $1 AND employee_id = $2
		RETURNING `+selectEmpCols,
		emp.CompanyID, emp.EmployeeID,
		emp.UserID, emp.EmployeeCode, emp.BiometricCode, emp.FullName,
		hasPhoneUpdate, pHash, pEnc, pDEK, pKeyID,
		emp.Email, emp.DepartmentID, emp.DesignationID, emp.WorkLocationID, emp.ReportsTo,
		emp.HireDate, emp.EmploymentStatus, emp.IsActive,
	)
	updated, err := scanEmployee(row)
	if err != nil {
		return nil, mapPgEmpError(err)
	}
	return updated, nil
}

func (r *Repository) ExitInTx(ctx context.Context, tx pgx.Tx, companyID int64, employeeID uuid.UUID, exitDate string) (*Employee, error) {
	row := tx.QueryRow(ctx, `
		UPDATE hr_employees
		SET employment_status = 'exited',
		    is_active         = false,
		    exit_date         = $3::date,
		    updated_at        = now()
		WHERE company_id = $1 AND employee_id = $2
		RETURNING `+selectEmpCols,
		companyID, employeeID, exitDate,
	)
	return scanEmployee(row)
}

func (r *Repository) UpsertHRUserInTx(ctx context.Context, tx pgx.Tx, companyID int64, userID uuid.UUID, roleName string, workLocationID *int64) error {
	var roleID uuid.UUID
	err := tx.QueryRow(ctx, `
		SELECT role_id FROM hr_roles WHERE company_id = $1 AND role_name = $2
	`, companyID, roleName).Scan(&roleID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInvalidRole
	}
	if err != nil {
		return fmt.Errorf("lookup hr_role: %w", err)
	}

	scope := "primary"
	if roleName == "hr_owner" || roleName == "hr_manager" {
		scope = "all"
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO hr_users (company_id, user_id, role_id, primary_location_id, location_access_scope, is_active)
		VALUES ($1, $2, $3, $4, $5, true)
		ON CONFLICT (company_id, user_id) DO UPDATE SET
			role_id               = EXCLUDED.role_id,
			primary_location_id   = EXCLUDED.primary_location_id,
			location_access_scope = EXCLUDED.location_access_scope,
			is_active             = true,
			updated_at            = now()
	`, companyID, userID, roleID, workLocationID, scope)
	return err
}

func (r *Repository) DeactivateHRUserInTx(ctx context.Context, tx pgx.Tx, companyID int64, userID uuid.UUID) error {
	_, err := tx.Exec(ctx, `
		UPDATE hr_users SET is_active = false, updated_at = now()
		WHERE company_id = $1 AND user_id = $2
	`, companyID, userID)
	return err
}

func mapPgEmpError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		switch pgErr.ConstraintName {
		case "uq_hr_emp_biometric":
			return ErrBiometricCodeExists
		case "uq_hr_emp_user":
			return ErrUserAlreadyLinked
		default:
			return ErrEmployeeCodeExists
		}
	}
	return fmt.Errorf("hr_employee write: %w", err)
}

func escapeLike(value string) string {
	return strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(value)
}

func scanEmployee(row interface{ Scan(...any) error }) (*Employee, error) {
	var (
		e    Employee
		hire time.Time
		exit *time.Time
	)
	err := row.Scan(
		&e.EmployeeID, &e.CompanyID, &e.UserID, &e.EmployeeCode, &e.BiometricCode, &e.FullName,
		&e.HasPhone, &e.Email,
		&e.DepartmentID, &e.DesignationID, &e.WorkLocationID, &e.ReportsTo,
		&hire, &exit, &e.EmploymentStatus, &e.IsActive, &e.CreatedAt, &e.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrEmployeeNotFound
	}
	if err != nil {
		return nil, err
	}
	e.HireDate = hire.Format("2006-01-02")
	if exit != nil {
		s := exit.Format("2006-01-02")
		e.ExitDate = &s
	}
	return &e, nil
}

func (r *Repository) ResolveLocationID(ctx context.Context, q db.DBTX, companyID int64, key string) (*int64, error) {
	var id int64
	err := q.QueryRow(ctx, `
		SELECT id
		FROM hr_locations
		WHERE company_id = $1
		  AND is_active = true
		  AND (id::text = $2 OR LOWER(COALESCE(code, '')) = LOWER($2) OR LOWER(name) = LOWER($2))
		ORDER BY (id::text = $2) DESC, (LOWER(COALESCE(code, '')) = LOWER($2)) DESC
		LIMIT 1
	`, companyID, key).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrInvalidLocation
	}
	if err != nil {
		return nil, err
	}
	return &id, nil
}

func (r *Repository) ResolveOrgUnitID(ctx context.Context, q db.DBTX, companyID int64, unitType, key string) (*uuid.UUID, error) {
	var id uuid.UUID
	err := q.QueryRow(ctx, `
		SELECT org_unit_id
		FROM hr_org_units
		WHERE company_id = $1
		  AND unit_type = $2
		  AND is_active = true
		  AND (org_unit_id::text = $3 OR LOWER(COALESCE(code, '')) = LOWER($3) OR LOWER(name) = LOWER($3))
		ORDER BY (org_unit_id::text = $3) DESC, (LOWER(COALESCE(code, '')) = LOWER($3)) DESC
		LIMIT 1
	`, companyID, unitType, key).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrInvalidOrgUnit
	}
	if err != nil {
		return nil, err
	}
	return &id, nil
}

type ClaimedImportJob struct {
	JobID       uuid.UUID
	CompanyID   int64
	RequestedBy uuid.UUID
	DeviceID    string
	IPAddress   string
	UserAgent   string
	Rows        []CreateEmployeeInput
}

func (r *Repository) InsertImportJobInTx(
	ctx context.Context,
	tx pgx.Tx,
	actor auth.Actor,
	rows []CreateEmployeeInput,
	meta RequestMeta,
) (*ImportJob, error) {
	rawRows, err := json.Marshal(rows)
	if err != nil {
		return nil, err
	}
	var devPtr, ipPtr, uaPtr *string
	if actor.DeviceID != "" {
		d := actor.DeviceID
		devPtr = &d
	}
	if meta.IPAddress != "" {
		ip := meta.IPAddress
		ipPtr = &ip
	}
	if meta.UserAgent != "" {
		ua := meta.UserAgent
		uaPtr = &ua
	}

	row := tx.QueryRow(ctx, `
		INSERT INTO hr_employee_import_jobs (
			company_id, requested_by, device_id, status, total_rows, rows_payload, ip_address, user_agent
		) VALUES ($1, $2, $3, 'queued', $4, $5::jsonb, $6::inet, $7)
		RETURNING job_id, company_id, requested_by, status, total_rows, created_count, failed_count,
		          errors_json, started_at, completed_at, created_at, updated_at
	`, actor.CompanyID, actor.UserID, devPtr, len(rows), rawRows, ipPtr, uaPtr)
	return scanImportJob(row)
}

func (r *Repository) GetImportJob(ctx context.Context, q db.DBTX, companyID int64, jobID uuid.UUID) (*ImportJob, error) {
	row := q.QueryRow(ctx, `
		SELECT job_id, company_id, requested_by, status, total_rows, created_count, failed_count,
		       errors_json, started_at, completed_at, created_at, updated_at
		FROM hr_employee_import_jobs
		WHERE company_id = $1 AND job_id = $2
	`, companyID, jobID)
	return scanImportJob(row)
}

func (r *Repository) ListImportJobs(ctx context.Context, q db.DBTX, companyID int64, limit int) ([]*ImportJob, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	rows, err := q.Query(ctx, `
		SELECT job_id, company_id, requested_by, status, total_rows, created_count, failed_count,
		       errors_json, started_at, completed_at, created_at, updated_at
		FROM hr_employee_import_jobs
		WHERE company_id = $1
		ORDER BY created_at DESC
		LIMIT $2
	`, companyID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []*ImportJob{}
	for rows.Next() {
		j, err := scanImportJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (r *Repository) RecoverStaleImportJobs(ctx context.Context, q db.DBTX) (int64, error) {
	tag, err := q.Exec(ctx, `
		UPDATE hr_employee_import_jobs
		SET status = 'queued', updated_at = now()
		WHERE status = 'processing'
		  AND updated_at < now() - INTERVAL '3 minutes'
	`)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// ClaimNextImportJob claims the oldest queued job for a company that has no other
// import job currently in 'processing' status, using pg_try_advisory_xact_lock(company_id)
// + FOR UPDATE SKIP LOCKED so 100+ companies run concurrently without blocking each other.
func (r *Repository) ClaimNextImportJob(ctx context.Context, dbClient *db.Client) (*ClaimedImportJob, error) {
	var claimed *ClaimedImportJob
	err := dbClient.WithTx(ctx, func(tx pgx.Tx) error {
		var (
			c       ClaimedImportJob
			rawRows []byte
		)
		err := tx.QueryRow(ctx, `
			WITH candidate AS (
				SELECT j.job_id
				FROM hr_employee_import_jobs j
				WHERE j.status = 'queued'
				  AND pg_try_advisory_xact_lock(j.company_id)
				  AND NOT EXISTS (
				      SELECT 1 FROM hr_employee_import_jobs p
				      WHERE p.company_id = j.company_id
				        AND p.status = 'processing'
				  )
				ORDER BY j.created_at ASC
				LIMIT 1
				FOR UPDATE OF j SKIP LOCKED
			)
			UPDATE hr_employee_import_jobs j
			SET status     = 'processing',
			    started_at = COALESCE(j.started_at, now()),
			    updated_at = now()
			FROM candidate
			WHERE j.job_id = candidate.job_id
			RETURNING j.job_id, j.company_id, j.requested_by,
			          COALESCE(j.device_id, ''), COALESCE(j.ip_address::text, ''), COALESCE(j.user_agent, ''),
			          j.rows_payload
		`).Scan(&c.JobID, &c.CompanyID, &c.RequestedBy, &c.DeviceID, &c.IPAddress, &c.UserAgent, &rawRows)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := json.Unmarshal(rawRows, &c.Rows); err != nil {
			return err
		}
		claimed = &c
		return nil
	})
	return claimed, err
}

func (r *Repository) UpdateImportJobProgress(ctx context.Context, q db.DBTX, jobID uuid.UUID, created, failed int) {
	_, _ = q.Exec(ctx, `
		UPDATE hr_employee_import_jobs
		SET created_count = $2,
		    failed_count  = $3,
		    updated_at    = now()
		WHERE job_id = $1
	`, jobID, created, failed)
}

func (r *Repository) FinalizeImportJob(ctx context.Context, q db.DBTX, jobID uuid.UUID, status string, created, failed int, errs []ImportJobError) (*ImportJob, error) {
	if len(errs) > 200 {
		errs = errs[:200] // cap stored error payload
	}
	errBytes, _ := json.Marshal(errs)
	row := q.QueryRow(ctx, `
		UPDATE hr_employee_import_jobs
		SET status        = $2,
		    created_count = $3,
		    failed_count  = $4,
		    errors_json   = $5::jsonb,
		    completed_at  = now(),
		    updated_at    = now()
		WHERE job_id = $1
		RETURNING job_id, company_id, requested_by, status, total_rows, created_count, failed_count,
		          errors_json, started_at, completed_at, created_at, updated_at
	`, jobID, status, created, failed, errBytes)
	return scanImportJob(row)
}

func (r *Repository) IsHRUserActive(ctx context.Context, q db.DBTX, companyID int64, userID uuid.UUID) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM hr_users WHERE company_id = $1 AND user_id = $2 AND is_active = true)
	`, companyID, userID).Scan(&ok)
	return ok, err
}

func (r *Repository) LoadLookupMaps(ctx context.Context, q db.DBTX, companyID int64) (locs map[string]int64, depts map[string]uuid.UUID, desigs map[string]uuid.UUID, err error) {
	locs = map[string]int64{}
	depts = map[string]uuid.UUID{}
	desigs = map[string]uuid.UUID{}

	lRows, err := q.Query(ctx, `SELECT id, name, COALESCE(code, '') FROM hr_locations WHERE company_id = $1 AND is_active = true`, companyID)
	if err != nil {
		return nil, nil, nil, err
	}
	for lRows.Next() {
		var id int64
		var name, code string
		if err := lRows.Scan(&id, &name, &code); err == nil {
			locs[fmt.Sprintf("%d", id)] = id
			locs[strings.ToLower(strings.TrimSpace(name))] = id
			if code != "" {
				locs[strings.ToLower(strings.TrimSpace(code))] = id
			}
		}
	}
	lRows.Close()

	uRows, err := q.Query(ctx, `SELECT org_unit_id, unit_type, name, COALESCE(code, '') FROM hr_org_units WHERE company_id = $1 AND is_active = true`, companyID)
	if err != nil {
		return nil, nil, nil, err
	}
	for uRows.Next() {
		var id uuid.UUID
		var utype, name, code string
		if err := uRows.Scan(&id, &utype, &name, &code); err == nil {
			target := depts
			if utype == "designation" {
				target = desigs
			} else if utype != "department" {
				continue
			}
			target[strings.ToLower(id.String())] = id
			target[strings.ToLower(strings.TrimSpace(name))] = id
			if code != "" {
				target[strings.ToLower(strings.TrimSpace(code))] = id
			}
		}
	}
	uRows.Close()
	return locs, depts, desigs, nil
}

func scanImportJob(row interface{ Scan(...any) error }) (*ImportJob, error) {
	var (
		j       ImportJob
		errJSON []byte
	)
	err := row.Scan(
		&j.JobID, &j.CompanyID, &j.RequestedBy, &j.Status, &j.TotalRows,
		&j.CreatedCount, &j.FailedCount, &errJSON,
		&j.StartedAt, &j.CompletedAt, &j.CreatedAt, &j.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrImportJobNotFound
	}
	if err != nil {
		return nil, err
	}
	if len(errJSON) > 0 {
		_ = json.Unmarshal(errJSON, &j.Errors)
	}
	return &j, nil
}
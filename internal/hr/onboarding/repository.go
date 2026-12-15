package onboarding

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type Repository struct{}

func NewRepository() *Repository { return &Repository{} }

func (r *Repository) GetCompanyStatusAndPlan(ctx context.Context, q db.DBTX, companyID int64) (status, planCode string, found bool, err error) {
	err = q.QueryRow(ctx, `
		SELECT status, plan_code
		FROM hr_companies
		WHERE company_id = $1
	`, companyID).Scan(&status, &planCode)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, fmt.Errorf("get hr company status: %w", err)
	}
	return status, planCode, true, nil
}

func (r *Repository) GetCompanyProfile(ctx context.Context, q db.DBTX, companyID int64) (*CompanyProfile, error) {
	var p CompanyProfile
	err := q.QueryRow(ctx, `
		SELECT company_id, company_uuid, name, slug, status, plan_code, timezone,
		       trial_ends_at, current_period_end, created_at, updated_at
		FROM hr_companies
		WHERE company_id = $1
	`, companyID).Scan(
		&p.CompanyID, &p.CompanyUUID, &p.Name, &p.Slug, &p.Status, &p.PlanCode, &p.Timezone,
		&p.TrialEndsAt, &p.CurrentPeriodEnd, &p.CreatedAt, &p.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrCompanyNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get hr company profile: %w", err)
	}
	return &p, nil
}

func (r *Repository) GetActiveEmployeeIDByUser(ctx context.Context, q db.DBTX, companyID int64, userID uuid.UUID) (*uuid.UUID, error) {
	var empID uuid.UUID
	err := q.QueryRow(ctx, `
		SELECT employee_id
		FROM hr_employees
		WHERE company_id = $1 AND user_id = $2 AND is_active = true
	`, companyID, userID).Scan(&empID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get active employee by user: %w", err)
	}
	return &empID, nil
}

func (r *Repository) GetHRUserRole(ctx context.Context, q db.DBTX, companyID int64, userID uuid.UUID) (roleName string, isActive bool, found bool, err error) {
	err = q.QueryRow(ctx, `
		SELECT r.role_name, u.is_active
		FROM hr_users u
		JOIN hr_roles r ON r.role_id = u.role_id
		WHERE u.company_id = $1 AND u.user_id = $2
	`, companyID, userID).Scan(&roleName, &isActive)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, false, nil
	}
	if err != nil {
		return "", false, false, fmt.Errorf("get hr user role: %w", err)
	}
	return roleName, isActive, true, nil
}

func (r *Repository) CompanyExists(ctx context.Context, q db.DBTX, companyID int64) (bool, error) {
	var exists bool
	err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM hr_companies WHERE company_id = $1)`, companyID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check hr company exists: %w", err)
	}
	return exists, nil
}

func (r *Repository) GetActivePlanTrialDays(ctx context.Context, q db.DBTX, planCode string) (int, error) {
	var trialDays int
	err := q.QueryRow(ctx, `
		SELECT trial_days
		FROM hr_plans
		WHERE code = $1 AND is_active = true
	`, planCode).Scan(&trialDays)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrInvalidPlan
	}
	if err != nil {
		return 0, fmt.Errorf("get hr plan: %w", err)
	}
	return trialDays, nil
}

func (r *Repository) InsertHRCompanyInTx(
	ctx context.Context,
	tx pgx.Tx,
	companyID int64,
	companyUUID uuid.UUID,
	name, slug, planCode, timezone string,
	trialEnd time.Time,
) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO hr_companies (
			company_id, company_uuid, name, slug, status, plan_code, timezone, trial_ends_at, current_period_end
		) VALUES ($1, $2, $3, $4, 'trial', $5, $6, $7, $7)
	`, companyID, companyUUID, name, slug, planCode, timezone, trialEnd)
	if err != nil {
		return fmt.Errorf("insert hr_company: %w", err)
	}
	return nil
}

func (r *Repository) InsertTrialSubscriptionInTx(
	ctx context.Context,
	tx pgx.Tx,
	companyID int64,
	planCode string,
	periodStart, periodEnd time.Time,
) (uuid.UUID, error) {
	var subID uuid.UUID
	err := tx.QueryRow(ctx, `
		INSERT INTO hr_subscriptions (company_id, plan_code, status, billing_cycle, period_start, period_end)
		VALUES ($1, $2, 'trialing', 'monthly', $3, $4)
		RETURNING subscription_id
	`, companyID, planCode, periodStart, periodEnd).Scan(&subID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("insert hr_subscription: %w", err)
	}
	return subID, nil
}

func (r *Repository) InsertDefaultLocationInTx(ctx context.Context, tx pgx.Tx, companyID int64, name, timezone string) (int64, error) {
	var locID int64
	err := tx.QueryRow(ctx, `
		INSERT INTO hr_locations (company_id, name, code, timezone, is_default)
		VALUES ($1, $2, 'HQ', $3, true)
		RETURNING id
	`, companyID, name, timezone).Scan(&locID)
	if err != nil {
		return 0, fmt.Errorf("insert default hr_location: %w", err)
	}
	return locID, nil
}

func (r *Repository) CreateRoleWithPermsInTx(
	ctx context.Context,
	tx pgx.Tx,
	companyID int64,
	name string,
	roleType int,
	desc string,
	permNames []string,
) (uuid.UUID, error) {
	var roleID uuid.UUID
	err := tx.QueryRow(ctx, `
		INSERT INTO hr_roles (company_id, role_name, role_type, is_system_role, description)
		VALUES ($1, $2, $3, true, $4)
		RETURNING role_id
	`, companyID, name, roleType, desc).Scan(&roleID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("insert hr_role %s: %w", name, err)
	}

	if permNames == nil {
		_, err = tx.Exec(ctx, `
			INSERT INTO hr_role_permissions (role_id, permission_id)
			SELECT $1, permission_id FROM hr_permissions
		`, roleID)
	} else if len(permNames) > 0 {
		_, err = tx.Exec(ctx, `
			INSERT INTO hr_role_permissions (role_id, permission_id)
			SELECT $1, permission_id FROM hr_permissions WHERE permission_name = ANY($2::text[])
		`, roleID, permNames)
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("insert hr_role_permissions %s: %w", name, err)
	}
	return roleID, nil
}

func (r *Repository) InsertHRUserInTx(ctx context.Context, tx pgx.Tx, companyID int64, userID, roleID uuid.UUID, primaryLocID int64) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO hr_users (company_id, user_id, role_id, primary_location_id, location_access_scope)
		VALUES ($1, $2, $3, $4, 'all')
	`, companyID, userID, roleID, primaryLocID)
	if err != nil {
		return fmt.Errorf("insert hr_user: %w", err)
	}
	return nil
}

func (r *Repository) UpdateCompanyProfileInTx(ctx context.Context, tx pgx.Tx, companyID int64, name, timezone string) (*CompanyProfile, error) {
	var p CompanyProfile
	err := tx.QueryRow(ctx, `
		UPDATE hr_companies
		SET name       = $2,
		    timezone   = $3,
		    updated_at = now()
		WHERE company_id = $1
		RETURNING company_id, company_uuid, name, slug, status, plan_code, timezone,
		          trial_ends_at, current_period_end, created_at, updated_at
	`, companyID, name, timezone).Scan(
		&p.CompanyID, &p.CompanyUUID, &p.Name, &p.Slug, &p.Status, &p.PlanCode, &p.Timezone,
		&p.TrialEndsAt, &p.CurrentPeriodEnd, &p.CreatedAt, &p.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrCompanyNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("update hr_company: %w", err)
	}
	return &p, nil
}
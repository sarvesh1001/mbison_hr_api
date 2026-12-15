package org

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type Repository struct{}

func NewRepository() *Repository { return &Repository{} }

// ── Work Locations ───────────────────────────────────────────────────────────

func (r *Repository) ListLocations(ctx context.Context, q db.DBTX, companyID int64, includeInactive bool, allowedIDs []int64, all bool) ([]Location, error) {
	where := "company_id = $1"
	args := []any{companyID}
	if !includeInactive {
		where += " AND is_active = true"
	}
	if !all {
		where += " AND id = ANY($2::bigint[])"
		args = append(args, allowedIDs)
	}
	rows, err := q.Query(ctx, `
		SELECT id, company_id, name, code, timezone, address, latitude, longitude,
		       geofence_radius_m, is_default, is_active, created_at, updated_at
		FROM hr_locations
		WHERE `+where+`
		ORDER BY is_active DESC, is_default DESC, id ASC
	`, args...)
	if err != nil {
		return nil, fmt.Errorf("list hr_locations: %w", err)
	}
	defer rows.Close()

	out := []Location{}
	for rows.Next() {
		l, err := scanLocation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *l)
	}
	return out, rows.Err()
}

func (r *Repository) GetLocationByID(ctx context.Context, q db.DBTX, companyID, locationID int64) (*Location, error) {
	row := q.QueryRow(ctx, `
		SELECT id, company_id, name, code, timezone, address, latitude, longitude,
		       geofence_radius_m, is_default, is_active, created_at, updated_at
		FROM hr_locations
		WHERE company_id = $1 AND id = $2
	`, companyID, locationID)
	return scanLocation(row)
}

func (r *Repository) ClearDefaultLocationInTx(ctx context.Context, tx pgx.Tx, companyID int64) error {
	_, err := tx.Exec(ctx, `
		UPDATE hr_locations
		SET is_default = false, updated_at = now()
		WHERE company_id = $1 AND is_default = true
	`, companyID)
	return err
}

func (r *Repository) InsertLocationInTx(ctx context.Context, tx pgx.Tx, l Location) (*Location, error) {
	row := tx.QueryRow(ctx, `
		INSERT INTO hr_locations (
			company_id, name, code, timezone, address, latitude, longitude, geofence_radius_m, is_default
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		RETURNING id, company_id, name, code, timezone, address, latitude, longitude,
		          geofence_radius_m, is_default, is_active, created_at, updated_at
	`, l.CompanyID, l.Name, l.Code, l.Timezone, l.Address, l.Latitude, l.Longitude, l.GeofenceRadiusM, l.IsDefault)

	created, err := scanLocation(row)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrLocationAlreadyExists
		}
		return nil, fmt.Errorf("insert hr_location: %w", err)
	}
	return created, nil
}

func (r *Repository) UpdateLocationInTx(ctx context.Context, tx pgx.Tx, l Location) (*Location, error) {
	row := tx.QueryRow(ctx, `
		UPDATE hr_locations
		SET name              = $3,
		    code              = $4,
		    timezone          = $5,
		    address           = $6,
		    latitude          = $7,
		    longitude         = $8,
		    geofence_radius_m = $9,
		    is_default        = $10,
		    is_active         = $11,
		    updated_at        = now()
		WHERE company_id = $1 AND id = $2
		RETURNING id, company_id, name, code, timezone, address, latitude, longitude,
		          geofence_radius_m, is_default, is_active, created_at, updated_at
	`, l.CompanyID, l.ID, l.Name, l.Code, l.Timezone, l.Address, l.Latitude, l.Longitude, l.GeofenceRadiusM, l.IsDefault, l.IsActive)

	updated, err := scanLocation(row)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrLocationAlreadyExists
		}
		return nil, err
	}
	return updated, nil
}

func scanLocation(row interface{ Scan(...any) error }) (*Location, error) {
	var l Location
	err := row.Scan(
		&l.ID, &l.CompanyID, &l.Name, &l.Code, &l.Timezone, &l.Address,
		&l.Latitude, &l.Longitude, &l.GeofenceRadiusM, &l.IsDefault, &l.IsActive,
		&l.CreatedAt, &l.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrLocationNotFound
	}
	if err != nil {
		return nil, err
	}
	return &l, nil
}

// ── Org Units ────────────────────────────────────────────────────────────────

func (r *Repository) ListOrgUnits(ctx context.Context, q db.DBTX, companyID int64, unitType string, includeInactive bool) ([]OrgUnit, error) {
	where := "company_id = $1 AND ($2 = '' OR unit_type = $2)"
	if !includeInactive {
		where += " AND is_active = true"
	}
	rows, err := q.Query(ctx, `
		SELECT org_unit_id, company_id, parent_id, unit_type, name, code, is_active, created_at, updated_at
		FROM hr_org_units
		WHERE `+where+`
		ORDER BY is_active DESC, unit_type ASC, name ASC
	`, companyID, unitType)
	if err != nil {
		return nil, fmt.Errorf("list hr_org_units: %w", err)
	}
	defer rows.Close()

	out := []OrgUnit{}
	for rows.Next() {
		u, err := scanOrgUnit(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

func (r *Repository) GetOrgUnitByID(ctx context.Context, q db.DBTX, companyID int64, orgUnitID uuid.UUID) (*OrgUnit, error) {
	row := q.QueryRow(ctx, `
		SELECT org_unit_id, company_id, parent_id, unit_type, name, code, is_active, created_at, updated_at
		FROM hr_org_units
		WHERE company_id = $1 AND org_unit_id = $2
	`, companyID, orgUnitID)
	return scanOrgUnit(row)
}

func (r *Repository) OrgUnitExistsInCompany(ctx context.Context, q db.DBTX, companyID int64, orgUnitID uuid.UUID) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM hr_org_units WHERE company_id = $1 AND org_unit_id = $2)
	`, companyID, orgUnitID).Scan(&ok)
	return ok, err
}

func (r *Repository) InsertOrgUnitInTx(ctx context.Context, tx pgx.Tx, u OrgUnit) (*OrgUnit, error) {
	row := tx.QueryRow(ctx, `
		INSERT INTO hr_org_units (company_id, parent_id, unit_type, name, code)
		VALUES ($1,$2,$3,$4,$5)
		RETURNING org_unit_id, company_id, parent_id, unit_type, name, code, is_active, created_at, updated_at
	`, u.CompanyID, u.ParentID, u.UnitType, u.Name, u.Code)

	created, err := scanOrgUnit(row)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrOrgUnitAlreadyExists
		}
		return nil, fmt.Errorf("insert hr_org_unit: %w", err)
	}
	return created, nil
}

func (r *Repository) UpdateOrgUnitInTx(ctx context.Context, tx pgx.Tx, u OrgUnit) (*OrgUnit, error) {
	row := tx.QueryRow(ctx, `
		UPDATE hr_org_units
		SET parent_id  = $3,
		    unit_type  = $4,
		    name       = $5,
		    code       = $6,
		    is_active  = $7,
		    updated_at = now()
		WHERE company_id = $1 AND org_unit_id = $2
		RETURNING org_unit_id, company_id, parent_id, unit_type, name, code, is_active, created_at, updated_at
	`, u.CompanyID, u.OrgUnitID, u.ParentID, u.UnitType, u.Name, u.Code, u.IsActive)

	updated, err := scanOrgUnit(row)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrOrgUnitAlreadyExists
		}
		return nil, err
	}
	return updated, nil
}

func scanOrgUnit(row interface{ Scan(...any) error }) (*OrgUnit, error) {
	var u OrgUnit
	err := row.Scan(
		&u.OrgUnitID, &u.CompanyID, &u.ParentID, &u.UnitType, &u.Name, &u.Code,
		&u.IsActive, &u.CreatedAt, &u.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrOrgUnitNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}
package devices

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type Repository struct{}

func NewRepository() *Repository { return &Repository{} }

const selectDeviceCols = `
	device_id, company_id, work_location_id, source_type, device_name,
	serial_number, manufacturer, model, is_active, is_trusted, last_seen_at,
	created_at, updated_at
`

func (r *Repository) List(ctx context.Context, q db.DBTX, companyID int64, allowedLocIDs []int64, all bool) ([]Device, error) {
	where := "company_id = $1"
	args := []any{companyID}
	if !all {
		where += " AND work_location_id = ANY($2::bigint[])"
		args = append(args, allowedLocIDs)
	}
	rows, err := q.Query(ctx, `
		SELECT `+selectDeviceCols+`
		FROM attendance_devices
		WHERE `+where+`
		ORDER BY is_active DESC, created_at DESC
	`, args...)
	if err != nil {
		return nil, fmt.Errorf("list attendance_devices: %w", err)
	}
	defer rows.Close()

	out := []Device{}
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

func (r *Repository) GetByID(ctx context.Context, q db.DBTX, companyID int64, deviceID string) (*Device, error) {
	row := q.QueryRow(ctx, `
		SELECT `+selectDeviceCols+`
		FROM attendance_devices
		WHERE company_id = $1 AND device_id = $2
	`, companyID, deviceID)
	return scanDevice(row)
}

func (r *Repository) ResolveBySerial(ctx context.Context, q db.DBTX, serial string) (*Device, error) {
	row := q.QueryRow(ctx, `
		SELECT `+selectDeviceCols+`
		FROM attendance_devices
		WHERE (serial_number = $1 OR device_id = $1)
		  AND is_active = true AND is_trusted = true
	`, serial)
	return scanDevice(row)
}

func (r *Repository) InsertInTx(ctx context.Context, tx pgx.Tx, d Device) (*Device, error) {
	row := tx.QueryRow(ctx, `
		INSERT INTO attendance_devices (
			device_id, company_id, work_location_id, source_type, device_name,
			serial_number, manufacturer, model
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		RETURNING `+selectDeviceCols,
		d.DeviceID, d.CompanyID, d.WorkLocationID, d.SourceType, d.DeviceName,
		d.SerialNumber, d.Manufacturer, d.Model,
	)
	created, err := scanDevice(row)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrDeviceExists
		}
		return nil, err
	}
	return created, nil
}

func (r *Repository) UpdateInTx(ctx context.Context, tx pgx.Tx, d Device) (*Device, error) {
	row := tx.QueryRow(ctx, `
		UPDATE attendance_devices
		SET work_location_id = $3,
		    source_type      = $4,
		    device_name      = $5,
		    serial_number    = $6,
		    manufacturer     = $7,
		    model            = $8,
		    is_active        = $9,
		    is_trusted       = $10,
		    updated_at       = now()
		WHERE company_id = $1 AND device_id = $2
		RETURNING `+selectDeviceCols,
		d.CompanyID, d.DeviceID, d.WorkLocationID, d.SourceType, d.DeviceName,
		d.SerialNumber, d.Manufacturer, d.Model, d.IsActive, d.IsTrusted,
	)
	updated, err := scanDevice(row)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrDeviceExists
		}
		return nil, err
	}
	return updated, nil
}

func (r *Repository) InsertTokenInTx(ctx context.Context, tx pgx.Tx, companyID int64, deviceID, tokenHash string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO device_tokens (company_id, device_id, token_hash)
		VALUES ($1, $2, $3)
	`, companyID, deviceID, tokenHash)
	return err
}

func (r *Repository) RevokeAllTokensInTx(ctx context.Context, tx pgx.Tx, companyID int64, deviceID string) (int64, error) {
	tag, err := tx.Exec(ctx, `
		UPDATE device_tokens
		SET is_active = false, revoked_at = COALESCE(revoked_at, now())
		WHERE company_id = $1 AND device_id = $2 AND is_active = true
	`, companyID, deviceID)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func (r *Repository) AuthenticateByHash(ctx context.Context, q db.DBTX, tokenHash string) (DeviceContext, error) {
	var dc DeviceContext
	err := q.QueryRow(ctx, `
		SELECT d.company_id, d.device_id, d.source_type, d.work_location_id
		FROM device_tokens t
		JOIN attendance_devices d ON d.device_id = t.device_id
		WHERE t.token_hash = $1
		  AND t.is_active = true AND t.revoked_at IS NULL
		  AND (t.expires_at IS NULL OR t.expires_at > now())
		  AND d.is_active = true AND d.is_trusted = true
	`, tokenHash).Scan(&dc.CompanyID, &dc.DeviceID, &dc.SourceType, &dc.WorkLocationID)
	return dc, err
}

func (r *Repository) TouchLastSeen(ctx context.Context, q db.DBTX, deviceID, ip string) {
	_, _ = q.Exec(ctx, `
		UPDATE attendance_devices
		SET last_seen_at = now(), ip_address = COALESCE(NULLIF($2, ''), ip_address)
		WHERE device_id = $1
	`, deviceID, ip)
}

func scanDevice(row interface{ Scan(...any) error }) (*Device, error) {
	var d Device
	err := row.Scan(
		&d.DeviceID, &d.CompanyID, &d.WorkLocationID, &d.SourceType, &d.DeviceName,
		&d.SerialNumber, &d.Manufacturer, &d.Model, &d.IsActive, &d.IsTrusted, &d.LastSeenAt,
		&d.CreatedAt, &d.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrDeviceNotFound
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}
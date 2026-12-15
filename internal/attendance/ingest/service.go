package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/apperr"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type PunchInput struct {
	CompanyID        int64
	EmployeeID       *uuid.UUID // direct for self-punch or PIN lookup
	DeviceUserCode   string     // biometric enroll ID ('101', etc.)
	DeviceID         *string
	WorkLocationID   *int64
	SourceType       string // android_kiosk, usb_fingerprint, adms_push, local_agent, file_import, mobile_self
	VerificationMode string // face, fingerprint, pin, qr, card, gps_selfie, import
	EventType        string // punch, check_in, check_out
	EventTime        time.Time
	LivenessScore    *float64
	Latitude         *float64
	Longitude        *float64
	SnapshotURL      *string
	IPAddress        string
	ClientEventID    string
	RawPayload       any
	ActorUserID      *uuid.UUID
}

type PunchResult struct {
	EventID        uuid.UUID `json:"event_id"`
	EmployeeID     uuid.UUID `json:"employee_id"`
	EmployeeName   string    `json:"employee_name"`
	EventTime      time.Time `json:"event_time"`
	EventDateLocal string    `json:"event_date_local"`
	Timezone       string    `json:"timezone"`
	Duplicate      bool      `json:"duplicate"`
}

type Service struct{ db *db.Client }

func NewService(dbClient *db.Client) *Service { return &Service{db: dbClient} }

func (s *Service) Ingest(ctx context.Context, in PunchInput) (*PunchResult, error) {
	if in.CompanyID <= 0 {
		return nil, apperr.Validation("INVALID_COMPANY", "company_id required")
	}
	if in.EventType == "" {
		in.EventType = "punch"
	}
	if in.EventTime.IsZero() {
		in.EventTime = time.Now().UTC()
	} else {
		in.EventTime = in.EventTime.UTC()
	}

	empID, empName, empLocID, err := s.resolveEmployee(ctx, in)
	if err != nil {
		return nil, err
	}

	locID := in.WorkLocationID
	if locID == nil {
		locID = empLocID
	}

	tz := s.resolveTimezone(ctx, in.CompanyID, locID)
	loc, err := time.LoadLocation(tz)
	if err != nil {
		tz = "Asia/Kolkata"
		loc, _ = time.LoadLocation(tz)
	}
	localT := in.EventTime.In(loc)
	_, offsetSec := localT.Zone()
	offsetMins := int16(offsetSec / 60)
	localDate := time.Date(localT.Year(), localT.Month(), localT.Day(), 0, 0, 0, 0, time.UTC)

	dedupKey := in.ClientEventID
	if dedupKey == "" {
		devPart := "nodev"
		if in.DeviceID != nil && *in.DeviceID != "" {
			devPart = *in.DeviceID
		}
		// Prevent duplicate retries / re-uploads for same employee within same second
		dedupKey = fmt.Sprintf("%s:%s:%s:%s", in.SourceType, devPart, empID.String(), in.EventTime.Format("20060102150405"))
	}

	rawJSON := []byte(`{}`)
	if in.RawPayload != nil {
		if b, mErr := json.Marshal(in.RawPayload); mErr == nil {
			rawJSON = b
		}
	}

	var eventID uuid.UUID
	err = s.db.DBTX().QueryRow(ctx, `
		INSERT INTO attendance_events (
			company_id, employee_id, work_location_id, event_type,
			event_time, event_tz, event_offset_minutes, event_date_local,
			source_type, verification_mode, device_id, device_user_code,
			liveness_score, latitude, longitude, snapshot_url, ip_address,
			dedup_key, raw_payload, created_by
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20
		)
		ON CONFLICT (company_id, dedup_key) DO NOTHING
		RETURNING attendance_event_id
	`,
		in.CompanyID, empID, locID, in.EventType,
		in.EventTime, tz, offsetMins, localDate,
		in.SourceType, in.VerificationMode, in.DeviceID, nullStr(in.DeviceUserCode),
		in.LivenessScore, in.Latitude, in.Longitude, in.SnapshotURL, nullStr(in.IPAddress),
		dedupKey, rawJSON, in.ActorUserID,
	).Scan(&eventID)

	duplicate := false
	if errors.Is(err, pgx.ErrNoRows) {
		duplicate = true
	} else if err != nil {
		return nil, apperr.Internal(err)
	}

	return &PunchResult{
		EventID:        eventID,
		EmployeeID:     empID,
		EmployeeName:   empName,
		EventTime:      in.EventTime,
		EventDateLocal: localDate.Format("2006-01-02"),
		Timezone:       tz,
		Duplicate:      duplicate,
	}, nil
}

func (s *Service) resolveEmployee(ctx context.Context, in PunchInput) (uuid.UUID, string, *int64, error) {
	var (
		empID uuid.UUID
		name  string
		locID *int64
	)
	if in.EmployeeID != nil && *in.EmployeeID != uuid.Nil {
		err := s.db.ReadDBTX().QueryRow(ctx, `
			SELECT employee_id, full_name, work_location_id
			FROM hr_employees WHERE company_id = $1 AND employee_id = $2 AND is_active = true
		`, in.CompanyID, *in.EmployeeID).Scan(&empID, &name, &locID)
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, "", nil, apperr.NotFound("EMPLOYEE_NOT_FOUND", "active employee not found")
		}
		return empID, name, locID, err
	}

	if in.DeviceUserCode == "" {
		return uuid.Nil, "", nil, apperr.Validation("MISSING_USER_CODE", "employee_id or device_user_code required")
	}

	// 1. Check explicit per-device enrollment mapping
	if in.DeviceID != nil && *in.DeviceID != "" {
		err := s.db.ReadDBTX().QueryRow(ctx, `
			SELECT e.employee_id, e.full_name, e.work_location_id
			FROM device_enrollments de
			JOIN hr_employees e ON e.employee_id = de.employee_id
			WHERE de.company_id = $1 AND de.device_id = $2 AND de.device_user_code = $3
			  AND de.is_active = true AND e.is_active = true
		`, in.CompanyID, *in.DeviceID, in.DeviceUserCode).Scan(&empID, &name, &locID)
		if err == nil {
			return empID, name, locID, nil
		}
	}

	// 2. Fallback to company-wide biometric_code or employee_code on hr_employees
	err := s.db.ReadDBTX().QueryRow(ctx, `
		SELECT employee_id, full_name, work_location_id
		FROM hr_employees
		WHERE company_id = $1 AND is_active = true
		  AND (biometric_code = $2 OR employee_code = $2)
		LIMIT 1
	`, in.CompanyID, in.DeviceUserCode).Scan(&empID, &name, &locID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, "", nil, apperr.NotFound("UNMAPPED_BIOMETRIC_CODE", fmt.Sprintf("no employee mapped to code %q", in.DeviceUserCode))
	}
	return empID, name, locID, err
}

func (s *Service) resolveTimezone(ctx context.Context, companyID int64, locID *int64) string {
	var tz string
	if locID != nil {
		if err := s.db.ReadDBTX().QueryRow(ctx, `SELECT timezone FROM hr_locations WHERE id = $1 AND company_id = $2`, *locID, companyID).Scan(&tz); err == nil && tz != "" {
			return tz
		}
	}
	if err := s.db.ReadDBTX().QueryRow(ctx, `SELECT timezone FROM hr_companies WHERE company_id = $1`, companyID).Scan(&tz); err == nil && tz != "" {
		return tz
	}
	return "Asia/Kolkata"
}

func (s *Service) LocationTimezone(ctx context.Context, companyID int64, locID *int64) string {
	return s.resolveTimezone(ctx, companyID, locID)
}

func nullStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
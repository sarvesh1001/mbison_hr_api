package resolution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/apperr"
	"github.com/bhavikachhabra/mbison-hr-api/internal/attendance/ingest"
	"github.com/bhavikachhabra/mbison-hr-api/internal/audit"
	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type Service struct {
	db     *db.Client
	repo   *Repository
	ingest *ingest.Service
	audit  *audit.Service
}

func NewService(dbClient *db.Client, ing *ingest.Service, auditSvc *audit.Service) *Service {
	return &Service{
		db:     dbClient,
		repo:   NewRepository(),
		ingest: ing,
		audit:  auditSvc,
	}
}

// -----------------------------------------------------------------------------
// Roster & Summaries
// -----------------------------------------------------------------------------

func (s *Service) GetRoster(
	ctx context.Context,
	actor auth.Actor,
	dateStr string,
	departmentID *uuid.UUID,
	workLocationID *int64,
) ([]RosterItem, error) {
	if strings.TrimSpace(dateStr) == "" {
		dateStr = time.Now().UTC().Format("2006-01-02")
	}
	dt, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		return nil, ErrInvalidDate
	}
	ids, all, err := auth.AllowedLocationIDs(ctx, s.db.ReadDBTX(), actor)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if !all && len(ids) == 0 {
		return []RosterItem{}, nil
	}
	items, err := s.repo.GetRoster(ctx, s.db.ReadDBTX(), actor.CompanyID, dt, departmentID, workLocationID, ids, all)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

func (s *Service) ListSummaries(
	ctx context.Context,
	actor auth.Actor,
	from, to string,
	departmentID *uuid.UUID,
	workLocationID *int64,
) ([]DailySummary, error) {
	if from == "" || to == "" {
		now := time.Now().UTC().Format("2006-01-02")
		from, to = now, now
	}
	ids, all, err := auth.AllowedLocationIDs(ctx, s.db.ReadDBTX(), actor)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if !all && len(ids) == 0 {
		return []DailySummary{}, nil
	}
	items, err := s.repo.ListSummaries(ctx, s.db.ReadDBTX(), actor.CompanyID, from, to, departmentID, workLocationID, ids, all)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

func (s *Service) CheckEmployeeLocationAccess(ctx context.Context, actor auth.Actor, empID uuid.UUID) error {
	var locID *int64
	err := s.db.ReadDBTX().QueryRow(ctx, `
		SELECT work_location_id FROM hr_employees
		WHERE company_id = $1 AND employee_id = $2
	`, actor.CompanyID, empID).Scan(&locID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrEmployeeNotFound
	}
	if err != nil {
		return apperr.Internal(err)
	}
	ok, err := auth.CanAccessLocation(ctx, s.db.ReadDBTX(), actor, locID)
	if err != nil {
		return apperr.Internal(err)
	}
	if !ok {
		return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this employee's location")
	}
	return nil
}

// -----------------------------------------------------------------------------
// Effective Config Resolver
// -----------------------------------------------------------------------------

// ResolveEffectiveConfig resolves the effective attendance + shift config for
// an employee on a given date by combining:
//   - active shift (employee schedule > policy shift > company default)
//   - most specific policy (employee > designation > department > company)
//
// Always returns a cfg populated with sane defaults; error is only non-nil if
// the employee lookup itself fails hard (the resolver degrades gracefully for
// optional scopes).
func (s *Service) ResolveEffectiveConfig(
	ctx context.Context,
	companyID int64,
	empID uuid.UUID,
	date time.Time,
) (*EffectiveConfig, error) {
	// IMPORTANT: AttendanceRequired and AllowOvertime MUST default to true so
	// that an absent policy/shift never silently makes everyone exempt or
	// disables overtime payouts.
	cfg := &EffectiveConfig{
		EmployeeID:            empID,
		PolicySource:          "default",
		AttendanceRequired:    true,
		ShiftName:             "Default",
		StartTime:             "09:30:00",
		EndTime:               "18:30:00",
		BreakMinutes:          60,
		ExpectedMinutes:       480,
		AllowedLateMinutes:    15,
		EarlyExitGraceMins:    10,
		HalfDayMinMinutes:     240,
		FullDayMinMinutes:     420,
		AllowOvertime:         true,
		OvertimeThresholdMins: 30,
		WeeklyOffDays:         []int16{0},
	}

	q := s.db.ReadDBTX()

	// -------- 1. Employee dept + designation --------------------------------
	// Try both columns first; fall back gracefully if designation_id isn't
	// present on hr_employees (older schemas).
	var deptID, desigID *uuid.UUID
	err := q.QueryRow(ctx, `
		SELECT department_id, designation_id
		FROM hr_employees
		WHERE company_id = $1 AND employee_id = $2 AND is_active = true
	`, companyID, empID).Scan(&deptID, &desigID)
	if err != nil {
		// Graceful fallback: designation_id column may not exist.
		if ferr := q.QueryRow(ctx, `
			SELECT department_id FROM hr_employees
			WHERE company_id = $1 AND employee_id = $2 AND is_active = true
		`, companyID, empID).Scan(&deptID); ferr != nil {
			return cfg, nil // caller still gets defaults
		}
	}

	// -------- 2. Most specific active policy --------------------------------
	policy, pErr := s.repo.GetMostSpecificPolicy(ctx, q, companyID, empID, deptID, desigID)
	if pErr != nil {
		return cfg, nil
	}
	if policy != nil {
		cfg.PolicySource = policy.ScopeType
	}

	// -------- 3. Base shift ------------------------------------------------
	type shiftRow struct {
		id            uuid.UUID
		name          string
		startTime     string
		endTime       string
		isOvernight   bool
		breakMinutes  int
		expectedMins  int
		graceLate     int
		earlyExit     int
		halfDayMins   int
		fullDayMins   int
		allowOT       bool
		otThreshold   int
		maxOT         *int
		weeklyOffDays []int16
	}
	shiftSelect := `
		SELECT shift_id, name, start_time::text, end_time::text, is_overnight,
		       break_minutes, expected_minutes, grace_late_minutes, early_exit_grace_mins,
		       half_day_min_minutes, full_day_min_minutes, allow_overtime,
		       overtime_threshold_mins, max_overtime_mins_per_day, weekly_off_days
	`
	scanShift := func(row pgx.Row) (*shiftRow, error) {
		var sr shiftRow
		err := row.Scan(
			&sr.id, &sr.name, &sr.startTime, &sr.endTime, &sr.isOvernight,
			&sr.breakMinutes, &sr.expectedMins, &sr.graceLate, &sr.earlyExit,
			&sr.halfDayMins, &sr.fullDayMins, &sr.allowOT, &sr.otThreshold,
			&sr.maxOT, &sr.weeklyOffDays,
		)
		if err != nil {
			return nil, err
		}
		return &sr, nil
	}

	var baseShift *shiftRow

	// 3a. Employee's own schedule for the date
	if sr, err := scanShift(q.QueryRow(ctx, shiftSelect+`
		FROM hr_employee_schedules es
		JOIN hr_shifts s ON s.shift_id = es.shift_id
		WHERE es.company_id = $1 AND es.employee_id = $2 AND es.effective_from <= $3
		  AND (es.effective_to IS NULL OR es.effective_to >= $3)
		ORDER BY es.effective_from DESC LIMIT 1
	`, companyID, empID, date)); err == nil {
		baseShift = sr
	}

	// 3b. Policy shift_id
	if baseShift == nil && policy != nil && policy.ShiftID != nil {
		if sr, err := scanShift(q.QueryRow(ctx, shiftSelect+`
			FROM hr_shifts s
			WHERE s.company_id = $1 AND s.shift_id = $2 AND s.is_active = true
		`, companyID, *policy.ShiftID)); err == nil {
			baseShift = sr
		}
	}

	// 3c. Company default shift
	if baseShift == nil {
		if sr, err := scanShift(q.QueryRow(ctx, shiftSelect+`
			FROM hr_shifts s
			WHERE s.company_id = $1 AND s.is_active = true
			ORDER BY s.is_default DESC, s.created_at ASC LIMIT 1
		`, companyID)); err == nil {
			baseShift = sr
		}
	}

	if baseShift != nil {
		cfg.ShiftID = &baseShift.id
		cfg.ShiftName = baseShift.name
		cfg.StartTime = baseShift.startTime
		cfg.EndTime = baseShift.endTime
		cfg.IsOvernight = baseShift.isOvernight
		cfg.BreakMinutes = baseShift.breakMinutes
		cfg.ExpectedMinutes = baseShift.expectedMins
		cfg.AllowedLateMinutes = baseShift.graceLate
		cfg.EarlyExitGraceMins = baseShift.earlyExit
		cfg.HalfDayMinMinutes = baseShift.halfDayMins
		cfg.FullDayMinMinutes = baseShift.fullDayMins
		cfg.AllowOvertime = baseShift.allowOT
		cfg.OvertimeThresholdMins = baseShift.otThreshold
		cfg.MaxOvertimeMinsPerDay = baseShift.maxOT
		if len(baseShift.weeklyOffDays) > 0 {
			cfg.WeeklyOffDays = baseShift.weeklyOffDays
		}
	}

	// -------- 4. Apply policy overrides (highest precedence) ----------------
	if policy != nil {
		if policy.AttendanceRequired != nil {
			cfg.AttendanceRequired = *policy.AttendanceRequired
		}
		if policy.AllowedLateMinutes != nil {
			cfg.AllowedLateMinutes = *policy.AllowedLateMinutes
		}
		if policy.EarlyExitGraceMins != nil {
			cfg.EarlyExitGraceMins = *policy.EarlyExitGraceMins
		}
		if policy.AllowOvertime != nil {
			cfg.AllowOvertime = *policy.AllowOvertime
		}
		if policy.OvertimeThresholdMins != nil {
			cfg.OvertimeThresholdMins = *policy.OvertimeThresholdMins
		}
		if policy.MaxOvertimeMinsPerDay != nil {
			cfg.MaxOvertimeMinsPerDay = policy.MaxOvertimeMinsPerDay
		}
		if policy.MinHalfDayMinutes != nil {
			cfg.HalfDayMinMinutes = *policy.MinHalfDayMinutes
		}
		if policy.MinFullDayMinutes != nil {
			cfg.FullDayMinMinutes = *policy.MinFullDayMinutes
		}
		if policy.SingleLateMaxMins != nil {
			cfg.SingleLateMaxMins = policy.SingleLateMaxMins
		}
		if len(policy.WeeklyOffDays) > 0 {
			cfg.WeeklyOffDays = policy.WeeklyOffDays
		}
	}

	return cfg, nil
}

// -----------------------------------------------------------------------------
// Manual Mark
// -----------------------------------------------------------------------------

func (s *Service) MarkManualAttendance(ctx context.Context, actor auth.Actor, req ManualMarkRequest, meta RequestMeta) ([]DailySummary, error) {
	dt, err := time.Parse("2006-01-02", strings.TrimSpace(req.Date))
	if err != nil {
		return nil, ErrInvalidDate
	}
	dt = time.Date(dt.Year(), dt.Month(), dt.Day(), 0, 0, 0, 0, time.UTC)
	if len(req.Entries) == 0 || len(req.Entries) > 500 {
		return nil, ErrEmptyMarkBatch
	}

	for _, e := range req.Entries {
		switch e.Status {
		case "present", "absent", "half_day", "late", "exempt":
		default:
			return nil, ErrInvalidMarkStatus
		}
	}

	results := make([]DailySummary, 0, len(req.Entries))
	err = s.db.WithTx(ctx, func(tx pgx.Tx) error {
		allowedIDs, allLocs, err := auth.AllowedLocationIDs(ctx, tx, actor)
		if err != nil {
			return apperr.Internal(err)
		}

		for _, entry := range req.Entries {
			var locID *int64
			err := tx.QueryRow(ctx, `
				SELECT work_location_id FROM hr_employees
				WHERE company_id = $1 AND employee_id = $2 AND is_active = true
			`, actor.CompanyID, entry.EmployeeID).Scan(&locID)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrEmployeeNotFound
			}
			if err != nil {
				return apperr.Internal(err)
			}
			if !allLocs && (locID == nil || !slices.Contains(allowedIDs, *locID)) {
				return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this employee's location")
			}

			var locked bool
			_ = tx.QueryRow(ctx, `
				SELECT is_payroll_locked FROM attendance_daily_summaries
				WHERE company_id = $1 AND employee_id = $2 AND attendance_date = $3
			`, actor.CompanyID, entry.EmployeeID, dt).Scan(&locked)
			if locked {
				return ErrPayrollLocked
			}

			tz := s.ingest.LocationTimezone(ctx, actor.CompanyID, locID)
			loc, tzErr := time.LoadLocation(tz)
			if tzErr != nil {
				tz = "Asia/Kolkata"
				loc, _ = time.LoadLocation(tz)
			}
			dayStartLocal := time.Date(dt.Year(), dt.Month(), dt.Day(), 0, 0, 0, 0, loc)
			_, offsetSec := dayStartLocal.Zone()
			offsetMins := int16(offsetSec / 60)

			cfg, _ := s.ResolveEffectiveConfig(ctx, actor.CompanyID, entry.EmployeeID, dt)
			expectedMins := 480
			if cfg != nil && cfg.ExpectedMinutes > 0 {
				expectedMins = cfg.ExpectedMinutes
			}

			var (
				workedMins      = 0
				lateMins        = 0
				isPayable       = false
				payableFraction = 0.0
			)
			switch entry.Status {
			case "present":
				workedMins = expectedMins
				isPayable = true
				payableFraction = 1.0
			case "late":
				workedMins = expectedMins
				lateMins = 30
				if entry.LateMinutes != nil && *entry.LateMinutes >= 0 {
					lateMins = *entry.LateMinutes
				}
				isPayable = true
				payableFraction = 1.0
			case "half_day":
				workedMins = expectedMins / 2
				isPayable = true
				payableFraction = 0.5
			case "exempt":
				workedMins = expectedMins
				isPayable = true
				payableFraction = 1.0
			case "absent":
				workedMins = 0
				isPayable = false
				payableFraction = 0.0
			}
			if entry.WorkedMinutes != nil && *entry.WorkedMinutes >= 0 {
				workedMins = *entry.WorkedMinutes
			}

			sum, err := s.repo.UpsertManualSummaryInTx(
				ctx, tx, actor.CompanyID, entry.EmployeeID, locID, dt, tz, offsetMins,
				entry.Status, workedMins, expectedMins, lateMins,
				isPayable, payableFraction, req.Finalize, actor.UserID, entry.Notes,
			)
			if err != nil {
				return apperr.Internal(err)
			}
			results = append(results, *sum)
		}

		if s.audit != nil {
			if err := s.audit.Log(ctx, tx, audit.Entry{
				Action:     "hr.attendance.manual_mark",
				EntityType: "attendance_daily_summary",
				EntityID:   dt.Format("2006-01-02"),
				CompanyID:  &actor.CompanyID,
				Actor:      actor,
				After: audit.JSONOf(map[string]any{
					"date":     dt.Format("2006-01-02"),
					"count":    len(results),
					"finalize": req.Finalize,
					"entries":  req.Entries,
				}),
				DeviceID:  actor.DeviceID,
				IPAddress: meta.IPAddress,
				UserAgent: meta.UserAgent,
			}); err != nil {
				return apperr.Internal(err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return results, nil
}

// -----------------------------------------------------------------------------
// Auto-resolve
// -----------------------------------------------------------------------------

func (s *Service) ResolveEmployeeDay(ctx context.Context, companyID int64, empID uuid.UUID, date time.Time, finalize bool) (*DailySummary, error) {
	date = time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)

	// --- existing summary snapshot -----------------------------------------
	var (
		locked       bool
		existingSrc  string
		existingID   uuid.UUID
		existingStat string
		existingWork int
		existingExp  int
		existingOT   int
		existingLate int
		existingPay  bool
		existingFrac float64
		existingFin  bool
		existingTZ   string
	)
	existingErr := s.db.ReadDBTX().QueryRow(ctx, `
		SELECT summary_id, timezone, status, worked_minutes, expected_minutes, overtime_minutes,
		       late_minutes, is_payable, payable_fraction, is_finalized, is_payroll_locked,
		       COALESCE(metadata->>'source', '')
		FROM attendance_daily_summaries
		WHERE company_id = $1 AND employee_id = $2 AND attendance_date = $3
	`, companyID, empID, date).Scan(
		&existingID, &existingTZ, &existingStat, &existingWork, &existingExp, &existingOT,
		&existingLate, &existingPay, &existingFrac, &existingFin, &locked, &existingSrc,
	)
	if locked {
		return nil, ErrPayrollLocked
	}

	// --- employment window guard -------------------------------------------
	// Fetch hire_date + exit_date (and work_location_id in one shot). We must
	// never mark someone payable before they joined or after they exited.
	var (
		hireDate time.Time
		exitDate *time.Time
		locID    *int64
	)
	if err := s.db.ReadDBTX().QueryRow(ctx, `
		SELECT work_location_id, hire_date, exit_date
		FROM hr_employees WHERE company_id = $1 AND employee_id = $2
	`, companyID, empID).Scan(&locID, &hireDate, &exitDate); err != nil {
		return nil, ErrEmployeeNotFound
	}

	tz := s.ingest.LocationTimezone(ctx, companyID, locID)
	loc, err := time.LoadLocation(tz)
	if err != nil {
		tz = "Asia/Kolkata"
		loc, _ = time.LoadLocation(tz)
	}
	dayStartLocal := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, loc)
	_, offsetSec := dayStartLocal.Zone()
	offsetMins := int16(offsetSec / 60)

	// --- effective config ---------------------------------------------------
	cfg, err := s.ResolveEffectiveConfig(ctx, companyID, empID, date)
	if err != nil {
		return nil, err
	}

	// --- punches (overnight-aware) -----------------------------------------
	type rawEv struct {
		id     uuid.UUID
		evType string
		ts     time.Time
	}
	var events []rawEv

	fetch := func(query string, args ...any) error {
		rows, qErr := s.db.ReadDBTX().Query(ctx, query, args...)
		if qErr != nil {
			return qErr
		}
		defer rows.Close()
		for rows.Next() {
			var e rawEv
			if err := rows.Scan(&e.id, &e.evType, &e.ts); err != nil {
				return err
			}
			if len(events) > 0 && e.ts.Sub(events[len(events)-1].ts) < 2*time.Minute {
				continue
			}
			events = append(events, e)
		}
		return rows.Err()
	}

	usedOvernightWindow := false
	if cfg.IsOvernight {
		st, e1 := time.Parse("15:04:05", cfg.StartTime)
		et, e2 := time.Parse("15:04:05", cfg.EndTime)
		if e1 == nil && e2 == nil {
			shiftStartLocal := time.Date(date.Year(), date.Month(), date.Day(), st.Hour(), st.Minute(), 0, 0, loc)
			nextDay := date.AddDate(0, 0, 1)
			shiftEndLocal := time.Date(nextDay.Year(), nextDay.Month(), nextDay.Day(), et.Hour(), et.Minute(), 0, 0, loc)
			// Widen by 4h before start, 6h after end, then convert to UTC for
			// comparison against the stored UTC timestamps.
			windowStart := shiftStartLocal.Add(-4 * time.Hour).UTC()
			windowEnd := shiftEndLocal.Add(6 * time.Hour).UTC()
			if qErr := fetch(`
				SELECT attendance_event_id, event_type, event_time
				FROM attendance_events
				WHERE company_id = $1 AND employee_id = $2
				  AND event_time >= $3 AND event_time <= $4
				ORDER BY event_time ASC
			`, companyID, empID, windowStart, windowEnd); qErr != nil {
				return nil, apperr.Internal(qErr)
			}
			usedOvernightWindow = true
		}
	}
	if !usedOvernightWindow {
		if qErr := fetch(`
			SELECT attendance_event_id, event_type, event_time
			FROM attendance_events
			WHERE company_id = $1 AND employee_id = $2 AND event_date_local = $3
			ORDER BY event_time ASC
		`, companyID, empID, date); qErr != nil {
			return nil, apperr.Internal(qErr)
		}
	}

	// --- preserve manual_mark summaries when no biometrics exist -----------
	if len(events) == 0 && existingErr == nil && existingSrc == "manual_mark" {
		if finalize && !existingFin {
			_, _ = s.db.DBTX().Exec(ctx, `
				UPDATE attendance_daily_summaries SET is_finalized = true, generated_at = now()
				WHERE summary_id = $1 AND is_payroll_locked = false
			`, existingID)
			existingFin = true
		}
		return &DailySummary{
			SummaryID:       existingID,
			EmployeeID:      empID,
			AttendanceDate:  date.Format("2006-01-02"),
			Timezone:        existingTZ,
			Status:          existingStat,
			WorkedMinutes:   existingWork,
			ExpectedMinutes: existingExp,
			OvertimeMinutes: existingOT,
			LateMinutes:     existingLate,
			IsPayable:       existingPay,
			PayableFraction: existingFrac,
			IsFinalized:     existingFin,
			Source:          existingSrc,
		}, nil
	}

	var (
		status          = "absent"
		workedMins      = 0
		overtimeMins    = 0
		lateMins        = 0
		earlyExitMins   = 0
		isPayable       = false
		payableFraction = 0.0
		anomalies       []string
		paired          []PairedEvent
	)

	if len(events) > 0 {
		// Pair in/out
		for i := 0; i < len(events); i += 2 {
			inEv := events[i]
			p := PairedEvent{CheckInEventID: inEv.id, CheckInTime: inEv.ts}
			if i+1 < len(events) {
				outEv := events[i+1]
				mins := int(outEv.ts.Sub(inEv.ts).Minutes())
				p.CheckOutEventID = &outEv.id
				p.CheckOutTime = &outEv.ts
				p.WorkedMinutes = mins
				workedMins += mins
			} else {
				anomalies = append(anomalies, "missing_checkout")
			}
			paired = append(paired, p)
		}
		if workedMins > 240 && cfg.BreakMinutes > 0 {
			workedMins = max(0, workedMins-cfg.BreakMinutes)
		}

		// --- late with allowed-late threshold -------------------------------
		if st, pErr := time.Parse("15:04:05", cfg.StartTime); pErr == nil {
			shiftStart := time.Date(date.Year(), date.Month(), date.Day(), st.Hour(), st.Minute(), 0, 0, loc)
			firstIn := events[0].ts.In(loc)
			diff := int(firstIn.Sub(shiftStart).Minutes())
			if diff > cfg.AllowedLateMinutes {
				lateMins = diff
			}
		}

		// --- early exit against shift end (overnight-aware) -----------------
		if et, pErr := time.Parse("15:04:05", cfg.EndTime); pErr == nil && len(events)%2 == 0 {
			// even count ⇒ last event is a checkout
			endDate := date
			if cfg.IsOvernight {
				endDate = date.AddDate(0, 0, 1)
			}
			shiftEndLocal := time.Date(endDate.Year(), endDate.Month(), endDate.Day(), et.Hour(), et.Minute(), 0, 0, loc)
			lastOut := events[len(events)-1].ts.In(loc)
			if lastOut.Before(shiftEndLocal) {
				diff := int(shiftEndLocal.Sub(lastOut).Minutes())
				if diff > cfg.EarlyExitGraceMins {
					earlyExitMins = diff
				}
			}
		}

		// --- base status ---------------------------------------------------
		switch {
		case workedMins == 0 && len(events)%2 == 1:
			status = "incomplete"
			anomalies = append(anomalies, "single_punch_only")
		case workedMins >= cfg.FullDayMinMinutes:
			status = "present"
			if lateMins > 0 {
				status = "late"
			}
			isPayable = true
			payableFraction = 1.0
		case workedMins >= cfg.HalfDayMinMinutes:
			status = "half_day"
			isPayable = true
			payableFraction = 0.5
		default:
			status = "absent"
		}

		// --- single-late cap (e.g. > 60 min late ⇒ half day) ---------------
		if cfg.SingleLateMaxMins != nil && lateMins > *cfg.SingleLateMaxMins && workedMins >= cfg.HalfDayMinMinutes {
			status = "half_day"
			isPayable = true
			payableFraction = 0.5
		}

		// --- overtime rules -------------------------------------------------
		if !cfg.AllowOvertime {
			overtimeMins = 0
		} else if workedMins-cfg.ExpectedMinutes >= cfg.OvertimeThresholdMins {
			overtimeMins = workedMins - cfg.ExpectedMinutes
			if cfg.MaxOvertimeMinsPerDay != nil && overtimeMins > *cfg.MaxOvertimeMinsPerDay {
				overtimeMins = *cfg.MaxOvertimeMinsPerDay
			}
		}
	} else if date.Before(hireDate) || (exitDate != nil && date.After(*exitDate)) {
		// --- outside employment window: force unpaid absent ----------------
		// Never pay before the hire date or after the exit date, even if the
		// day would otherwise resolve to exempt / holiday / weekly_off.
		status = "absent"
		isPayable = false
		payableFraction = 0.0
	} else {
		// --- no punches: leave / holiday / weekly_off / exempt -------------
		var isLeavePaid bool
		if err := s.db.ReadDBTX().QueryRow(ctx, `
			SELECT lt.is_paid
			FROM leave_requests lr JOIN leave_types lt ON lt.leave_type_id = lr.leave_type_id
			WHERE lr.company_id = $1 AND lr.employee_id = $2 AND lr.status = 'approved'
			  AND $3::date BETWEEN lr.start_date AND lr.end_date
			LIMIT 1
		`, companyID, empID, date).Scan(&isLeavePaid); err == nil {
			status = "on_leave"
			isPayable = isLeavePaid
			if isLeavePaid {
				payableFraction = 1.0
			}
		} else {
			var holPaid bool
			if err := s.db.ReadDBTX().QueryRow(ctx, `
				SELECT is_paid FROM hr_holidays
				WHERE company_id = $1 AND holiday_date = $2
				  AND (work_location_id IS NULL OR work_location_id = $3)
				LIMIT 1
			`, companyID, date, locID).Scan(&holPaid); err == nil {
				status = "holiday"
				isPayable = holPaid
				if holPaid {
					payableFraction = 1.0
				}
			} else if slices.Contains(cfg.WeeklyOffDays, int16(date.Weekday())) {
				status = "weekly_off"
				isPayable = true
				payableFraction = 1.0
			} else if !cfg.AttendanceRequired {
				// Attendance-exempt (owner / director / exempt managers)
				status = "exempt"
				isPayable = true
				payableFraction = 1.0
				workedMins = cfg.ExpectedMinutes
			}
		}
	}

	metaBytes, _ := json.Marshal(map[string]any{
		"source":        "auto_resolve",
		"paired_events": paired,
		"anomalies":     anomalies,
		"policy_source": cfg.PolicySource,
	})

	var summaryID uuid.UUID
	err = s.db.DBTX().QueryRow(ctx, `
		INSERT INTO attendance_daily_summaries (
			company_id, employee_id, work_location_id, attendance_date, timezone, offset_minutes,
			status, worked_minutes, expected_minutes, overtime_minutes, late_minutes, early_exit_mins,
			is_payable, payable_fraction, is_finalized, metadata, generated_at
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16, now()
		)
		ON CONFLICT (company_id, employee_id, attendance_date) DO UPDATE SET
			status           = EXCLUDED.status,
			worked_minutes   = EXCLUDED.worked_minutes,
			expected_minutes = EXCLUDED.expected_minutes,
			overtime_minutes = EXCLUDED.overtime_minutes,
			late_minutes     = EXCLUDED.late_minutes,
			early_exit_mins  = EXCLUDED.early_exit_mins,
			is_payable       = EXCLUDED.is_payable,
			payable_fraction = EXCLUDED.payable_fraction,
			is_finalized     = attendance_daily_summaries.is_finalized OR EXCLUDED.is_finalized,
			metadata         = EXCLUDED.metadata,
			generated_at     = now()
		WHERE attendance_daily_summaries.is_payroll_locked = false
		RETURNING summary_id
	`, companyID, empID, locID, date, tz, offsetMins,
		status, workedMins, cfg.ExpectedMinutes, overtimeMins, lateMins, earlyExitMins,
		isPayable, payableFraction, finalize, metaBytes,
	).Scan(&summaryID)
	if err != nil {
		return nil, apperr.Internal(err)
	}

	return &DailySummary{
		SummaryID:       summaryID,
		EmployeeID:      empID,
		AttendanceDate:  date.Format("2006-01-02"),
		Timezone:        tz,
		Status:          status,
		WorkedMinutes:   workedMins,
		ExpectedMinutes: cfg.ExpectedMinutes,
		OvertimeMinutes: overtimeMins,
		LateMinutes:     lateMins,
		EarlyExitMins:   earlyExitMins,
		IsPayable:       isPayable,
		PayableFraction: payableFraction,
		IsFinalized:     finalize,
		Source:          "auto_resolve",
	}, nil
}

func (s *Service) ResolveCompanyPeriod(ctx context.Context, companyID int64, start, end time.Time, finalize bool) (int, error) {
	return s.ResolveCompanyPeriodForLocations(ctx, companyID, start, end, finalize, nil, true)
}

func (s *Service) ResolveCompanyPeriodScoped(ctx context.Context, actor auth.Actor, start, end time.Time, finalize bool) (int, error) {
	ids, all, err := auth.AllowedLocationIDs(ctx, s.db.ReadDBTX(), actor)
	if err != nil {
		return 0, apperr.Internal(err)
	}
	return s.ResolveCompanyPeriodForLocations(ctx, actor.CompanyID, start, end, finalize, ids, all)
}

func (s *Service) ResolveCompanyPeriodForLocations(ctx context.Context, companyID int64, start, end time.Time, finalize bool, allowedLocIDs []int64, all bool) (int, error) {
	if !all && len(allowedLocIDs) == 0 {
		return 0, nil
	}
	query := `SELECT employee_id FROM hr_employees WHERE company_id = $1 AND is_active = true`
	args := []any{companyID}
	if !all {
		query += ` AND work_location_id = ANY($2::bigint[])`
		args = append(args, allowedLocIDs)
	}
	rows, err := s.db.ReadDBTX().Query(ctx, query, args...)
	if err != nil {
		return 0, apperr.Internal(err)
	}
	var empIDs []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err == nil {
			empIDs = append(empIDs, id)
		}
	}
	rows.Close()

	count := 0
	for _, eid := range empIDs {
		for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
			if _, err := s.ResolveEmployeeDay(ctx, companyID, eid, d, finalize); err == nil {
				count++
			}
		}
	}
	return count, nil
}

// -----------------------------------------------------------------------------
// Period delete (destructive maintenance)
// -----------------------------------------------------------------------------

// DeletePeriod removes attendance events and unlocked daily summaries in
// the inclusive [fromStr, toStr] range (optionally scoped to one employee).
//
// Guardrails:
//   - Refuses if any payroll period lock overlaps the requested range.
//   - Refuses if any daily summary in the scope is payroll-locked.
//
// Both checks run inside the same transaction as the DELETE so the guard cannot
// race with a concurrent payroll close.
func (s *Service) DeletePeriod(
	ctx context.Context,
	actor auth.Actor,
	fromStr, toStr string,
	empID *uuid.UUID,
	meta RequestMeta,
) (int64, int64, error) {
	sd, err1 := time.Parse("2006-01-02", strings.TrimSpace(fromStr))
	ed, err2 := time.Parse("2006-01-02", strings.TrimSpace(toStr))
	if err1 != nil || err2 != nil || ed.Before(sd) {
		return 0, 0, ErrInvalidDates
	}

	var eventsDeleted, summariesDeleted int64
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		allowedIDs, allLocs, err := auth.AllowedLocationIDs(ctx, tx, actor)
		if err != nil {
			return apperr.Internal(err)
		}
		if empID != nil && *empID != uuid.Nil {
			var empLocID *int64
			err := tx.QueryRow(ctx, `
				SELECT work_location_id FROM hr_employees
				WHERE company_id = $1 AND employee_id = $2
			`, actor.CompanyID, *empID).Scan(&empLocID)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrEmployeeNotFound
			}
			if err != nil {
				return apperr.Internal(err)
			}
			if !allLocs && (empLocID == nil || !slices.Contains(allowedIDs, *empLocID)) {
				return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this employee's location")
			}
		} else if !allLocs && len(allowedIDs) == 0 {
			return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no accessible locations")
		}

		// 1. Block if any payroll run has locked this period.
		var periodLocked bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM payroll_period_locks
				WHERE company_id = $1 AND period_start <= $3::date AND period_end >= $2::date
			)
		`, actor.CompanyID, sd, ed).Scan(&periodLocked); err != nil {
			return apperr.Internal(err)
		}
		if periodLocked {
			return ErrPayrollLocked
		}

		// 2. Block if any daily summary in scope is payroll-locked.
		lockArgs := []any{actor.CompanyID, sd, ed}
		scopeFilter := ""
		nextIdx := 4
		if empID != nil && *empID != uuid.Nil {
			scopeFilter += fmt.Sprintf(" AND employee_id = $%d", nextIdx)
			lockArgs = append(lockArgs, *empID)
			nextIdx++
		}
		if !allLocs {
			scopeFilter += fmt.Sprintf(" AND employee_id IN (SELECT employee_id FROM hr_employees WHERE company_id = $1 AND work_location_id = ANY($%d::bigint[]))", nextIdx)
			lockArgs = append(lockArgs, allowedIDs)
		}

		var anyLocked bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM attendance_daily_summaries
				WHERE company_id = $1
				  AND attendance_date BETWEEN $2::date AND $3::date
				  AND is_payroll_locked = true`+scopeFilter+`
			)
		`, lockArgs...).Scan(&anyLocked); err != nil {
			return apperr.Internal(err)
		}
		if anyLocked {
			return ErrPayrollLocked
		}

		// 3. Delete events first (summaries reference event IDs in metadata,
		//    but metadata is opaque JSON — order is not FK-constrained).
		tagEv, err := tx.Exec(ctx, `
			DELETE FROM attendance_events
			WHERE company_id = $1 AND event_date_local BETWEEN $2::date AND $3::date`+scopeFilter, lockArgs...)
		if err != nil {
			return apperr.Internal(err)
		}
		eventsDeleted = tagEv.RowsAffected()

		// 4. Delete unlocked summaries.
		tagSum, err := tx.Exec(ctx, `
			DELETE FROM attendance_daily_summaries
			WHERE company_id = $1 AND attendance_date BETWEEN $2::date AND $3::date AND is_payroll_locked = false`+scopeFilter, lockArgs...)
		if err != nil {
			return apperr.Internal(err)
		}
		summariesDeleted = tagSum.RowsAffected()

		if s.audit != nil {
			if err := s.audit.Log(ctx, tx, audit.Entry{
				Action:     "hr.attendance.delete_period",
				EntityType: "attendance_daily_summary",
				EntityID:   fmt.Sprintf("%s..%s", fromStr, toStr),
				CompanyID:  &actor.CompanyID,
				Actor:      actor,
				After: audit.JSONOf(map[string]any{
					"from":              fromStr,
					"to":                toStr,
					"employee_id":       empID,
					"events_deleted":    eventsDeleted,
					"summaries_deleted": summariesDeleted,
				}),
				DeviceID:  actor.DeviceID,
				IPAddress: meta.IPAddress,
				UserAgent: meta.UserAgent,
			}); err != nil {
				return apperr.Internal(err)
			}
		}
		return nil
	})
	return eventsDeleted, summariesDeleted, err
}

// -----------------------------------------------------------------------------
// Audit helpers
// -----------------------------------------------------------------------------

func (s *Service) AuditResolvePeriod(ctx context.Context, actor auth.Actor, start, end string, finalize bool, count int, meta RequestMeta) {
	if s.audit == nil {
		return
	}
	_ = s.audit.LogStandalone(ctx, audit.Entry{
		Action:     "hr.attendance.resolve_period",
		EntityType: "attendance_daily_summary",
		EntityID:   fmt.Sprintf("%s..%s", start, end),
		CompanyID:  &actor.CompanyID,
		Actor:      actor,
		After:      audit.JSONOf(map[string]any{"start_date": start, "end_date": end, "finalize": finalize, "resolved": count}),
		DeviceID:   actor.DeviceID,
		IPAddress:  meta.IPAddress,
		UserAgent:  meta.UserAgent,
	})
}

func (s *Service) AuditManualCorrection(ctx context.Context, actor auth.Actor, req ManualCorrectionRequest, res *ingest.PunchResult, meta RequestMeta) {
	if s.audit == nil {
		return
	}
	_ = s.audit.LogStandalone(ctx, audit.Entry{
		Action:     "hr.attendance.correction",
		EntityType: "attendance_event",
		EntityID:   res.EventID.String(),
		CompanyID:  &actor.CompanyID,
		Actor:      actor,
		After:      audit.JSONOf(map[string]any{"employee_id": req.EmployeeID, "event_type": req.EventType, "event_time": req.EventTime, "reason": req.Reason}),
		DeviceID:   actor.DeviceID,
		IPAddress:  meta.IPAddress,
		UserAgent:  meta.UserAgent,
	})
}
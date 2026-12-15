package khatabook

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/apperr"
	"github.com/bhavikachhabra/mbison-hr-api/internal/audit"
	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type Service struct {
	db    *db.Client
	audit *audit.Service
}

func NewService(dbClient *db.Client, auditSvc *audit.Service) *Service {
	return &Service{db: dbClient, audit: auditSvc}
}

func (s *Service) ListOverview(ctx context.Context, companyID int64, search string) (map[string]any, error) {
	where := "e.company_id = $1 AND e.is_active = true"
	args := []any{companyID}
	if q := strings.TrimSpace(search); q != "" {
		where += " AND (e.full_name ILIKE $2 OR e.employee_code ILIKE $2)"
		args = append(args, "%"+q+"%")
	}

	rows, err := s.db.ReadDBTX().Query(ctx, `
		SELECT e.employee_id, e.employee_code, e.full_name, ou.name,
		       COALESCE(SUM(CASE WHEN k.entry_type = 'you_gave' THEN k.amount ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN k.entry_type = 'you_got'  THEN k.amount ELSE 0 END), 0),
		       COUNT(k.entry_id),
		       MAX(to_char(k.entry_date, 'YYYY-MM-DD')),
		       COALESCE(a.interest_enabled, false),
		       COALESCE(a.interest_rate_pct, 0),
		       COALESCE(a.interest_period, 'monthly')
		FROM hr_employees e
		LEFT JOIN hr_org_units ou ON ou.org_unit_id = e.department_id
		LEFT JOIN hr_employee_khatabook_entries k ON k.company_id = e.company_id AND k.employee_id = e.employee_id
		LEFT JOIN hr_employee_khatabook_accounts a ON a.company_id = e.company_id AND a.employee_id = e.employee_id
		WHERE `+where+`
		GROUP BY e.employee_id, e.employee_code, e.full_name, ou.name, a.interest_enabled, a.interest_rate_pct, a.interest_period
		ORDER BY ABS(COALESCE(SUM(CASE WHEN k.entry_type = 'you_gave' THEN k.amount ELSE -k.amount END), 0)) DESC, e.full_name ASC
	`, args...)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	defer rows.Close()

	items := []AccountSummaryRow{}
	var totalReceivable, totalPayable float64
	for rows.Next() {
		var r AccountSummaryRow
		if err := rows.Scan(
			&r.EmployeeID, &r.EmployeeCode, &r.FullName, &r.DepartmentName,
			&r.YouGaveTotal, &r.YouGotTotal, &r.EntryCount, &r.LastEntryDate,
			&r.InterestEnabled, &r.InterestRatePct, &r.InterestPeriod,
		); err != nil {
			return nil, apperr.Internal(err)
		}
		r.NetBalance = math.Round((r.YouGaveTotal-r.YouGotTotal)*100) / 100
		if r.NetBalance > 0 {
			totalReceivable += r.NetBalance
		} else if r.NetBalance < 0 {
			totalPayable += math.Abs(r.NetBalance)
		}
		items = append(items, r)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Internal(err)
	}

	return map[string]any{
		"total_receivable": math.Round(totalReceivable*100) / 100,
		"total_payable":    math.Round(totalPayable*100) / 100,
		"net_balance":      math.Round((totalReceivable-totalPayable)*100) / 100,
		"items":            items,
	}, nil
}

func (s *Service) GetEmployeeLedger(ctx context.Context, companyID int64, employeeID uuid.UUID) (*EmployeeLedger, error) {
	q := s.db.ReadDBTX()
	var emp AccountSummaryRow
	err := q.QueryRow(ctx, `
		SELECT e.employee_id, e.employee_code, e.full_name, ou.name
		FROM hr_employees e
		LEFT JOIN hr_org_units ou ON ou.org_unit_id = e.department_id
		WHERE e.company_id = $1 AND e.employee_id = $2
	`, companyID, employeeID).Scan(&emp.EmployeeID, &emp.EmployeeCode, &emp.FullName, &emp.DepartmentName)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.NotFound("EMPLOYEE_NOT_FOUND", "employee not found")
	}
	if err != nil {
		return nil, apperr.Internal(err)
	}

	settings := AccountSettings{
		EmployeeID:     employeeID,
		InterestPeriod: "monthly",
	}
	err = q.QueryRow(ctx, `
		SELECT interest_enabled, interest_rate_pct, interest_period,
		       to_char(interest_last_calc_at, 'YYYY-MM-DD'), notes
		FROM hr_employee_khatabook_accounts
		WHERE company_id = $1 AND employee_id = $2
	`, companyID, employeeID).Scan(
		&settings.InterestEnabled, &settings.InterestRatePct, &settings.InterestPeriod,
		&settings.InterestLastCalcAt, &settings.Notes,
	)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.Internal(err)
	}

	rows, err := q.Query(ctx, `
		SELECT entry_id, company_id, employee_id, entry_type, category, amount,
		       to_char(entry_date, 'YYYY-MM-DD'), payment_mode, reference_no, notes, created_at, updated_at
		FROM hr_employee_khatabook_entries
		WHERE company_id = $1 AND employee_id = $2
		ORDER BY entry_date ASC, created_at ASC
	`, companyID, employeeID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	defer rows.Close()

	entries := []EntryRow{}
	var running, gaveTotal, gotTotal float64
	var firstDate *string
	for rows.Next() {
		var e EntryRow
		if err := rows.Scan(
			&e.EntryID, &e.CompanyID, &e.EmployeeID, &e.EntryType, &e.Category, &e.Amount,
			&e.EntryDate, &e.PaymentMode, &e.ReferenceNo, &e.Notes, &e.CreatedAt, &e.UpdatedAt,
		); err != nil {
			return nil, apperr.Internal(err)
		}
		if firstDate == nil {
			d := e.EntryDate
			firstDate = &d
		}
		if e.EntryType == "you_gave" {
			gaveTotal += e.Amount
			running += e.Amount
		} else {
			gotTotal += e.Amount
			running -= e.Amount
		}
		e.RunningBalance = math.Round(running*100) / 100
		d := e.EntryDate
		emp.LastEntryDate = &d
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Internal(err)
	}

	// Reverse for newest-first display while keeping chronological RunningBalance
	for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
		entries[i], entries[j] = entries[j], entries[i]
	}

	emp.YouGaveTotal = math.Round(gaveTotal*100) / 100
	emp.YouGotTotal = math.Round(gotTotal*100) / 100
	emp.NetBalance = math.Round((gaveTotal-gotTotal)*100) / 100
	emp.EntryCount = int64(len(entries))
	emp.InterestEnabled = settings.InterestEnabled
	emp.InterestRatePct = settings.InterestRatePct
	emp.InterestPeriod = settings.InterestPeriod

	estInterest, estDays := estimateInterest(emp.NetBalance, settings, firstDate, time.Now().UTC().Format("2006-01-02"))

	var latestGross *float64
	var g float64
	if err := q.QueryRow(ctx, `
		SELECT monthly_gross FROM hr_employee_salaries
		WHERE company_id = $1 AND employee_id = $2
		ORDER BY effective_from DESC LIMIT 1
	`, companyID, employeeID).Scan(&g); err == nil {
		latestGross = &g
	}

	return &EmployeeLedger{
		Employee:           emp,
		Settings:           settings,
		EstimatedInterest:  estInterest,
		EstimatedDays:      estDays,
		LatestMonthlyGross: latestGross,
		Entries:            entries,
	}, nil
}

func estimateInterest(principal float64, settings AccountSettings, firstDate *string, asOf string) (float64, int) {
	if !settings.InterestEnabled || settings.InterestRatePct <= 0 || principal <= 0 {
		return 0, 0
	}
	startStr := ""
	if settings.InterestLastCalcAt != nil && *settings.InterestLastCalcAt != "" {
		startStr = *settings.InterestLastCalcAt
	} else if firstDate != nil {
		startStr = *firstDate
	}
	if startStr == "" {
		return 0, 0
	}
	startT, err1 := time.Parse("2006-01-02", startStr)
	endT, err2 := time.Parse("2006-01-02", asOf)
	if err1 != nil || err2 != nil || !endT.After(startT) {
		return 0, 0
	}
	days := int(endT.Sub(startT).Hours() / 24)
	if days <= 0 {
		return 0, 0
	}
	var interest float64
	if settings.InterestPeriod == "yearly" {
		interest = principal * (settings.InterestRatePct / 100.0) * (float64(days) / 365.0)
	} else {
		interest = principal * (settings.InterestRatePct / 100.0) * (float64(days) / 30.0)
	}
	return math.Round(interest*100) / 100, days
}

func (s *Service) UpsertSettings(ctx context.Context, companyID int64, employeeID uuid.UUID, req UpsertSettingsRequest, actor auth.Actor, ip, ua string) (*AccountSettings, error) {
	if req.InterestRatePct < 0 {
		return nil, apperr.Validation("INVALID_RATE", "interest_rate_pct cannot be negative")
	}
	period := strings.TrimSpace(req.InterestPeriod)
	if period != "yearly" {
		period = "monthly"
	}

	var out AccountSettings
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM hr_employees WHERE company_id = $1 AND employee_id = $2)`, companyID, employeeID).Scan(&exists); err != nil {
			return apperr.Internal(err)
		}
		if !exists {
			return apperr.NotFound("EMPLOYEE_NOT_FOUND", "employee not found")
		}

		err := tx.QueryRow(ctx, `
			INSERT INTO hr_employee_khatabook_accounts (
				company_id, employee_id, interest_enabled, interest_rate_pct, interest_period, interest_last_calc_at, notes
			) VALUES ($1,$2,$3,$4,$5,$6::date,$7)
			ON CONFLICT (company_id, employee_id) DO UPDATE SET
				interest_enabled      = EXCLUDED.interest_enabled,
				interest_rate_pct     = EXCLUDED.interest_rate_pct,
				interest_period       = EXCLUDED.interest_period,
				interest_last_calc_at = COALESCE(EXCLUDED.interest_last_calc_at, hr_employee_khatabook_accounts.interest_last_calc_at),
				notes                 = EXCLUDED.notes,
				updated_at            = now()
			RETURNING employee_id, interest_enabled, interest_rate_pct, interest_period, to_char(interest_last_calc_at, 'YYYY-MM-DD'), notes
		`, companyID, employeeID, req.InterestEnabled, req.InterestRatePct, period, req.InterestLastCalcAt, req.Notes).Scan(
			&out.EmployeeID, &out.InterestEnabled, &out.InterestRatePct, &out.InterestPeriod, &out.InterestLastCalcAt, &out.Notes,
		)
		if err != nil {
			return apperr.Internal(err)
		}
		if s.audit != nil {
			_ = s.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.khatabook.settings", EntityType: "hr_khatabook_account", EntityID: employeeID.String(),
				CompanyID: &companyID, Actor: actor, After: audit.JSONOf(out), IPAddress: ip, UserAgent: ua,
			})
		}
		return nil
	})
	return &out, err
}

func (s *Service) CreateEntry(ctx context.Context, companyID int64, employeeID uuid.UUID, req CreateEntryRequest, actor auth.Actor, ip, ua string) (*EntryRow, error) {
	if req.EntryType != "you_gave" && req.EntryType != "you_got" {
		return nil, apperr.Validation("INVALID_ENTRY_TYPE", "entry_type must be you_gave or you_got")
	}
	if req.Amount <= 0 {
		return nil, apperr.Validation("INVALID_AMOUNT", "amount must be > 0")
	}
	cat := strings.TrimSpace(req.Category)
	if cat == "" {
		if req.EntryType == "you_gave" {
			cat = "advance"
		} else {
			cat = "repayment"
		}
	}
	dt := strings.TrimSpace(req.EntryDate)
	if dt == "" {
		dt = time.Now().UTC().Format("2006-01-02")
	}
	mode := strings.TrimSpace(req.PaymentMode)
	if mode == "" {
		mode = "cash"
	}

	var out EntryRow
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM hr_employees WHERE company_id = $1 AND employee_id = $2)`, companyID, employeeID).Scan(&exists); err != nil {
			return apperr.Internal(err)
		}
		if !exists {
			return apperr.NotFound("EMPLOYEE_NOT_FOUND", "employee not found")
		}

		err := tx.QueryRow(ctx, `
			INSERT INTO hr_employee_khatabook_entries (
				company_id, employee_id, entry_type, category, amount, entry_date, payment_mode, reference_no, notes, created_by
			) VALUES ($1,$2,$3,$4,$5,$6::date,$7,$8,$9,$10)
			RETURNING entry_id, company_id, employee_id, entry_type, category, amount,
			          to_char(entry_date, 'YYYY-MM-DD'), payment_mode, reference_no, notes, created_at, updated_at
		`, companyID, employeeID, req.EntryType, cat, req.Amount, dt, mode, req.ReferenceNo, req.Notes, actor.UserID).Scan(
			&out.EntryID, &out.CompanyID, &out.EmployeeID, &out.EntryType, &out.Category, &out.Amount,
			&out.EntryDate, &out.PaymentMode, &out.ReferenceNo, &out.Notes, &out.CreatedAt, &out.UpdatedAt,
		)
		if err != nil {
			return apperr.Internal(err)
		}
		if s.audit != nil {
			_ = s.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.khatabook.entry_create", EntityType: "hr_khatabook_entry", EntityID: out.EntryID.String(),
				CompanyID: &companyID, Actor: actor, After: audit.JSONOf(out), IPAddress: ip, UserAgent: ua,
			})
		}
		return nil
	})
	return &out, err
}

func (s *Service) UpdateEntry(ctx context.Context, companyID int64, entryID uuid.UUID, req UpdateEntryRequest, actor auth.Actor, ip, ua string) (*EntryRow, error) {
	if req.EntryType != nil && *req.EntryType != "you_gave" && *req.EntryType != "you_got" {
		return nil, apperr.Validation("INVALID_ENTRY_TYPE", "entry_type must be you_gave or you_got")
	}
	if req.Amount != nil && *req.Amount <= 0 {
		return nil, apperr.Validation("INVALID_AMOUNT", "amount must be > 0")
	}

	var out EntryRow
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		var before EntryRow
		err := tx.QueryRow(ctx, `
			SELECT entry_id, company_id, employee_id, entry_type, category, amount,
			       to_char(entry_date, 'YYYY-MM-DD'), payment_mode, reference_no, notes, created_at, updated_at
			FROM hr_employee_khatabook_entries WHERE company_id = $1 AND entry_id = $2 FOR UPDATE
		`, companyID, entryID).Scan(
			&before.EntryID, &before.CompanyID, &before.EmployeeID, &before.EntryType, &before.Category, &before.Amount,
			&before.EntryDate, &before.PaymentMode, &before.ReferenceNo, &before.Notes, &before.CreatedAt, &before.UpdatedAt,
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("ENTRY_NOT_FOUND", "khatabook entry not found")
		}
		if err != nil {
			return apperr.Internal(err)
		}

		err = tx.QueryRow(ctx, `
			UPDATE hr_employee_khatabook_entries SET
				entry_type   = COALESCE($3, entry_type),
				category     = COALESCE($4, category),
				amount       = COALESCE($5, amount),
				entry_date   = COALESCE($6::date, entry_date),
				payment_mode = COALESCE($7, payment_mode),
				reference_no = COALESCE($8, reference_no),
				notes        = COALESCE($9, notes),
				updated_at   = now()
			WHERE company_id = $1 AND entry_id = $2
			RETURNING entry_id, company_id, employee_id, entry_type, category, amount,
			          to_char(entry_date, 'YYYY-MM-DD'), payment_mode, reference_no, notes, created_at, updated_at
		`, companyID, entryID, req.EntryType, req.Category, req.Amount, req.EntryDate, req.PaymentMode, req.ReferenceNo, req.Notes).Scan(
			&out.EntryID, &out.CompanyID, &out.EmployeeID, &out.EntryType, &out.Category, &out.Amount,
			&out.EntryDate, &out.PaymentMode, &out.ReferenceNo, &out.Notes, &out.CreatedAt, &out.UpdatedAt,
		)
		if err != nil {
			return apperr.Internal(err)
		}
		if s.audit != nil {
			_ = s.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.khatabook.entry_update", EntityType: "hr_khatabook_entry", EntityID: entryID.String(),
				CompanyID: &companyID, Actor: actor, Before: audit.JSONOf(before), After: audit.JSONOf(out), IPAddress: ip, UserAgent: ua,
			})
		}
		return nil
	})
	return &out, err
}

func (s *Service) DeleteEntry(ctx context.Context, companyID int64, entryID uuid.UUID, actor auth.Actor, ip, ua string) error {
	return s.db.WithTx(ctx, func(tx pgx.Tx) error {
		var before EntryRow
		err := tx.QueryRow(ctx, `
			DELETE FROM hr_employee_khatabook_entries
			WHERE company_id = $1 AND entry_id = $2
			RETURNING entry_id, company_id, employee_id, entry_type, category, amount,
			          to_char(entry_date, 'YYYY-MM-DD'), payment_mode, reference_no, notes, created_at, updated_at
		`, companyID, entryID).Scan(
			&before.EntryID, &before.CompanyID, &before.EmployeeID, &before.EntryType, &before.Category, &before.Amount,
			&before.EntryDate, &before.PaymentMode, &before.ReferenceNo, &before.Notes, &before.CreatedAt, &before.UpdatedAt,
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("ENTRY_NOT_FOUND", "khatabook entry not found")
		}
		if err != nil {
			return apperr.Internal(err)
		}
		if s.audit != nil {
			_ = s.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.khatabook.entry_delete", EntityType: "hr_khatabook_entry", EntityID: entryID.String(),
				CompanyID: &companyID, Actor: actor, Before: audit.JSONOf(before), IPAddress: ip, UserAgent: ua,
			})
		}
		return nil
	})
}

func (s *Service) PostInterest(ctx context.Context, companyID int64, employeeID uuid.UUID, req PostInterestRequest, actor auth.Actor, ip, ua string) (*EntryRow, error) {
	ledger, err := s.GetEmployeeLedger(ctx, companyID, employeeID)
	if err != nil {
		return nil, err
	}
	asOf := strings.TrimSpace(req.AsOfDate)
	if asOf == "" {
		asOf = time.Now().UTC().Format("2006-01-02")
	}

	amt := ledger.EstimatedInterest
	if req.Amount != nil {
		amt = *req.Amount
	}
	if amt <= 0 {
		return nil, apperr.Validation("NO_INTEREST", "no positive interest amount to post")
	}

	note := fmt.Sprintf("Interest (%g%% %s) up to %s", ledger.Settings.InterestRatePct, ledger.Settings.InterestPeriod, asOf)
	if req.Notes != nil && strings.TrimSpace(*req.Notes) != "" {
		note = strings.TrimSpace(*req.Notes)
	}

	var out *EntryRow
	err = s.db.WithTx(ctx, func(tx pgx.Tx) error {
		var row EntryRow
		if err := tx.QueryRow(ctx, `
			INSERT INTO hr_employee_khatabook_entries (
				company_id, employee_id, entry_type, category, amount, entry_date, payment_mode, notes, created_by
			) VALUES ($1,$2,'you_gave','interest',$3,$4::date,'adjustment',$5,$6)
			RETURNING entry_id, company_id, employee_id, entry_type, category, amount,
			          to_char(entry_date, 'YYYY-MM-DD'), payment_mode, reference_no, notes, created_at, updated_at
		`, companyID, employeeID, amt, asOf, note, actor.UserID).Scan(
			&row.EntryID, &row.CompanyID, &row.EmployeeID, &row.EntryType, &row.Category, &row.Amount,
			&row.EntryDate, &row.PaymentMode, &row.ReferenceNo, &row.Notes, &row.CreatedAt, &row.UpdatedAt,
		); err != nil {
			return apperr.Internal(err)
		}

		_, _ = tx.Exec(ctx, `
			INSERT INTO hr_employee_khatabook_accounts (company_id, employee_id, interest_enabled, interest_rate_pct, interest_period, interest_last_calc_at)
			VALUES ($1,$2,$3,$4,$5,$6::date)
			ON CONFLICT (company_id, employee_id) DO UPDATE SET interest_last_calc_at = $6::date, updated_at = now()
		`, companyID, employeeID, ledger.Settings.InterestEnabled, ledger.Settings.InterestRatePct, ledger.Settings.InterestPeriod, asOf)

		out = &row
		return nil
	})
	return out, err
}
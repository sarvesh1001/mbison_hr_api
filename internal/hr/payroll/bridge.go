package payroll

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/attendance/resolution"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type AttendanceSummary struct {
	TotalDays            float64
	PayableDays          float64
	TotalWorkedMinutes   int
	TotalOvertimeMinutes int
	TotalLateMinutes     int
	TotalLossMinutes     int
}

type AttendanceBridge interface {
	FinalizeAndSummarize(ctx context.Context, companyID int64, empID uuid.UUID, start, end time.Time) (*AttendanceSummary, error)
	LockCompanyPeriodInTx(ctx context.Context, tx pgx.Tx, companyID int64, start, end time.Time) error
	LockLocationPeriodInTx(ctx context.Context, tx pgx.Tx, companyID int64, workLocationID int64, start, end time.Time) error
}

type DefaultAttendanceBridge struct {
	db         *db.Client
	resolution *resolution.Service
}

func NewAttendanceBridge(dbClient *db.Client, res *resolution.Service) *DefaultAttendanceBridge {
	return &DefaultAttendanceBridge{db: dbClient, resolution: res}
}

func (b *DefaultAttendanceBridge) FinalizeAndSummarize(
	ctx context.Context,
	companyID int64,
	empID uuid.UUID,
	start, end time.Time,
) (*AttendanceSummary, error) {
	// 1 batch query for the entire period instead of 31 per-day round-trips.
	finalizedMap := make(map[string]bool, 31)
	rows, err := b.db.ReadDBTX().Query(ctx, `
		SELECT attendance_date, is_finalized
		FROM attendance_daily_summaries
		WHERE company_id = $1 AND employee_id = $2
		  AND attendance_date BETWEEN $3 AND $4
	`, companyID, empID, start, end)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var dt time.Time
		var fin bool
		if rows.Scan(&dt, &fin) == nil {
			finalizedMap[dt.Format("2006-01-02")] = fin
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		if !finalizedMap[d.Format("2006-01-02")] {
			_, _ = b.resolution.ResolveEmployeeDay(ctx, companyID, empID, d, true)
		}
	}

	totalDays := float64(int(end.Sub(start).Hours()/24) + 1)
	sum := &AttendanceSummary{TotalDays: totalDays}

	err = b.db.ReadDBTX().QueryRow(ctx, `
		SELECT
			COALESCE(SUM(payable_fraction), 0),
			COALESCE(SUM(worked_minutes), 0),
			COALESCE(SUM(overtime_minutes), 0),
			COALESCE(SUM(late_minutes), 0),
			COALESCE(SUM(GREATEST(0, expected_minutes - worked_minutes)), 0)
		FROM attendance_daily_summaries
		WHERE company_id = $1 AND employee_id = $2
		  AND attendance_date BETWEEN $3 AND $4
	`, companyID, empID, start, end).Scan(
		&sum.PayableDays, &sum.TotalWorkedMinutes, &sum.TotalOvertimeMinutes, &sum.TotalLateMinutes, &sum.TotalLossMinutes,
	)
	if err != nil {
		return nil, err
	}
	return sum, nil
}

func (b *DefaultAttendanceBridge) LockCompanyPeriodInTx(
	ctx context.Context,
	tx pgx.Tx,
	companyID int64,
	start, end time.Time,
) error {
	_, err := tx.Exec(ctx, `
		UPDATE attendance_daily_summaries
		SET is_finalized = true, is_payroll_locked = true
		WHERE company_id = $1 AND attendance_date BETWEEN $2 AND $3
	`, companyID, start, end)
	return err
}

func (b *DefaultAttendanceBridge) LockLocationPeriodInTx(
	ctx context.Context,
	tx pgx.Tx,
	companyID int64,
	workLocationID int64,
	start, end time.Time,
) error {
	_, err := tx.Exec(ctx, `
		UPDATE attendance_daily_summaries ads
		SET is_finalized = true, is_payroll_locked = true
		FROM hr_employees e
		WHERE ads.company_id = $1
		  AND ads.attendance_date BETWEEN $3 AND $4
		  AND e.company_id = ads.company_id
		  AND e.employee_id = ads.employee_id
		  AND e.work_location_id = $2
	`, companyID, workLocationID, start, end)
	return err
}
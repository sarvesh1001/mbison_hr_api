// internal/hr/reports/service.go
package reports

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/bhavikachhabra/mbison-hr-api/internal/apperr"
	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type Service struct {
	db   *db.Client
	repo *Repository
}

func NewService(dbClient *db.Client) *Service {
	return &Service{db: dbClient, repo: NewRepository()}
}

func (s *Service) GetTodayDashboard(ctx context.Context, actor auth.Actor, dateStr string) (*TodayDashboard, error) {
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
	res, err := s.repo.GetTodayDashboard(ctx, s.db.ReadDBTX(), actor.CompanyID, dt, ids, all)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return res, nil
}

func (s *Service) GetDailyMIS(ctx context.Context, actor auth.Actor, f DailyFilter) ([]DailyMISRow, error) {
	if strings.TrimSpace(f.Date) == "" {
		f.Date = time.Now().UTC().Format("2006-01-02")
	}
	dt, err := time.Parse("2006-01-02", f.Date)
	if err != nil {
		return nil, ErrInvalidDate
	}
	ids, all, err := auth.AllowedLocationIDs(ctx, s.db.ReadDBTX(), actor)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if !all && len(ids) == 0 {
		return []DailyMISRow{}, nil
	}
	items, err := s.repo.GetDailyMIS(ctx, s.db.ReadDBTX(), actor.CompanyID, dt, f, ids, all)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

func (s *Service) GetMonthlyMuster(ctx context.Context, actor auth.Actor, f MusterFilter) (*MonthlyMusterResponse, error) {
	start, end, days, monthStr, err := parseMonthRange(f.Month)
	if err != nil {
		return nil, err
	}
	ids, all, err := auth.AllowedLocationIDs(ctx, s.db.ReadDBTX(), actor)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if !all && len(ids) == 0 {
		return &MonthlyMusterResponse{
			Month:       monthStr,
			DaysInMonth: days,
			Rows:        []MusterRow{},
		}, nil
	}
	rows, err := s.repo.GetMonthlyMuster(ctx, s.db.ReadDBTX(), actor.CompanyID, start, end, days, f, ids, all)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return &MonthlyMusterResponse{
		Month:       monthStr,
		DaysInMonth: days,
		Rows:        rows,
	}, nil
}

func (s *Service) GetEmployeePersonReport(ctx context.Context, actor auth.Actor, empID uuid.UUID, monthStr string) (*EmployeePersonReport, error) {
	hasHRPerm := actor.Mask.HasAny(auth.PermHREmployeeView | auth.PermAttendanceView | auth.PermPayrollRun | auth.PermPayrollApprove)
	own, err := s.repo.GetEmployeeIDByUser(ctx, s.db.ReadDBTX(), actor.CompanyID, actor.UserID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	isSelf := own != nil && *own == empID
	if !hasHRPerm && !isSelf {
		return nil, ErrForbiddenReport
	}
	if !isSelf {
		locID, err := s.repo.GetEmployeeLocationID(ctx, s.db.ReadDBTX(), actor.CompanyID, empID)
		if err != nil {
			return nil, err
		}
		if ok, err := auth.CanAccessLocation(ctx, s.db.ReadDBTX(), actor, locID); err != nil {
			return nil, apperr.Internal(err)
		} else if !ok {
			return nil, apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this employee's location")
		}
	}
	start, end, days, normMonth, err := parseMonthRange(monthStr)
	if err != nil {
		return nil, err
	}
	res, err := s.repo.GetEmployeePersonReport(ctx, s.db.ReadDBTX(), actor.CompanyID, empID, start, end, days, normMonth)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (s *Service) GetPayrollMIS(ctx context.Context, actor auth.Actor, runID uuid.UUID) (*PayrollMISReport, error) {
	ids, all, err := auth.AllowedLocationIDs(ctx, s.db.ReadDBTX(), actor)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return s.repo.GetPayrollMIS(ctx, s.db.ReadDBTX(), actor.CompanyID, runID, ids, all)
}

func parseMonthRange(monthStr string) (start, end time.Time, days int, norm string, err error) {
	norm = strings.TrimSpace(monthStr)
	if norm == "" {
		norm = time.Now().UTC().Format("2006-01")
	}
	t, pErr := time.Parse("2006-01", norm)
	if pErr != nil {
		return time.Time{}, time.Time{}, 0, "", ErrInvalidMonth
	}
	start = time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
	end = start.AddDate(0, 1, -1)
	days = end.Day()
	return start, end, days, norm, nil
}
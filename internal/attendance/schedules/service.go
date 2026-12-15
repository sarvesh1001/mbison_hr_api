package schedules

import (
	"context"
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
	repo  *Repository
	audit *audit.Service
}

func NewService(dbClient *db.Client, auditSvc *audit.Service) *Service {
	return &Service{db: dbClient, repo: NewRepository(), audit: auditSvc}
}

// -----------------------------------------------------------------------------
// Shifts
// -----------------------------------------------------------------------------

func (s *Service) ListShifts(ctx context.Context, companyID int64) ([]Shift, error) {
	items, err := s.repo.ListShifts(ctx, s.db.ReadDBTX(), companyID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

func (s *Service) CreateShift(ctx context.Context, actor auth.Actor, req CreateShiftRequest, meta RequestMeta) (*Shift, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" || req.StartTime == "" || req.EndTime == "" {
		return nil, ErrInvalidShift
	}
	if req.ExpectedMinutes <= 0 {
		req.ExpectedMinutes = 480
	}
	if len(req.WeeklyOffDays) == 0 {
		req.WeeklyOffDays = []int16{0}
	}
	if req.FullDayMinMinutes <= 0 {
		req.FullDayMinMinutes = 420
	}
	if req.HalfDayMinMinutes <= 0 {
		req.HalfDayMinMinutes = 240
	}
	if req.EarlyExitGraceMins <= 0 {
		req.EarlyExitGraceMins = 10
	}

	allowOT := true
	if req.AllowOvertime != nil {
		allowOT = *req.AllowOvertime
	}

	in := Shift{
		CompanyID:             actor.CompanyID,
		Name:                  name,
		StartTime:             req.StartTime,
		EndTime:               req.EndTime,
		IsOvernight:           req.IsOvernight,
		BreakMinutes:          req.BreakMinutes,
		ExpectedMinutes:       req.ExpectedMinutes,
		GraceLateMinutes:      req.GraceLateMinutes,
		EarlyExitGraceMins:    req.EarlyExitGraceMins,
		HalfDayMinMinutes:     req.HalfDayMinMinutes,
		FullDayMinMinutes:     req.FullDayMinMinutes,
		AllowOvertime:         allowOT,
		OvertimeThresholdMins: req.OvertimeThresholdMins,
		MaxOvertimeMinsPerDay: req.MaxOvertimeMinsPerDay,
		WeeklyOffDays:         req.WeeklyOffDays,
		IsDefault:             req.IsDefault,
	}

	var created *Shift
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		var err error
		created, err = s.repo.InsertShiftInTx(ctx, tx, in)
		if err != nil {
			return err
		}
		if s.audit != nil {
			_ = s.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.shift.create", EntityType: "hr_shift", EntityID: created.ShiftID.String(),
				CompanyID: &actor.CompanyID, Actor: actor, After: audit.JSONOf(created),
				DeviceID: actor.DeviceID, IPAddress: meta.IPAddress, UserAgent: meta.UserAgent,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

func (s *Service) UpdateShift(ctx context.Context, actor auth.Actor, shiftID uuid.UUID, req UpdateShiftRequest, meta RequestMeta) (*Shift, error) {
	var updated *Shift
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		before, err := s.repo.GetShift(ctx, tx, actor.CompanyID, shiftID)
		if err != nil {
			return err
		}
		next := *before
		if req.Name != nil {
			n := strings.TrimSpace(*req.Name)
			if n == "" {
				return ErrInvalidShift
			}
			next.Name = n
		}
		if req.StartTime != nil {
			next.StartTime = *req.StartTime
		}
		if req.EndTime != nil {
			next.EndTime = *req.EndTime
		}
		if req.IsOvernight != nil {
			next.IsOvernight = *req.IsOvernight
		}
		if req.BreakMinutes != nil {
			next.BreakMinutes = *req.BreakMinutes
		}
		if req.ExpectedMinutes != nil {
			next.ExpectedMinutes = *req.ExpectedMinutes
		}
		if req.GraceLateMinutes != nil {
			next.GraceLateMinutes = *req.GraceLateMinutes
		}
		if req.EarlyExitGraceMins != nil {
			next.EarlyExitGraceMins = *req.EarlyExitGraceMins
		}
		if req.HalfDayMinMinutes != nil {
			next.HalfDayMinMinutes = *req.HalfDayMinMinutes
		}
		if req.FullDayMinMinutes != nil {
			next.FullDayMinMinutes = *req.FullDayMinMinutes
		}
		if req.AllowOvertime != nil {
			next.AllowOvertime = *req.AllowOvertime
		}
		if req.OvertimeThresholdMins != nil {
			next.OvertimeThresholdMins = *req.OvertimeThresholdMins
		}
		if req.ClearMaxOvertime {
			next.MaxOvertimeMinsPerDay = nil
		} else if req.MaxOvertimeMinsPerDay != nil {
			v := *req.MaxOvertimeMinsPerDay
			next.MaxOvertimeMinsPerDay = &v
		}
		if req.WeeklyOffDays != nil && len(*req.WeeklyOffDays) > 0 {
			next.WeeklyOffDays = *req.WeeklyOffDays
		}
		if req.IsDefault != nil {
			next.IsDefault = *req.IsDefault
		}
		if req.IsActive != nil {
			next.IsActive = *req.IsActive
		}

		updated, err = s.repo.UpdateShiftInTx(ctx, tx, next)
		if err != nil {
			return err
		}
		if s.audit != nil {
			_ = s.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.shift.update", EntityType: "hr_shift", EntityID: updated.ShiftID.String(),
				CompanyID: &actor.CompanyID, Actor: actor, Before: audit.JSONOf(before), After: audit.JSONOf(updated),
				DeviceID: actor.DeviceID, IPAddress: meta.IPAddress, UserAgent: meta.UserAgent,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func (s *Service) AssignShift(ctx context.Context, actor auth.Actor, req AssignShiftRequest, meta RequestMeta) error {
	if req.EffectiveFrom == "" {
		req.EffectiveFrom = time.Now().UTC().Format("2006-01-02")
	}
	return s.db.WithTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO hr_employee_schedules (company_id, employee_id, shift_id, effective_from)
			VALUES ($1, $2, $3, $4::date)
		`, actor.CompanyID, req.EmployeeID, req.ShiftID, req.EffectiveFrom)
		if err != nil {
			return apperr.Validation("ASSIGN_SHIFT_FAILED", err.Error())
		}
		if s.audit != nil {
			_ = s.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.schedule.assign", EntityType: "hr_employee_schedule", EntityID: req.EmployeeID.String(),
				CompanyID: &actor.CompanyID, Actor: actor, After: audit.JSONOf(req),
				DeviceID: actor.DeviceID, IPAddress: meta.IPAddress, UserAgent: meta.UserAgent,
			})
		}
		return nil
	})
}

// -----------------------------------------------------------------------------
// Holidays
// -----------------------------------------------------------------------------

func (s *Service) ListHolidays(ctx context.Context, companyID int64) ([]Holiday, error) {
	items, err := s.repo.ListHolidays(ctx, s.db.ReadDBTX(), companyID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

func (s *Service) AddHoliday(ctx context.Context, actor auth.Actor, h Holiday, meta RequestMeta) (*Holiday, error) {
	h.Name = strings.TrimSpace(h.Name)
	if h.HolidayDate == "" || h.Name == "" {
		return nil, ErrInvalidHoliday
	}
	h.CompanyID = actor.CompanyID

	var created *Holiday
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		var err error
		created, err = s.repo.InsertHolidayInTx(ctx, tx, h)
		if err != nil {
			return err
		}
		if s.audit != nil {
			_ = s.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.holiday.create", EntityType: "hr_holiday", EntityID: created.HolidayID.String(),
				CompanyID: &actor.CompanyID, Actor: actor, After: audit.JSONOf(created),
				DeviceID: actor.DeviceID, IPAddress: meta.IPAddress, UserAgent: meta.UserAgent,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

func (s *Service) DeleteHoliday(ctx context.Context, actor auth.Actor, holidayID uuid.UUID, meta RequestMeta) error {
	return s.db.WithTx(ctx, func(tx pgx.Tx) error {
		if err := s.repo.DeleteHolidayInTx(ctx, tx, actor.CompanyID, holidayID); err != nil {
			return err
		}
		if s.audit != nil {
			_ = s.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.holiday.delete", EntityType: "hr_holiday", EntityID: holidayID.String(),
				CompanyID: &actor.CompanyID, Actor: actor,
				DeviceID: actor.DeviceID, IPAddress: meta.IPAddress, UserAgent: meta.UserAgent,
			})
		}
		return nil
	})
}

// -----------------------------------------------------------------------------
// Attendance Policies
// -----------------------------------------------------------------------------

func (s *Service) ListPolicies(ctx context.Context, companyID int64) ([]AttendancePolicy, error) {
	items, err := s.repo.ListPolicies(ctx, s.db.ReadDBTX(), companyID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

func (s *Service) UpsertPolicy(ctx context.Context, actor auth.Actor, req UpsertAttendancePolicyRequest, meta RequestMeta) (*AttendancePolicy, error) {
	scope := strings.TrimSpace(req.ScopeType)
	switch scope {
	case ScopeCompany:
		req.DepartmentID, req.DesignationID, req.EmployeeID = nil, nil, nil
	case ScopeDepartment:
		if req.DepartmentID == nil || *req.DepartmentID == uuid.Nil {
			return nil, ErrInvalidPolicyScope
		}
		req.DesignationID, req.EmployeeID = nil, nil
	case ScopeDesignation:
		if req.DesignationID == nil || *req.DesignationID == uuid.Nil {
			return nil, ErrInvalidPolicyScope
		}
		req.DepartmentID, req.EmployeeID = nil, nil
	case ScopeEmployee:
		if req.EmployeeID == nil || *req.EmployeeID == uuid.Nil {
			return nil, ErrInvalidPolicyScope
		}
		req.DepartmentID, req.DesignationID = nil, nil
	default:
		return nil, ErrInvalidPolicyScope
	}

	attReq := true
	if req.AttendanceRequired != nil {
		attReq = *req.AttendanceRequired
	}

	var saved *AttendancePolicy
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		if req.DepartmentID != nil {
			ok, err := s.repo.ValidateOrgUnit(ctx, tx, actor.CompanyID, *req.DepartmentID, "department")
			if err != nil {
				return apperr.Internal(err)
			}
			if !ok {
				return ErrInvalidPolicyScope
			}
		}
		if req.DesignationID != nil {
			ok, err := s.repo.ValidateOrgUnit(ctx, tx, actor.CompanyID, *req.DesignationID, "designation")
			if err != nil {
				return apperr.Internal(err)
			}
			if !ok {
				return ErrInvalidPolicyScope
			}
		}
		if req.EmployeeID != nil {
			ok, err := s.repo.ValidateEmployee(ctx, tx, actor.CompanyID, *req.EmployeeID)
			if err != nil {
				return apperr.Internal(err)
			}
			if !ok {
				return ErrInvalidPolicyScope
			}
		}
		if req.ShiftID != nil {
			ok, err := s.repo.ValidateShift(ctx, tx, actor.CompanyID, *req.ShiftID)
			if err != nil {
				return apperr.Internal(err)
			}
			if !ok {
				return ErrShiftNotFound
			}
		}

		var notes *string
		if req.Notes != nil {
			t := strings.TrimSpace(*req.Notes)
			if t != "" {
				notes = &t
			}
		}

		var err error
		saved, err = s.repo.UpsertPolicyInTx(ctx, tx, AttendancePolicy{
			CompanyID:             actor.CompanyID,
			ScopeType:             scope,
			DepartmentID:          req.DepartmentID,
			DesignationID:         req.DesignationID,
			EmployeeID:            req.EmployeeID,
			ShiftID:               req.ShiftID,
			AttendanceRequired:    attReq,
			AllowedLateMinutes:    req.AllowedLateMinutes,
			EarlyExitGraceMins:    req.EarlyExitGraceMins,
			AllowOvertime:         req.AllowOvertime,
			OvertimeThresholdMins: req.OvertimeThresholdMins,
			MaxOvertimeMinsPerDay: req.MaxOvertimeMinsPerDay,
			MinHalfDayMinutes:     req.MinHalfDayMinutes,
			MinFullDayMinutes:     req.MinFullDayMinutes,
			SingleLateMaxMins:     req.SingleLateMaxMins,
			WeeklyOffDays:         req.WeeklyOffDays,
			Notes:                 notes,
		})
		if err != nil {
			return apperr.Internal(err)
		}

		if s.audit != nil {
			_ = s.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.attendance_policy.upsert", EntityType: "hr_attendance_policy", EntityID: saved.PolicyID.String(),
				CompanyID: &actor.CompanyID, Actor: actor, After: audit.JSONOf(saved),
				DeviceID: actor.DeviceID, IPAddress: meta.IPAddress, UserAgent: meta.UserAgent,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return saved, nil
}

func (s *Service) DeletePolicy(ctx context.Context, actor auth.Actor, policyID uuid.UUID, meta RequestMeta) error {
	return s.db.WithTx(ctx, func(tx pgx.Tx) error {
		before, err := s.repo.DeactivatePolicyInTx(ctx, tx, actor.CompanyID, policyID)
		if err != nil {
			return err
		}
		if s.audit != nil {
			_ = s.audit.Log(ctx, tx, audit.Entry{
				Action: "hr.attendance_policy.delete", EntityType: "hr_attendance_policy", EntityID: policyID.String(),
				CompanyID: &actor.CompanyID, Actor: actor, Before: audit.JSONOf(before),
				DeviceID: actor.DeviceID, IPAddress: meta.IPAddress, UserAgent: meta.UserAgent,
			})
		}
		return nil
	})
}
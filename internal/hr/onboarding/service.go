package onboarding

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/apperr"
	"github.com/bhavikachhabra/mbison-hr-api/internal/audit"
	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
)

type Service struct {
	db         *db.Client
	repo       *Repository
	subChecker *auth.HRSubscriptionChecker
	audit      *audit.Service
}

func NewService(dbClient *db.Client, subChecker *auth.HRSubscriptionChecker, auditSvc *audit.Service) *Service {
	return &Service{
		db:         dbClient,
		repo:       NewRepository(),
		subChecker: subChecker,
		audit:      auditSvc,
	}
}

func (s *Service) GetMyAccess(ctx context.Context, a auth.Actor) (*AccessSummary, error) {
	q := s.db.ReadDBTX()
	out := &AccessSummary{Permissions: []string{}}

	status, planCode, found, err := s.repo.GetCompanyStatusAndPlan(ctx, q, a.CompanyID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if !found {
		return out, nil
	}
	out.HRActivated = true
	out.SubscriptionStatus = status
	out.PlanCode = planCode

	empID, err := s.repo.GetActiveEmployeeIDByUser(ctx, q, a.CompanyID, a.UserID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	out.EmployeeID = empID

	roleName, isActive, roleFound, err := s.repo.GetHRUserRole(ctx, q, a.CompanyID, a.UserID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if roleFound && isActive {
		out.HasHRProfile = true
		out.RoleName = roleName
		out.Permissions = auth.NamesFromMask(a.Mask)
	}
	return out, nil
}

func (s *Service) GetCompanyProfile(ctx context.Context, a auth.Actor) (*CompanyProfile, error) {
	p, err := s.repo.GetCompanyProfile(ctx, s.db.ReadDBTX(), a.CompanyID)
	if err != nil {
		return nil, err
	}
	return p, nil
}

func (s *Service) ActivateCompanyHR(ctx context.Context, a auth.Actor, req ActivateRequest, meta RequestMeta) (*AccessSummary, error) {
	req.PlanCode = strings.TrimSpace(req.PlanCode)
	if req.PlanCode == "" {
		req.PlanCode = "hr_pro"
	}
	req.Timezone = strings.TrimSpace(req.Timezone)
	if req.Timezone == "" {
		req.Timezone = "Asia/Kolkata"
	}
	if _, err := time.LoadLocation(req.Timezone); err != nil {
		return nil, ErrInvalidTimezone
	}
	req.DefaultSiteName = strings.TrimSpace(req.DefaultSiteName)
	if req.DefaultSiteName == "" {
		req.DefaultSiteName = "Head Office"
	}
	req.CompanyName = strings.TrimSpace(req.CompanyName)
	if req.CompanyName == "" {
		req.CompanyName = "Company"
	}
	req.CompanySlug = strings.TrimSpace(req.CompanySlug)
	if req.CompanySlug == "" {
		req.CompanySlug = fmt.Sprintf("company-%d", a.CompanyID)
	}

	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		exists, err := s.repo.CompanyExists(ctx, tx, a.CompanyID)
		if err != nil {
			return apperr.Internal(err)
		}
		if exists {
			return ErrAlreadyActivated
		}

		trialDays, err := s.repo.GetActivePlanTrialDays(ctx, tx, req.PlanCode)
		if err != nil {
			return err
		}

		now := time.Now().UTC()
		trialEnd := now.AddDate(0, 0, trialDays)

		if err := s.repo.InsertHRCompanyInTx(
			ctx, tx, a.CompanyID, a.CompanyUUID,
			req.CompanyName, req.CompanySlug, req.PlanCode, req.Timezone, trialEnd,
		); err != nil {
			return apperr.Internal(err)
		}

		subID, err := s.repo.InsertTrialSubscriptionInTx(ctx, tx, a.CompanyID, req.PlanCode, now, trialEnd)
		if err != nil {
			return apperr.Internal(err)
		}

		if _, err := tx.Exec(ctx, `
			UPDATE hr_companies
			SET current_subscription_id = $2,
			    subscription_status     = 'trialing',
			    current_period_start    = $3,
			    updated_at              = now()
			WHERE company_id = $1
		`, a.CompanyID, subID, now); err != nil {
			return apperr.Internal(err)
		}

		locID, err := s.repo.InsertDefaultLocationInTx(ctx, tx, a.CompanyID, req.DefaultSiteName, req.Timezone)
		if err != nil {
			return apperr.Internal(err)
		}

		ownerRoleID, err := s.repo.CreateRoleWithPermsInTx(ctx, tx, a.CompanyID, "hr_owner", 4, "Full HR & Payroll access", nil)
		if err != nil {
			return apperr.Internal(err)
		}
		if _, err := s.repo.CreateRoleWithPermsInTx(ctx, tx, a.CompanyID, "hr_manager", 2, "Manage employees, attendance & leave", []string{
			"hr.location.view", "hr.location.manage", "hr.org.manage",
			"hr.employee.view", "hr.employee.create", "hr.employee.update", "hr.employee.exit",
			"attendance.self.punch", "attendance.team.punch", "attendance.view", "attendance.correct",
			"attendance.import", "attendance.device.manage", "attendance.biometric.manage", "attendance.schedule.manage",
			"leave.self.apply", "leave.view", "leave.approve", "leave.policy.manage",
		}); err != nil {
			return apperr.Internal(err)
		}
		if _, err := s.repo.CreateRoleWithPermsInTx(ctx, tx, a.CompanyID, "supervisor", 1, "Team punch & leave view", []string{
			"hr.employee.view", "attendance.self.punch", "attendance.team.punch", "attendance.view",
			"leave.self.apply", "leave.view", "leave.approve",
		}); err != nil {
			return apperr.Internal(err)
		}
		if _, err := s.repo.CreateRoleWithPermsInTx(ctx, tx, a.CompanyID, "employee", 1, "Self-service employee", []string{
			"attendance.self.punch", "leave.self.apply", "payroll.view",
		}); err != nil {
			return apperr.Internal(err)
		}

		if err := s.repo.InsertHRUserInTx(ctx, tx, a.CompanyID, a.UserID, ownerRoleID, locID); err != nil {
			return apperr.Internal(err)
		}

		if s.audit != nil {
			if err := s.audit.Log(ctx, tx, audit.Entry{
				Action:     "hr.onboarding.activate",
				EntityType: "hr_company",
				EntityID:   fmt.Sprintf("%d", a.CompanyID),
				CompanyID:  &a.CompanyID,
				Actor:      a,
				After: audit.JSONOf(map[string]any{
					"company_id":   a.CompanyID,
					"name":         req.CompanyName,
					"plan_code":    req.PlanCode,
					"timezone":     req.Timezone,
					"default_site": req.DefaultSiteName,
				}),
				DeviceID:  a.DeviceID,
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

	if s.subChecker != nil {
		s.subChecker.Invalidate(a.CompanyID)
	}
	return s.GetMyAccess(ctx, a)
}

func (s *Service) UpdateCompanyProfile(ctx context.Context, a auth.Actor, req UpdateCompanyProfileRequest, meta RequestMeta) (*CompanyProfile, error) {
	var updated *CompanyProfile
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		before, err := s.repo.GetCompanyProfile(ctx, tx, a.CompanyID)
		if err != nil {
			return err
		}

		newName := before.Name
		if req.Name != nil {
			trimmed := strings.TrimSpace(*req.Name)
			if trimmed == "" {
				return ErrInvalidCompanyName
			}
			newName = trimmed
		}

		newTZ := before.Timezone
		if req.Timezone != nil {
			trimmed := strings.TrimSpace(*req.Timezone)
			if _, err := time.LoadLocation(trimmed); err != nil {
				return ErrInvalidTimezone
			}
			newTZ = trimmed
		}

		updated, err = s.repo.UpdateCompanyProfileInTx(ctx, tx, a.CompanyID, newName, newTZ)
		if err != nil {
			return apperr.Internal(err)
		}

		if s.audit != nil {
			if err := s.audit.Log(ctx, tx, audit.Entry{
				Action:     "hr.company.update",
				EntityType: "hr_company",
				EntityID:   fmt.Sprintf("%d", a.CompanyID),
				CompanyID:  &a.CompanyID,
				Actor:      a,
				Before:     audit.JSONOf(before),
				After:      audit.JSONOf(updated),
				DeviceID:   a.DeviceID,
				IPAddress:  meta.IPAddress,
				UserAgent:  meta.UserAgent,
			}); err != nil {
				return apperr.Internal(err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}
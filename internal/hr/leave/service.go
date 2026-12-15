package leave

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/apperr"
	"github.com/bhavikachhabra/mbison-hr-api/internal/audit"
	"github.com/bhavikachhabra/mbison-hr-api/internal/auth"
	"github.com/bhavikachhabra/mbison-hr-api/internal/db"
	"github.com/bhavikachhabra/mbison-hr-api/internal/hr/notifications"
)

type Service struct {
	db    *db.Client
	repo  *Repository
	audit *audit.Service
	notif *notifications.Service
}

func NewService(dbClient *db.Client, auditSvc *audit.Service, notifSvc *notifications.Service) *Service {
	return &Service{
		db:    dbClient,
		repo:  NewRepository(),
		audit: auditSvc,
		notif: notifSvc,
	}
}

// ── Leave Types ──────────────────────────────────────────────────────────────

func (s *Service) ListLeaveTypes(ctx context.Context, companyID int64, includeInactive bool) ([]LeaveType, error) {
	items, err := s.repo.ListLeaveTypes(ctx, s.db.ReadDBTX(), companyID, includeInactive)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

func (s *Service) CreateLeaveType(ctx context.Context, actor auth.Actor, req CreateLeaveTypeRequest, meta RequestMeta) (*LeaveType, error) {
	code := strings.ToUpper(strings.TrimSpace(req.Code))
	name := strings.TrimSpace(req.Name)
	if code == "" || name == "" || req.AnnualQuota < 0 {
		return nil, ErrInvalidLeaveTypeInput
	}
	if req.MaxConsecutiveDays != nil && *req.MaxConsecutiveDays < 1 {
		return nil, ErrInvalidLeaveTypeInput
	}
	isPaid := true
	if req.IsPaid != nil {
		isPaid = *req.IsPaid
	}

	var created *LeaveType
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		var err error
		created, err = s.repo.InsertLeaveTypeInTx(ctx, tx, LeaveType{
			CompanyID:          actor.CompanyID,
			Code:               code,
			Name:               name,
			Description:        trimOptStr(req.Description),
			IsPaid:             isPaid,
			AnnualQuota:        req.AnnualQuota,
			RequiresDocument:   req.RequiresDocument,
			MaxConsecutiveDays: req.MaxConsecutiveDays,
			IsRestricted:       req.IsRestricted,
		})
		if err != nil {
			return err
		}
		if s.audit != nil {
			if err := s.audit.Log(ctx, tx, audit.Entry{
				Action:     "hr.leave_type.create",
				EntityType: "leave_type",
				EntityID:   created.LeaveTypeID.String(),
				CompanyID:  &actor.CompanyID,
				Actor:      actor,
				After:      audit.JSONOf(created),
				DeviceID:   actor.DeviceID,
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
	return created, nil
}

func (s *Service) UpdateLeaveType(ctx context.Context, actor auth.Actor, leaveTypeID uuid.UUID, req UpdateLeaveTypeRequest, meta RequestMeta) (*LeaveType, error) {
	var updated *LeaveType
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		before, err := s.repo.GetLeaveType(ctx, tx, actor.CompanyID, leaveTypeID)
		if err != nil {
			return err
		}

		next := *before
		if req.Code != nil {
			c := strings.ToUpper(strings.TrimSpace(*req.Code))
			if c == "" {
				return ErrInvalidLeaveTypeInput
			}
			next.Code = c
		}
		if req.Name != nil {
			n := strings.TrimSpace(*req.Name)
			if n == "" {
				return ErrInvalidLeaveTypeInput
			}
			next.Name = n
		}
		if req.Description != nil {
			next.Description = trimOptStr(req.Description)
		}
		if req.IsPaid != nil {
			next.IsPaid = *req.IsPaid
		}
		if req.AnnualQuota != nil {
			if *req.AnnualQuota < 0 {
				return ErrInvalidLeaveTypeInput
			}
			next.AnnualQuota = *req.AnnualQuota
		}
		if req.RequiresDocument != nil {
			next.RequiresDocument = *req.RequiresDocument
		}
		if req.ClearMaxDays {
			next.MaxConsecutiveDays = nil
		} else if req.MaxConsecutiveDays != nil {
			if *req.MaxConsecutiveDays < 1 {
				return ErrInvalidLeaveTypeInput
			}
			next.MaxConsecutiveDays = req.MaxConsecutiveDays
		}
		if req.IsRestricted != nil {
			next.IsRestricted = *req.IsRestricted
		}
		if req.IsActive != nil {
			next.IsActive = *req.IsActive
		}

		updated, err = s.repo.UpdateLeaveTypeInTx(ctx, tx, next)
		if err != nil {
			return err
		}

		if s.audit != nil {
			if err := s.audit.Log(ctx, tx, audit.Entry{
				Action:     "hr.leave_type.update",
				EntityType: "leave_type",
				EntityID:   updated.LeaveTypeID.String(),
				CompanyID:  &actor.CompanyID,
				Actor:      actor,
				Before:     audit.JSONOf(before),
				After:      audit.JSONOf(updated),
				DeviceID:   actor.DeviceID,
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

// ── Policy Rules & Special Employee Leave Grants ─────────────────────────────

func (s *Service) ListPolicyRules(ctx context.Context, companyID int64, leaveTypeID *uuid.UUID) ([]LeavePolicyRule, error) {
	items, err := s.repo.ListPolicyRules(ctx, s.db.ReadDBTX(), companyID, leaveTypeID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

func (s *Service) UpsertPolicyRule(ctx context.Context, actor auth.Actor, req UpsertPolicyRuleRequest, meta RequestMeta) (*LeavePolicyRule, error) {
	if req.LeaveTypeID == uuid.Nil || req.AnnualQuota < 0 {
		return nil, ErrInvalidPolicyScope
	}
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

	eligible := true
	if req.IsEligible != nil {
		eligible = *req.IsEligible
	}

	var saved *LeavePolicyRule
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		if _, err := s.repo.GetLeaveType(ctx, tx, actor.CompanyID, req.LeaveTypeID); err != nil {
			return err
		}
		if req.DepartmentID != nil {
			ok, err := s.repo.ValidateOrgUnitInCompany(ctx, tx, actor.CompanyID, *req.DepartmentID, "department")
			if err != nil {
				return apperr.Internal(err)
			}
			if !ok {
				return ErrInvalidPolicyScope
			}
		}
		if req.DesignationID != nil {
			ok, err := s.repo.ValidateOrgUnitInCompany(ctx, tx, actor.CompanyID, *req.DesignationID, "designation")
			if err != nil {
				return apperr.Internal(err)
			}
			if !ok {
				return ErrInvalidPolicyScope
			}
		}
		if req.EmployeeID != nil {
			emp, err := s.repo.GetEmployeeMeta(ctx, tx, actor.CompanyID, *req.EmployeeID)
			if err != nil {
				return err
			}
			if ok, err := auth.CanAccessLocation(ctx, tx, actor, emp.WorkLocationID); err != nil {
				return apperr.Internal(err)
			} else if !ok {
				return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this employee's location")
			}
		}

		var err error
		saved, err = s.repo.UpsertPolicyRuleInTx(ctx, tx, LeavePolicyRule{
			CompanyID:     actor.CompanyID,
			LeaveTypeID:   req.LeaveTypeID,
			ScopeType:     scope,
			DepartmentID:  req.DepartmentID,
			DesignationID: req.DesignationID,
			EmployeeID:    req.EmployeeID,
			AnnualQuota:   req.AnnualQuota,
			IsEligible:    eligible,
			Notes:         trimOptStr(req.Notes),
		})
		if err != nil {
			return apperr.Internal(err)
		}

		if scope == ScopeEmployee && req.EmployeeID != nil && eligible {
			if err := s.repo.UpsertBalanceGrantInTx(ctx, tx, actor.CompanyID, *req.EmployeeID, req.LeaveTypeID, time.Now().UTC().Year(), req.AnnualQuota); err != nil {
				return apperr.Internal(err)
			}
		}

		if s.audit != nil {
			if err := s.audit.Log(ctx, tx, audit.Entry{
				Action:     "hr.leave_policy.upsert",
				EntityType: "leave_policy_rule",
				EntityID:   saved.RuleID.String(),
				CompanyID:  &actor.CompanyID,
				Actor:      actor,
				After:      audit.JSONOf(saved),
				DeviceID:   actor.DeviceID,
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
	return saved, nil
}

func (s *Service) DeletePolicyRule(ctx context.Context, actor auth.Actor, ruleID uuid.UUID, meta RequestMeta) error {
	return s.db.WithTx(ctx, func(tx pgx.Tx) error {
		before, err := s.repo.DeactivatePolicyRuleInTx(ctx, tx, actor.CompanyID, ruleID)
		if err != nil {
			return err
		}
		if s.audit != nil {
			if err := s.audit.Log(ctx, tx, audit.Entry{
				Action:     "hr.leave_policy.delete",
				EntityType: "leave_policy_rule",
				EntityID:   ruleID.String(),
				CompanyID:  &actor.CompanyID,
				Actor:      actor,
				Before:     audit.JSONOf(before),
				DeviceID:   actor.DeviceID,
				IPAddress:  meta.IPAddress,
				UserAgent:  meta.UserAgent,
			}); err != nil {
				return apperr.Internal(err)
			}
		}
		return nil
	})
}

func (s *Service) GrantEmployeeLeave(ctx context.Context, actor auth.Actor, req GrantEmployeeLeaveRequest, meta RequestMeta) (*LeavePolicyRule, error) {
	if req.EmployeeID == uuid.Nil || req.LeaveTypeID == uuid.Nil || req.Days < 0 {
		return nil, ErrInvalidPolicyScope
	}
	year := req.Year
	if year <= 0 {
		year = time.Now().UTC().Year()
	}

	var rule *LeavePolicyRule
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		emp, err := s.repo.GetEmployeeMeta(ctx, tx, actor.CompanyID, req.EmployeeID)
		if err != nil {
			return err
		}
		if ok, err := auth.CanAccessLocation(ctx, tx, actor, emp.WorkLocationID); err != nil {
			return apperr.Internal(err)
		} else if !ok {
			return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this employee's location")
		}
		lt, err := s.repo.GetLeaveType(ctx, tx, actor.CompanyID, req.LeaveTypeID)
		if err != nil {
			return err
		}

		rule, err = s.repo.UpsertPolicyRuleInTx(ctx, tx, LeavePolicyRule{
			CompanyID:   actor.CompanyID,
			LeaveTypeID: req.LeaveTypeID,
			ScopeType:   ScopeEmployee,
			EmployeeID:  &req.EmployeeID,
			AnnualQuota: req.Days,
			IsEligible:  true,
			Notes:       trimOptStr(req.Notes),
		})
		if err != nil {
			return apperr.Internal(err)
		}

		if err := s.repo.UpsertBalanceGrantInTx(ctx, tx, actor.CompanyID, req.EmployeeID, req.LeaveTypeID, year, req.Days); err != nil {
			return apperr.Internal(err)
		}

		if s.audit != nil {
			if err := s.audit.Log(ctx, tx, audit.Entry{
				Action:     "hr.leave.grant",
				EntityType: "leave_balance",
				EntityID:   fmt.Sprintf("%s:%s:%d", req.EmployeeID, req.LeaveTypeID, year),
				CompanyID:  &actor.CompanyID,
				Actor:      actor,
				After:      audit.JSONOf(map[string]any{"employee_id": req.EmployeeID, "leave_type": lt.Code, "year": year, "days": req.Days, "notes": req.Notes}),
				DeviceID:   actor.DeviceID,
				IPAddress:  meta.IPAddress,
				UserAgent:  meta.UserAgent,
			}); err != nil {
				return apperr.Internal(err)
			}
		}

		if s.notif != nil && emp.UserID != nil {
			_ = s.notif.NotifyUserInTx(
				ctx, tx, actor.CompanyID, *emp.UserID,
				notifications.TypeLeaveReviewed,
				fmt.Sprintf("Special leave granted: %s", lt.Name),
				fmt.Sprintf("You have been granted %.1f day(s) of %s for %d.", req.Days, lt.Name, year),
				map[string]any{"leave_type_id": lt.LeaveTypeID, "days": req.Days, "year": year},
			)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rule, nil
}

// ── Balances & Requests ──────────────────────────────────────────────────────

func (s *Service) GetBalances(ctx context.Context, actor auth.Actor, empID *uuid.UUID, year int) ([]LeaveBalance, error) {
	if year <= 0 {
		year = time.Now().UTC().Year()
	}
	targetEmpID, err := s.resolveScopedEmployeeID(ctx, actor, empID)
	if err != nil {
		return nil, err
	}
	emp, err := s.repo.GetEmployeeMeta(ctx, s.db.ReadDBTX(), actor.CompanyID, targetEmpID)
	if err != nil {
		return nil, err
	}
	if emp.UserID == nil || *emp.UserID != actor.UserID {
		if ok, err := auth.CanAccessLocation(ctx, s.db.ReadDBTX(), actor, emp.WorkLocationID); err != nil {
			return nil, apperr.Internal(err)
		} else if !ok {
			return nil, apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this employee's location")
		}
	}
	items, err := s.repo.ListBalances(ctx, s.db.ReadDBTX(), actor.CompanyID, emp, year)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

func (s *Service) ListRequests(ctx context.Context, actor auth.Actor, f ListRequestsFilter) ([]LeaveRequest, error) {
	var (
		allowedLocIDs []int64
		allLocs       = true
	)
	if !actor.Mask.Has(auth.PermLeaveView) {
		ownEmpID, err := s.repo.GetEmployeeIDByUserID(ctx, s.db.ReadDBTX(), actor.CompanyID, actor.UserID)
		if err != nil {
			return nil, apperr.Internal(err)
		}
		if ownEmpID == nil {
			return []LeaveRequest{}, nil
		}
		f.EmployeeID = ownEmpID
	} else {
		var err error
		allowedLocIDs, allLocs, err = auth.AllowedLocationIDs(ctx, s.db.ReadDBTX(), actor)
		if err != nil {
			return nil, apperr.Internal(err)
		}
		if !allLocs && len(allowedLocIDs) == 0 {
			return []LeaveRequest{}, nil
		}
	}
	items, err := s.repo.ListRequests(ctx, s.db.ReadDBTX(), actor.CompanyID, f, allowedLocIDs, allLocs)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

func (s *Service) Apply(ctx context.Context, actor auth.Actor, req ApplyLeaveRequest, meta RequestMeta) (*LeaveRequest, error) {
	sd, err1 := time.Parse("2006-01-02", strings.TrimSpace(req.StartDate))
	ed, err2 := time.Parse("2006-01-02", strings.TrimSpace(req.EndDate))
	if err1 != nil || err2 != nil || ed.Before(sd) {
		return nil, ErrInvalidDates
	}
	if sd.Year() != ed.Year() {
		return nil, ErrCrossYearLeave
	}
	days := float64(int(ed.Sub(sd).Hours()/24) + 1)

	var created *LeaveRequest
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		emp, err := s.repo.GetEmployeeMeta(ctx, tx, actor.CompanyID, req.EmployeeID)
		if err != nil {
			return err
		}
		isSelf := emp.UserID != nil && *emp.UserID == actor.UserID
		if !actor.Mask.HasAny(auth.PermLeaveView|auth.PermLeaveApprove) && !isSelf {
			return ErrForbiddenSelfOnly
		}
		if !isSelf {
			if ok, err := auth.CanAccessLocation(ctx, tx, actor, emp.WorkLocationID); err != nil {
				return apperr.Internal(err)
			} else if !ok {
				return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this employee's location")
			}
		}

		lt, err := s.repo.GetLeaveType(ctx, tx, actor.CompanyID, req.LeaveTypeID)
		if err != nil {
			return err
		}
		if !lt.IsActive {
			return ErrLeaveTypeInactive
		}
		if lt.MaxConsecutiveDays != nil && days > float64(*lt.MaxConsecutiveDays) {
			return ErrMaxConsecutiveDays
		}

		overlap, err := s.repo.HasOverlappingRequestInTx(ctx, tx, actor.CompanyID, req.EmployeeID, req.StartDate, req.EndDate)
		if err != nil {
			return apperr.Internal(err)
		}
		if overlap {
			return ErrOverlappingLeave
		}

		allocated, used, pending, err := s.repo.EnsureAndLockBalanceInTx(ctx, tx, actor.CompanyID, emp, lt, sd.Year())
		if err != nil {
			return err
		}
		if (allocated - used - pending) < days {
			return ErrInsufficientBalance
		}

		if err := s.repo.AddPendingBalanceInTx(ctx, tx, actor.CompanyID, req.EmployeeID, req.LeaveTypeID, sd.Year(), days); err != nil {
			return apperr.Internal(err)
		}

		created, err = s.repo.InsertRequestInTx(
			ctx, tx, actor.CompanyID, req.EmployeeID, req.LeaveTypeID,
			req.StartDate, req.EndDate, days,
			trimOptStr(&req.Reason), trimOptStr(&req.AttachmentURL),
		)
		if err != nil {
			return apperr.Internal(err)
		}

		if s.audit != nil {
			if err := s.audit.Log(ctx, tx, audit.Entry{
				Action:     "hr.leave.apply",
				EntityType: "leave_request",
				EntityID:   created.RequestID.String(),
				CompanyID:  &actor.CompanyID,
				Actor:      actor,
				After:      audit.JSONOf(created),
				DeviceID:   actor.DeviceID,
				IPAddress:  meta.IPAddress,
				UserAgent:  meta.UserAgent,
			}); err != nil {
				return apperr.Internal(err)
			}
		}

		if s.notif != nil {
			_ = s.notif.NotifyUsersWithPermissionInTx(
				ctx, tx, actor.CompanyID, emp.WorkLocationID,
				[]string{"leave.approve"},
				notifications.TypeLeaveApplied,
				fmt.Sprintf("Leave request: %s", emp.FullName),
				fmt.Sprintf("%s requested %.0f day(s) of %s (%s to %s).", emp.FullName, days, created.LeaveTypeName, created.StartDate, created.EndDate),
				map[string]any{
					"request_id":  created.RequestID,
					"employee_id": created.EmployeeID,
					"start_date":  created.StartDate,
					"end_date":    created.EndDate,
					"total_days":  created.TotalDays,
				},
			)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

func (s *Service) Review(ctx context.Context, actor auth.Actor, reqID uuid.UUID, req ReviewLeaveRequest, meta RequestMeta) (*LeaveRequest, error) {
	nextStatus := StatusRejected
	actionName := "hr.leave.reject"
	if req.Approve {
		nextStatus = StatusApproved
		actionName = "hr.leave.approve"
	}

	var updated *LeaveRequest
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		before, err := s.repo.GetRequestByID(ctx, tx, actor.CompanyID, reqID, true)
		if err != nil {
			return err
		}
		emp, err := s.repo.GetEmployeeMeta(ctx, tx, actor.CompanyID, before.EmployeeID)
		if err != nil {
			return err
		}
		if ok, err := auth.CanAccessLocation(ctx, tx, actor, emp.WorkLocationID); err != nil {
			return apperr.Internal(err)
		} else if !ok {
			return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this employee's location")
		}

		if before.Status != StatusPending {
			return ErrAlreadyReviewed
		}

		sd, err := time.Parse("2006-01-02", before.StartDate)
		if err != nil {
			return apperr.Internal(err)
		}
		if err := s.repo.FinalizeBalanceOnReviewInTx(ctx, tx, actor.CompanyID, before.EmployeeID, before.LeaveTypeID, sd.Year(), before.TotalDays, req.Approve); err != nil {
			return apperr.Internal(err)
		}

		updated, err = s.repo.UpdateRequestStatusInTx(ctx, tx, actor.CompanyID, reqID, actor.UserID, nextStatus, trimOptStr(&req.Note))
		if err != nil {
			return apperr.Internal(err)
		}

		if s.audit != nil {
			if err := s.audit.Log(ctx, tx, audit.Entry{
				Action:     actionName,
				EntityType: "leave_request",
				EntityID:   updated.RequestID.String(),
				CompanyID:  &actor.CompanyID,
				Actor:      actor,
				Before:     audit.JSONOf(before),
				After:      audit.JSONOf(updated),
				DeviceID:   actor.DeviceID,
				IPAddress:  meta.IPAddress,
				UserAgent:  meta.UserAgent,
			}); err != nil {
				return apperr.Internal(err)
			}
		}

		if s.notif != nil && emp.UserID != nil {
			title := fmt.Sprintf("Leave %s: %s", nextStatus, updated.LeaveTypeName)
			body := fmt.Sprintf("Your leave (%s to %s) was %s.", updated.StartDate, updated.EndDate, nextStatus)
			_ = s.notif.NotifyUserInTx(
				ctx, tx, actor.CompanyID, *emp.UserID,
				notifications.TypeLeaveReviewed, title, body,
				map[string]any{"request_id": updated.RequestID, "status": nextStatus},
			)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func (s *Service) Cancel(ctx context.Context, actor auth.Actor, reqID uuid.UUID, meta RequestMeta) (*LeaveRequest, error) {
	var updated *LeaveRequest
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		before, err := s.repo.GetRequestByID(ctx, tx, actor.CompanyID, reqID, true)
		if err != nil {
			return err
		}
		if before.Status != StatusPending {
			return ErrAlreadyReviewed
		}

		emp, err := s.repo.GetEmployeeMeta(ctx, tx, actor.CompanyID, before.EmployeeID)
		if err != nil {
			return err
		}
		isSelf := emp.UserID != nil && *emp.UserID == actor.UserID
		if !actor.Mask.Has(auth.PermLeaveApprove) {
			if !isSelf {
				return ErrForbiddenSelfOnly
			}
		} else if !isSelf {
			if ok, err := auth.CanAccessLocation(ctx, tx, actor, emp.WorkLocationID); err != nil {
				return apperr.Internal(err)
			} else if !ok {
				return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this employee's location")
			}
		}

		sd, err := time.Parse("2006-01-02", before.StartDate)
		if err != nil {
			return apperr.Internal(err)
		}
		if err := s.repo.AddPendingBalanceInTx(ctx, tx, actor.CompanyID, before.EmployeeID, before.LeaveTypeID, sd.Year(), -before.TotalDays); err != nil {
			return apperr.Internal(err)
		}

		note := "Cancelled"
		updated, err = s.repo.UpdateRequestStatusInTx(ctx, tx, actor.CompanyID, reqID, actor.UserID, StatusCancelled, &note)
		if err != nil {
			return apperr.Internal(err)
		}

		if s.audit != nil {
			if err := s.audit.Log(ctx, tx, audit.Entry{
				Action:     "hr.leave.cancel",
				EntityType: "leave_request",
				EntityID:   updated.RequestID.String(),
				CompanyID:  &actor.CompanyID,
				Actor:      actor,
				Before:     audit.JSONOf(before),
				After:      audit.JSONOf(updated),
				DeviceID:   actor.DeviceID,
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

func (s *Service) resolveScopedEmployeeID(ctx context.Context, actor auth.Actor, requested *uuid.UUID) (uuid.UUID, error) {
	if actor.Mask.Has(auth.PermLeaveView) && requested != nil && *requested != uuid.Nil {
		return *requested, nil
	}
	own, err := s.repo.GetEmployeeIDByUserID(ctx, s.db.ReadDBTX(), actor.CompanyID, actor.UserID)
	if err != nil {
		return uuid.Nil, apperr.Internal(err)
	}
	if own != nil {
		return *own, nil
	}
	if requested != nil && *requested != uuid.Nil && actor.Mask.Has(auth.PermLeaveView) {
		return *requested, nil
	}
	return uuid.Nil, ErrEmployeeNotFound
}

func trimOptStr(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	if t == "" {
		return nil
	}
	return &t
}
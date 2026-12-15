package org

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
)

type Service struct {
	db    *db.Client
	repo  *Repository
	audit *audit.Service
}

func NewService(dbClient *db.Client, auditSvc *audit.Service) *Service {
	return &Service{
		db:    dbClient,
		repo:  NewRepository(),
		audit: auditSvc,
	}
}

// ── Work Locations ───────────────────────────────────────────────────────────

func (s *Service) ListLocations(ctx context.Context, actor auth.Actor, includeInactive bool) ([]Location, error) {
	ids, all, err := auth.AllowedLocationIDs(ctx, s.db.ReadDBTX(), actor)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if !all && len(ids) == 0 {
		return []Location{}, nil
	}
	items, err := s.repo.ListLocations(ctx, s.db.ReadDBTX(), actor.CompanyID, includeInactive, ids, all)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

func (s *Service) GetLocation(ctx context.Context, actor auth.Actor, locationID int64) (*Location, error) {
	if ok, err := auth.CanAccessLocation(ctx, s.db.ReadDBTX(), actor, &locationID); err != nil {
		return nil, apperr.Internal(err)
	} else if !ok {
		return nil, apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this location")
	}
	loc, err := s.repo.GetLocationByID(ctx, s.db.ReadDBTX(), actor.CompanyID, locationID)
	if err != nil {
		return nil, err
	}
	return loc, nil
}

func (s *Service) CreateLocation(ctx context.Context, actor auth.Actor, req CreateLocationRequest, meta RequestMeta) (*Location, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, ErrInvalidLocationName
	}
	tz := strings.TrimSpace(req.Timezone)
	if tz == "" {
		tz = "Asia/Kolkata"
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return nil, ErrInvalidTimezone
	}
	radius := req.GeofenceRadiusM
	if radius < 0 || radius > 50000 {
		return nil, ErrInvalidGeofence
	}
	if radius == 0 {
		radius = 150
	}

	in := Location{
		CompanyID:       actor.CompanyID,
		Name:            name,
		Code:            trimOptStr(req.Code),
		Timezone:        tz,
		Address:         trimOptStr(req.Address),
		Latitude:        req.Latitude,
		Longitude:       req.Longitude,
		GeofenceRadiusM: radius,
		IsDefault:       req.IsDefault,
	}

	var created *Location
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		if in.IsDefault {
			if err := s.repo.ClearDefaultLocationInTx(ctx, tx, actor.CompanyID); err != nil {
				return apperr.Internal(err)
			}
		}
		var err error
		created, err = s.repo.InsertLocationInTx(ctx, tx, in)
		if err != nil {
			return err
		}
		if s.audit != nil {
			if err := s.audit.Log(ctx, tx, audit.Entry{
				Action:     "hr.location.create",
				EntityType: "hr_location",
				EntityID:   fmt.Sprintf("%d", created.ID),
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

func (s *Service) UpdateLocation(ctx context.Context, actor auth.Actor, locationID int64, req UpdateLocationRequest, meta RequestMeta) (*Location, error) {
	var updated *Location
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		if ok, err := auth.CanAccessLocation(ctx, tx, actor, &locationID); err != nil {
			return apperr.Internal(err)
		} else if !ok {
			return apperr.Forbidden("LOCATION_ACCESS_DENIED", "no access to this location")
		}

		before, err := s.repo.GetLocationByID(ctx, tx, actor.CompanyID, locationID)
		if err != nil {
			return err
		}

		next := *before
		if req.Name != nil {
			n := strings.TrimSpace(*req.Name)
			if n == "" {
				return ErrInvalidLocationName
			}
			next.Name = n
		}
		if req.Code != nil {
			next.Code = trimOptStr(req.Code)
		}
		if req.Timezone != nil {
			tz := strings.TrimSpace(*req.Timezone)
			if _, err := time.LoadLocation(tz); err != nil {
				return ErrInvalidTimezone
			}
			next.Timezone = tz
		}
		if req.Address != nil {
			next.Address = trimOptStr(req.Address)
		}
		if req.Latitude != nil {
			next.Latitude = req.Latitude
		}
		if req.Longitude != nil {
			next.Longitude = req.Longitude
		}
		if req.GeofenceRadiusM != nil {
			if *req.GeofenceRadiusM < 0 || *req.GeofenceRadiusM > 50000 {
				return ErrInvalidGeofence
			}
			next.GeofenceRadiusM = *req.GeofenceRadiusM
		}
		if req.IsActive != nil {
			next.IsActive = *req.IsActive
		}
		if req.IsDefault != nil {
			next.IsDefault = *req.IsDefault
		}

		if next.IsDefault && !next.IsActive {
			return ErrCannotDeactivateDefault
		}
		if next.IsDefault && !before.IsDefault {
			if err := s.repo.ClearDefaultLocationInTx(ctx, tx, actor.CompanyID); err != nil {
				return apperr.Internal(err)
			}
		}

		updated, err = s.repo.UpdateLocationInTx(ctx, tx, next)
		if err != nil {
			return err
		}

		if s.audit != nil {
			if err := s.audit.Log(ctx, tx, audit.Entry{
				Action:     "hr.location.update",
				EntityType: "hr_location",
				EntityID:   fmt.Sprintf("%d", updated.ID),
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

// ── Org Units ────────────────────────────────────────────────────────────────

func (s *Service) ListOrgUnits(ctx context.Context, companyID int64, unitType string, includeInactive bool) ([]OrgUnit, error) {
	items, err := s.repo.ListOrgUnits(ctx, s.db.ReadDBTX(), companyID, strings.TrimSpace(unitType), includeInactive)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

func (s *Service) GetOrgUnit(ctx context.Context, companyID int64, orgUnitID uuid.UUID) (*OrgUnit, error) {
	u, err := s.repo.GetOrgUnitByID(ctx, s.db.ReadDBTX(), companyID, orgUnitID)
	if err != nil {
		return nil, err
	}
	return u, nil
}

func (s *Service) CreateOrgUnit(ctx context.Context, actor auth.Actor, req CreateOrgUnitRequest, meta RequestMeta) (*OrgUnit, error) {
	name := strings.TrimSpace(req.Name)
	unitType := strings.TrimSpace(req.UnitType)
	if name == "" || !isValidUnitType(unitType) {
		return nil, ErrInvalidOrgUnitInput
	}

	var created *OrgUnit
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		if req.ParentID != nil {
			ok, err := s.repo.OrgUnitExistsInCompany(ctx, tx, actor.CompanyID, *req.ParentID)
			if err != nil {
				return apperr.Internal(err)
			}
			if !ok {
				return ErrInvalidParentOrgUnit
			}
		}

		var err error
		created, err = s.repo.InsertOrgUnitInTx(ctx, tx, OrgUnit{
			CompanyID: actor.CompanyID,
			ParentID:  req.ParentID,
			UnitType:  unitType,
			Name:      name,
			Code:      trimOptStr(req.Code),
		})
		if err != nil {
			return err
		}

		if s.audit != nil {
			if err := s.audit.Log(ctx, tx, audit.Entry{
				Action:     "hr.org_unit.create",
				EntityType: "hr_org_unit",
				EntityID:   created.OrgUnitID.String(),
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

func (s *Service) UpdateOrgUnit(ctx context.Context, actor auth.Actor, orgUnitID uuid.UUID, req UpdateOrgUnitRequest, meta RequestMeta) (*OrgUnit, error) {
	var updated *OrgUnit
	err := s.db.WithTx(ctx, func(tx pgx.Tx) error {
		before, err := s.repo.GetOrgUnitByID(ctx, tx, actor.CompanyID, orgUnitID)
		if err != nil {
			return err
		}

		next := *before
		if req.UnitType != nil {
			ut := strings.TrimSpace(*req.UnitType)
			if !isValidUnitType(ut) {
				return ErrInvalidOrgUnitInput
			}
			next.UnitType = ut
		}
		if req.Name != nil {
			n := strings.TrimSpace(*req.Name)
			if n == "" {
				return ErrInvalidOrgUnitInput
			}
			next.Name = n
		}
		if req.Code != nil {
			next.Code = trimOptStr(req.Code)
		}
		if req.ClearParent {
			next.ParentID = nil
		} else if req.ParentID != nil {
			if *req.ParentID == orgUnitID {
				return ErrInvalidParentOrgUnit
			}
			ok, err := s.repo.OrgUnitExistsInCompany(ctx, tx, actor.CompanyID, *req.ParentID)
			if err != nil {
				return apperr.Internal(err)
			}
			if !ok {
				return ErrInvalidParentOrgUnit
			}
			next.ParentID = req.ParentID
		}
		if req.IsActive != nil {
			next.IsActive = *req.IsActive
		}

		updated, err = s.repo.UpdateOrgUnitInTx(ctx, tx, next)
		if err != nil {
			return err
		}

		if s.audit != nil {
			if err := s.audit.Log(ctx, tx, audit.Entry{
				Action:     "hr.org_unit.update",
				EntityType: "hr_org_unit",
				EntityID:   updated.OrgUnitID.String(),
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

func isValidUnitType(t string) bool {
	switch t {
	case UnitTypeDepartment, UnitTypeDivision, UnitTypeTeam, UnitTypeDesignation:
		return true
	}
	return false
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
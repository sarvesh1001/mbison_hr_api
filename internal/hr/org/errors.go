package org

import "github.com/bhavikachhabra/mbison-hr-api/internal/apperr"

var (
	ErrLocationNotFound      = apperr.NotFound("LOCATION_NOT_FOUND", "work location not found")
	ErrLocationAlreadyExists = apperr.Conflict("LOCATION_EXISTS", "a work location with this name already exists")
	ErrInvalidLocationName   = apperr.Validation("INVALID_LOCATION_NAME", "location name is required")
	ErrInvalidTimezone       = apperr.Validation("INVALID_TIMEZONE", "timezone must be a valid IANA timezone (e.g. Asia/Kolkata)")
	ErrInvalidGeofence       = apperr.Validation("INVALID_GEOFENCE_RADIUS", "geofence_radius_m must be between 0 and 50000")
	ErrCannotDeactivateDefault = apperr.Validation("CANNOT_DEACTIVATE_DEFAULT", "assign another default work location before deactivating this one")

	ErrOrgUnitNotFound       = apperr.NotFound("ORG_UNIT_NOT_FOUND", "organization unit not found")
	ErrOrgUnitAlreadyExists  = apperr.Conflict("ORG_UNIT_EXISTS", "an organization unit with this type and name already exists")
	ErrInvalidOrgUnitInput   = apperr.Validation("INVALID_ORG_UNIT", "name and valid unit_type (department, division, team, designation) are required")
	ErrInvalidParentOrgUnit  = apperr.Validation("INVALID_PARENT_ORG_UNIT", "parent_id must belong to this company and cannot reference itself")
)
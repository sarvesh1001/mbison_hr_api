package org

import (
	"time"

	"github.com/google/uuid"
)

const (
	UnitTypeDepartment  = "department"
	UnitTypeDivision    = "division"
	UnitTypeTeam        = "team"
	UnitTypeDesignation = "designation"
)

type Location struct {
	ID              int64     `json:"id"`
	CompanyID       int64     `json:"company_id"`
	Name            string    `json:"name"`
	Code            *string   `json:"code,omitempty"`
	Timezone        string    `json:"timezone"`
	Address         *string   `json:"address,omitempty"`
	Latitude        *float64  `json:"latitude,omitempty"`
	Longitude       *float64  `json:"longitude,omitempty"`
	GeofenceRadiusM int       `json:"geofence_radius_m"`
	IsDefault       bool      `json:"is_default"`
	IsActive        bool      `json:"is_active"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type OrgUnit struct {
	OrgUnitID uuid.UUID  `json:"org_unit_id"`
	CompanyID int64      `json:"company_id"`
	ParentID  *uuid.UUID `json:"parent_id,omitempty"`
	UnitType  string     `json:"unit_type"`
	Name      string     `json:"name"`
	Code      *string    `json:"code,omitempty"`
	IsActive  bool       `json:"is_active"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}
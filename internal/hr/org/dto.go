package org

import "github.com/google/uuid"

type CreateLocationRequest struct {
	Name            string   `json:"name"`
	Code            *string  `json:"code,omitempty"`
	Timezone        string   `json:"timezone"`
	Address         *string  `json:"address,omitempty"`
	Latitude        *float64 `json:"latitude,omitempty"`
	Longitude       *float64 `json:"longitude,omitempty"`
	GeofenceRadiusM int      `json:"geofence_radius_m"`
	IsDefault       bool     `json:"is_default"`
}

type UpdateLocationRequest struct {
	Name            *string  `json:"name,omitempty"`
	Code            *string  `json:"code,omitempty"`
	Timezone        *string  `json:"timezone,omitempty"`
	Address         *string  `json:"address,omitempty"`
	Latitude        *float64 `json:"latitude,omitempty"`
	Longitude       *float64 `json:"longitude,omitempty"`
	GeofenceRadiusM *int     `json:"geofence_radius_m,omitempty"`
	IsDefault       *bool    `json:"is_default,omitempty"`
	IsActive        *bool    `json:"is_active,omitempty"`
}

type CreateOrgUnitRequest struct {
	ParentID *uuid.UUID `json:"parent_id,omitempty"`
	UnitType string     `json:"unit_type"`
	Name     string     `json:"name"`
	Code     *string    `json:"code,omitempty"`
}

type UpdateOrgUnitRequest struct {
	ParentID    *uuid.UUID `json:"parent_id,omitempty"`
	ClearParent bool       `json:"clear_parent,omitempty"`
	UnitType    *string    `json:"unit_type,omitempty"`
	Name        *string    `json:"name,omitempty"`
	Code        *string    `json:"code,omitempty"`
	IsActive    *bool      `json:"is_active,omitempty"`
}

type RequestMeta struct {
	IPAddress string
	UserAgent string
}
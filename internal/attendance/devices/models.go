package devices

import "time"

type Device struct {
	DeviceID       string     `json:"device_id"`
	CompanyID      int64      `json:"company_id"`
	WorkLocationID *int64     `json:"work_location_id,omitempty"`
	SourceType     string     `json:"source_type"`
	DeviceName     string     `json:"device_name"`
	SerialNumber   *string    `json:"serial_number,omitempty"`
	Manufacturer   *string    `json:"manufacturer,omitempty"`
	Model          *string    `json:"model,omitempty"`
	IsActive       bool       `json:"is_active"`
	IsTrusted      bool       `json:"is_trusted"`
	LastSeenAt     *time.Time `json:"last_seen_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type DeviceContext struct {
	CompanyID      int64
	DeviceID       string
	SourceType     string
	WorkLocationID *int64
}
package devices

type RegisterDeviceRequest struct {
	DeviceID       string  `json:"device_id,omitempty"`
	WorkLocationID *int64  `json:"work_location_id,omitempty"`
	SourceType     string  `json:"source_type"`
	DeviceName     string  `json:"device_name"`
	SerialNumber   *string `json:"serial_number,omitempty"`
	Manufacturer   *string `json:"manufacturer,omitempty"`
	Model          *string `json:"model,omitempty"`
}

type UpdateDeviceRequest struct {
	DeviceName     *string `json:"device_name,omitempty"`
	WorkLocationID *int64  `json:"work_location_id,omitempty"`
	ClearLocation  bool    `json:"clear_location,omitempty"`
	SourceType     *string `json:"source_type,omitempty"`
	SerialNumber   *string `json:"serial_number,omitempty"`
	Manufacturer   *string `json:"manufacturer,omitempty"`
	Model          *string `json:"model,omitempty"`
	IsActive       *bool   `json:"is_active,omitempty"`
	IsTrusted      *bool   `json:"is_trusted,omitempty"`
}

type RequestMeta struct {
	IPAddress string
	UserAgent string
}
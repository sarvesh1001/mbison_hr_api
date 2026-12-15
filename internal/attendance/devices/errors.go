package devices

import "github.com/bhavikachhabra/mbison-hr-api/internal/apperr"

var (
	ErrDeviceNotFound      = apperr.NotFound("DEVICE_NOT_FOUND", "attendance device not found")
	ErrDeviceExists        = apperr.Conflict("DEVICE_CREATE_FAILED", "a device with this device_id or serial_number already exists")
	ErrInvalidDeviceInput  = apperr.Validation("INVALID_INPUT", "device_name and valid source_type (android_kiosk, usb_fingerprint, adms_push, local_agent) are required")
	ErrMissingDeviceToken  = apperr.Unauthorized("MISSING_DEVICE_TOKEN", "device token required")
	ErrInvalidDeviceToken  = apperr.Unauthorized("INVALID_DEVICE_TOKEN", "invalid or revoked device token")
)
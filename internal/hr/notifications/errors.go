package notifications

import "github.com/bhavikachhabra/mbison-hr-api/internal/apperr"

var (
	ErrNotificationNotFound = apperr.NotFound("NOTIFICATION_NOT_FOUND", "notification not found")
	ErrMissingPushToken     = apperr.Validation("MISSING_PUSH_TOKEN", "push_token is required")
	ErrMissingDeviceID      = apperr.Validation("MISSING_DEVICE_ID", "X-Device-ID header or device_id is required")
)
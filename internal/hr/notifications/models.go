package notifications

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

const (
	TypeLeaveApplied        = "leave_applied"
	TypeLeaveReviewed       = "leave_reviewed"
	TypeAttendanceMissed    = "attendance_missed"
	TypeAttendanceCorrected = "attendance_corrected"
	TypePayrollCompleted    = "payroll_completed"
	TypePayrollApproved     = "payroll_approved"
	TypePayrollPaid         = "payroll_paid"
	TypeDeviceOffline       = "device_offline"
	TypeImportResult        = "attendance_import_result"
	TypeSystemAlert         = "system_alert"

	ChannelPush     = "push"
	ChannelInApp    = "in_app"
	ChannelWhatsApp = "whatsapp"
	ChannelSMS      = "sms"

	DeliveryPending = "pending"
	DeliverySent    = "sent"
	DeliveryFailed  = "failed"
)

type Notification struct {
	ID              uuid.UUID       `json:"id"`
	CompanyID       int64           `json:"company_id"`
	RecipientUserID *uuid.UUID      `json:"recipient_user_id,omitempty"`
	Type            string          `json:"type"`
	Title           string          `json:"title"`
	Body            string          `json:"body"`
	Payload         json.RawMessage `json:"payload"`
	IsRead          bool            `json:"is_read"`
	ReadAt          *time.Time      `json:"read_at,omitempty"`
	CreatedAt       time.Time       `json:"created_at"`
}
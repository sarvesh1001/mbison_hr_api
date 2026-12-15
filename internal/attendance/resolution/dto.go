package resolution

import (
	"time"

	"github.com/google/uuid"
)

type ManualMarkEntry struct {
	EmployeeID    uuid.UUID `json:"employee_id"`
	Status        string    `json:"status"` // present | absent | half_day | late | exempt
	WorkedMinutes *int      `json:"worked_minutes,omitempty"`
	LateMinutes   *int      `json:"late_minutes,omitempty"`
	Notes         string    `json:"notes,omitempty"`
}

type ManualMarkRequest struct {
	Date     string            `json:"date"` // YYYY-MM-DD
	Finalize bool              `json:"finalize"`
	Entries  []ManualMarkEntry `json:"entries"`
}

type ResolvePeriodRequest struct {
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	Finalize  bool   `json:"finalize"`
}

type ManualCorrectionRequest struct {
	EmployeeID uuid.UUID `json:"employee_id"`
	EventType  string    `json:"event_type"` // check_in or check_out
	EventTime  time.Time `json:"event_time"`
	Reason     string    `json:"reason"`
}

type RequestMeta struct {
	IPAddress string
	UserAgent string
}
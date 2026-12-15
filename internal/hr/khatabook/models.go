package khatabook

import (
	"time"

	"github.com/google/uuid"
)

type AccountSummaryRow struct {
	EmployeeID      uuid.UUID  `json:"employee_id"`
	EmployeeCode    string     `json:"employee_code"`
	FullName        string     `json:"full_name"`
	DepartmentName  *string    `json:"department_name,omitempty"`
	YouGaveTotal    float64    `json:"you_gave_total"`
	YouGotTotal     float64    `json:"you_got_total"`
	NetBalance      float64    `json:"net_balance"` // >0 means employee owes company; <0 means company owes employee
	EntryCount      int64      `json:"entry_count"`
	LastEntryDate   *string    `json:"last_entry_date,omitempty"`
	InterestEnabled bool       `json:"interest_enabled"`
	InterestRatePct float64    `json:"interest_rate_pct"`
	InterestPeriod  string     `json:"interest_period"`
}

type AccountSettings struct {
	EmployeeID         uuid.UUID `json:"employee_id"`
	InterestEnabled    bool      `json:"interest_enabled"`
	InterestRatePct    float64   `json:"interest_rate_pct"`
	InterestPeriod     string    `json:"interest_period"`
	InterestLastCalcAt *string   `json:"interest_last_calc_at,omitempty"`
	Notes              *string   `json:"notes,omitempty"`
}

type EntryRow struct {
	EntryID        uuid.UUID `json:"entry_id"`
	CompanyID      int64     `json:"company_id"`
	EmployeeID     uuid.UUID `json:"employee_id"`
	EntryType      string    `json:"entry_type"`
	Category       string    `json:"category"`
	Amount         float64   `json:"amount"`
	RunningBalance float64   `json:"running_balance"`
	EntryDate      string    `json:"entry_date"`
	PaymentMode    string    `json:"payment_mode"`
	ReferenceNo    *string   `json:"reference_no,omitempty"`
	Notes          *string   `json:"notes,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type EmployeeLedger struct {
	Employee           AccountSummaryRow `json:"employee"`
	Settings           AccountSettings   `json:"settings"`
	EstimatedInterest  float64           `json:"estimated_interest"`
	EstimatedDays      int               `json:"estimated_days"`
	LatestMonthlyGross *float64          `json:"latest_monthly_gross,omitempty"`
	Entries            []EntryRow        `json:"entries"`
}

type UpsertSettingsRequest struct {
	InterestEnabled    bool    `json:"interest_enabled"`
	InterestRatePct    float64 `json:"interest_rate_pct"`
	InterestPeriod     string  `json:"interest_period"` // monthly | yearly
	InterestLastCalcAt *string `json:"interest_last_calc_at,omitempty"`
	Notes              *string `json:"notes,omitempty"`
}

type CreateEntryRequest struct {
	EntryType   string  `json:"entry_type"` // you_gave | you_got
	Category    string  `json:"category"`   // advance | repayment | salary | interest | bonus | other
	Amount      float64 `json:"amount"`
	EntryDate   string  `json:"entry_date"`
	PaymentMode string  `json:"payment_mode,omitempty"`
	ReferenceNo *string `json:"reference_no,omitempty"`
	Notes       *string `json:"notes,omitempty"`
}

type UpdateEntryRequest struct {
	EntryType   *string  `json:"entry_type,omitempty"`
	Category    *string  `json:"category,omitempty"`
	Amount      *float64 `json:"amount,omitempty"`
	EntryDate   *string  `json:"entry_date,omitempty"`
	PaymentMode *string  `json:"payment_mode,omitempty"`
	ReferenceNo *string  `json:"reference_no,omitempty"`
	Notes       *string  `json:"notes,omitempty"`
}

type PostInterestRequest struct {
	AsOfDate string   `json:"as_of_date,omitempty"`
	Amount   *float64 `json:"amount,omitempty"`
	Notes    *string  `json:"notes,omitempty"`
}
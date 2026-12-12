package payroll

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Retro adjustment statuses. Only PENDING and VOID adjustments are open: they follow later attendance
// edits and may be re-priced. QUEUED_NEXT_RUN, PAID and CANCELLED are settled and never re-priced.
const (
	RetroPending = "PENDING"
	RetroQueued  = "QUEUED_NEXT_RUN"
	RetroPaid    = "PAID"
	RetroVoid    = "VOID"
	RetroCancel  = "CANCELLED"
)

// RetroRecord is the stored state of an adjustment that the pricing needs.
type RetroRecord struct {
	ID, EmployeeID, RunID uuid.UUID
	Status                string
	DaysDelta             float64 // payable days: + recovered, - to recover
	SourceMonth           int
	SourceYear            int
	Gross, Statutory      *int64 // priced amounts; nil until priced
	TDS, Net              *int64
}

// RetroApply is a queued adjustment a regular run pays with the month's salary.
type RetroApply struct {
	ID, Emp                 uuid.UUID
	SourceMonth, SourceYear int
	Gross, Statutory, Net   int64
}

// RetroSettled is an adjustment a regular run paid.
type RetroSettled struct {
	ID, Emp                 uuid.UUID
	SourceRun               uuid.UUID
	SourceMonth, SourceYear int
	Gross, Net              int64
}

// RetroPayout is an off-cycle payment of one adjustment.
type RetroPayout struct {
	AdjustmentID, Employee uuid.UUID
	Amount                 int64
	Mode, Reference, Note  string
	PaidOn                 time.Time
	By                     uuid.UUID
}

// PaidItem is one employee's payslip of the source run, as it was paid.
type PaidItem struct {
	ID          uuid.UUID
	LOPDays     float64
	OTMinutes   int
	BasisDays   int
	Gross, Net  int64
	Snapshot    map[string]any
	LineAmounts map[string]int64 // payroll_item_lines by head code
}

// RetroSource is the source payroll run with its frozen configuration and the employee's payslip in it.
type RetroSource struct {
	Status                 string
	Month, Year            int
	CutoffStart, CutoffEnd time.Time
	Settings               []SettingsView // the run's frozen payroll settings
	Item                   *PaidItem      // nil when the employee had no payslip in the run
}

// RetroPricing is what the missed-salary calculation stores on an adjustment. Amounts are paise; a nil
// amount means "not priced".
type RetroPricing struct {
	Status                                  string // PENDING | VOID
	OriginalNet, Gross, Statutory, TDS, Net *int64
	Taxable, EmployerCost                   *int64
	Detail                                  any // stored as pricing_json
}

// RetroDayView is one affected date.
type RetroDayView struct {
	Date           string     `json:"business_date"`
	OldStatus      string     `json:"old_status"`
	NewStatus      string     `json:"new_status"`
	PaidLOP        float64    `json:"settled_lop_days"`
	NowLOP         float64    `json:"current_lop_days"`
	PayableDelta   float64    `json:"payable_days_delta"`
	Source         string     `json:"source"`
	VerifiedBy     *uuid.UUID `json:"verified_by,omitempty"`
	VerifiedByName string     `json:"verified_by_name,omitempty"`
	VerifiedAt     *time.Time `json:"verified_at,omitempty"`
	Note           string     `json:"verification_note,omitempty"`
	ClientRef      string     `json:"client_reference,omitempty"`
}

// RetroView is the API shape of an adjustment.
type RetroView struct {
	ID               uuid.UUID       `json:"id"`
	EmployeeID       uuid.UUID       `json:"employee_id"`
	EmpCode          string          `json:"emp_code"`
	EmployeeName     string          `json:"employee_name"`
	RunID            uuid.UUID       `json:"run_id"`
	SourceMonth      int             `json:"source_month"`
	SourceYear       int             `json:"source_year"`
	Status           string          `json:"status"`
	PayableDaysDelta float64         `json:"payable_days_delta"`
	DatesCount       int             `json:"dates_count"`
	OriginalNet      *int64          `json:"original_net_paise"`
	Gross            *int64          `json:"gross_paise"`
	Statutory        *int64          `json:"statutory_paise"`
	TDS              *int64          `json:"tds_paise"`
	Net              *int64          `json:"net_paise"`
	Taxable          *int64          `json:"taxable_paise"`
	EmployerCost     *int64          `json:"employer_cost_paise"`
	Pricing          json.RawMessage `json:"pricing,omitempty"`
	PricedAt         *time.Time      `json:"priced_at"`
	Stale            bool            `json:"stale"` // an attendance edit is newer than the pricing
	LastVerifiedBy   *uuid.UUID      `json:"last_verified_by,omitempty"`
	LastVerifiedAt   *time.Time      `json:"last_verified_at,omitempty"`
	Disbursement     string          `json:"disbursement,omitempty"` // NEXT_RUN | OFF_CYCLE
	AppliedRunID     *uuid.UUID      `json:"applied_run_id,omitempty"`
	HeldRunStatus    string          `json:"held_run_status,omitempty"` // status of the applied run
	CancelReason     string          `json:"cancel_reason,omitempty"`
	PaymentRecordID  *uuid.UUID      `json:"payment_record_id,omitempty"`
	PaidAt           *time.Time      `json:"paid_at,omitempty"`
	Days             []RetroDayView  `json:"days,omitempty"`
}

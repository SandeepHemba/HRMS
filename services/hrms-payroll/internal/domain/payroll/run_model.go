package payroll

import (
	"time"

	"github.com/google/uuid"
)

type RunInput struct {
	Month int `json:"month" binding:"required,min=1,max=12"`
	Year  int `json:"year" binding:"required,min=2000,max=2200"`
}

type RunView struct {
	ID             uuid.UUID `json:"id"`
	PayMonth       int       `json:"pay_month"`
	PayYear        int       `json:"pay_year"`
	CutoffStart    string    `json:"cutoff_start_date"`
	CutoffEnd      string    `json:"cutoff_end_date"`
	Status         string    `json:"status"`
	TotalEmployees int       `json:"total_employees"`
	TotalGross     int64     `json:"total_gross_paise"`
	TotalDeduct    int64     `json:"total_deductions_paise"`
	TotalNet       int64     `json:"total_net_paise"`
	ProcessedAt    *string   `json:"processed_at"`
	LockedAt       *string   `json:"locked_at"`
	PaidAt         *string   `json:"paid_at"`
}

type ItemView struct {
	ID           *uuid.UUID `json:"id"`
	EmployeeID   uuid.UUID  `json:"employee_id"`
	EmpCode      string     `json:"emp_code"`
	EmployeeName string     `json:"employee_name"`
	ProjectID    *uuid.UUID `json:"project_id,omitempty"`
	ProjectCode  string     `json:"project_code,omitempty"`
	PaidDays     float64    `json:"paid_days"`
	LOPDays      float64    `json:"lop_days"`
	OTMinutes    int        `json:"overtime_minutes"`
	BasisDays    int        `json:"basis_days"`
	Gross        int64      `json:"gross_paise"`
	Deductions   int64      `json:"total_deductions_paise"`
	Net          int64      `json:"net_paise"`
	TDS          int64      `json:"tds_paise"`
	EmployerCost int64      `json:"employer_cost_paise"`
	ArrearsNet   int64      `json:"arrears_net_paise"`
	Status       string     `json:"status"`
	// PayoutStatus is PAYABLE, ON_HOLD or RELEASED; the reason and release details are set once held.
	PayoutStatus  string     `json:"payout_status"`
	HoldReason    string     `json:"hold_reason,omitempty"`
	ReleaseMethod string     `json:"release_method,omitempty"`
	ReleasedAt    *time.Time `json:"released_at,omitempty"`
	ReleasePaid   bool       `json:"release_paid,omitempty"`
	HasPayslip    bool       `json:"has_payslip"`
	Warnings      []string   `json:"warnings"`
	Lines         []LineView `json:"lines,omitempty"`
	// Segments is set when the salary was revised part-way through the month.
	Segments []PaySegment `json:"segments,omitempty"`
	// additive, single-item view only (see PayslipSummary)
	Payments         []PaymentView    `json:"payments,omitempty"`
	RetroAdjustments []RetroBreakdown `json:"retro_adjustments,omitempty"`
}

// Skipped is an employee left out of a run, with the reason.
type Skipped struct {
	EmployeeID uuid.UUID `json:"employee_id"`
	EmpCode    string    `json:"emp_code"`
	Name       string    `json:"employee_name"`
	Reason     string    `json:"reason"`
}

type RunDetail struct {
	Run         *RunView   `json:"run"`
	CutoffStart string     `json:"cutoff_start_date"`
	CutoffEnd   string     `json:"cutoff_end_date"`
	Items       []ItemView `json:"items"`
	Skipped     []Skipped  `json:"skipped"`
	Totals      struct {
		Employees  int   `json:"employees"`
		Gross      int64 `json:"gross_paise"`
		Deductions int64 `json:"deductions_paise"`
		Net        int64 `json:"net_paise"`
		TDS        int64 `json:"tds_paise"`
		Employer   int64 `json:"employer_cost_paise"`
		Held       int   `json:"held_employees"`
		HeldNet    int64 `json:"held_net_paise"`
	} `json:"totals"`
	// Overrides are the manual lines of the run.
	Overrides []ManualRecord `json:"overrides,omitempty"`
}

type PayslipSummary struct {
	ID         uuid.UUID    `json:"id"`
	PayMonth   int          `json:"pay_month"`
	PayYear    int          `json:"pay_year"`
	PaidDays   float64      `json:"paid_days"`
	LOPDays    float64      `json:"lop_days"`
	Gross      int64        `json:"gross_paise"`
	Deductions int64        `json:"total_deductions_paise"`
	Net        int64        `json:"net_paise"`
	HasPDF     bool         `json:"has_pdf"`
	Lines      []LineView   `json:"lines,omitempty"`
	Segments   []PaySegment `json:"segments,omitempty"`
	// additive: present only when payments were recorded or missed attendance is part of this payslip
	Payments         []PaymentView    `json:"payments,omitempty"`
	RetroAdjustments []RetroBreakdown `json:"retro_adjustments,omitempty"`
}

type PresignedFile struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
	Filename  string    `json:"filename"`
}

// ---- calculation pipeline records ------------------------------------------

// CalcLine is one computed pay line of an employee.
type CalcLine struct {
	Code, Name, Type, Note string
	Amount                 int64
	Order                  int
}

// CalcItem is the computed pay of one employee for a period.
type CalcItem struct {
	Emp                    EmpRow
	PaidDays, LOPDays      float64
	OTMinutes, Basis       int
	Gross, Taxable, Deduct int64
	Net, TDS, EmployerCost int64
	Lines                  []CalcLine
	Snapshot               map[string]any
	ArrearsIDs             []uuid.UUID
	ArrearsNet             int64
	Segments               []PaySegment
	Warnings               []string
}

// EmpRow is an employee on the roll during a pay period.
type EmpRow struct {
	ID                                    uuid.UUID
	Code, Name, Gender, State             string
	LocationID                            *uuid.UUID
	DOJ                                   time.Time
	ExitDate                              *time.Time
	Designation, Department, Email        string
	PAN, UAN, ESIC, BankName, Last4, IFSC string
	WeeklyOff                             []int16
	FullDayMin                            int
	ProjectID                             *uuid.UUID
	ProjectCode                           string
}

// StructRow is a salary structure in force, with its components.
type StructRow struct {
	EmployeeID uuid.UUID
	ID         uuid.UUID
	Gross      int64
	From       time.Time // effective_from
	Comps      []StructComp
}

type StructComp struct {
	Code     string
	Amount   int64
	Override *string
}

// AttRecord is one day of an employee's attendance.
type AttRecord struct {
	Emp          uuid.UUID
	Date, Status string
	Worked       int
}

// LeaveRecord is one approved leave day.
type LeaveRecord struct {
	Emp  uuid.UUID
	Date string
	Paid bool
}

// HolidayRecord is a public holiday; Location nil means company-wide.
type HolidayRecord struct {
	Date     string
	Location *uuid.UUID
}

// YTDRecord is an employee's taxable gross and TDS from locked runs earlier in the year.
type YTDRecord struct {
	Emp        uuid.UUID
	Gross, TDS int64
}

// DeclRecord is an employee's tax declaration documents.
type DeclRecord struct {
	Emp              uuid.UUID
	Lines            []DeclLine
	Regime, Status   string
	Declared, Proven []byte
}

// ArrearRecord is a pending arrear.
type ArrearRecord struct {
	ID, Emp                 uuid.UUID
	Kind                    string
	LOP                     float64
	Delta                   int64
	SourceMonth, SourceYear int
}

// Balance is an outstanding amount owed by an employee, FIFO ordered by creation.
type Balance struct {
	ID, Emp uuid.UUID
	Amount  int64
}

// Premium is an employee's monthly group-insurance share.
type Premium struct {
	Emp    uuid.UUID
	Amount int64
}

// Reservation kinds: where a LOAN_DED or ADVANCE_DED reservation lives.
const (
	ReserveLoanSchedule    = "loan_repayment_schedule"
	ReserveFinanceRecovery = "finance_recoveries"
)

// Instalment is a loan instalment or program-advance recovery that can be deducted.
type Instalment struct {
	Kind    string // ReserveLoanSchedule | ReserveFinanceRecovery
	ID, Emp uuid.UUID
	Balance int64
	Advance bool // a salary or programme advance (ADVANCE_DED), not a loan (LOAN_DED)
}

// LockItem is a payroll item read back for payslip generation.
type LockItem struct {
	ID, Emp  uuid.UUID
	Code     string
	PaidDays float64
	LOPDays  float64
	OT       int
	Basis    int
	Gross    int64
	Deduct   int64
	Net      int64
	Snapshot []byte
}

// RunKey identifies an existing run of a period.
type RunKey struct {
	ID     uuid.UUID
	Status string
}

// ArrearView is a pending or applied payroll arrear.
type ArrearView struct {
	ID          uuid.UUID `json:"id"`
	EmployeeID  uuid.UUID `json:"employee_id"`
	EmpCode     string    `json:"emp_code"`
	Name        string    `json:"employee_name"`
	Kind        string    `json:"kind"`
	SourceMonth int       `json:"source_month"`
	SourceYear  int       `json:"source_year"`
	Reason      string    `json:"reason"`
	LOPDelta    float64   `json:"lop_delta"`
	DeltaPaise  int64     `json:"delta_paise"`
	Status      string    `json:"status"`
}

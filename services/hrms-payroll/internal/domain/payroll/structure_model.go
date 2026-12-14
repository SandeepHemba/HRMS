package payroll

import (
	"time"

	"github.com/google/uuid"
)

type ComponentInput struct {
	HeadID          *uuid.UUID `json:"head_id"`
	HeadCode        string     `json:"head_code"`
	AmountPaise     int64      `json:"amount_paise" binding:"min=0,max=10000000000"`
	FormulaOverride *string    `json:"formula_override"`
}

type StructureInput struct {
	EffectiveFrom string           `json:"effective_from" binding:"required"`
	Note          string           `json:"note" binding:"max=300"`
	Components    []ComponentInput `json:"components" binding:"required,min=1,max=60"`
}

type LineView struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	AmountPaise int64  `json:"amount_paise"`
	Note        string `json:"note,omitempty"`
}

type PreviewView struct {
	MonthlyGrossPaise int64      `json:"monthly_gross_paise"`
	MonthlyDedPaise   int64      `json:"monthly_deductions_paise"`
	MonthlyNetPaise   int64      `json:"monthly_net_paise"`
	EmployerPaise     int64      `json:"employer_contribution_paise"`
	AnnualCTCPaise    int64      `json:"annual_ctc_paise"`
	Lines             []LineView `json:"lines"`
	Warnings          []string   `json:"warnings"`
}

type ComponentView struct {
	HeadID          uuid.UUID `json:"head_id"`
	HeadCode        string    `json:"head_code"`
	HeadName        string    `json:"head_name"`
	AmountPaise     int64     `json:"amount_paise"`
	FormulaOverride *string   `json:"formula_override"`
}

type StructureView struct {
	ID                uuid.UUID       `json:"id"`
	EffectiveFrom     string          `json:"effective_from"`
	EffectiveTo       *string         `json:"effective_to"`
	AnnualCTCPaise    int64           `json:"annual_ctc_paise"`
	MonthlyGrossPaise int64           `json:"monthly_gross_paise"`
	MonthlyNetPaise   int64           `json:"monthly_net_paise"`
	Note              *string         `json:"note"`
	Components        []ComponentView `json:"components,omitempty"`
}

type StructureHistory struct {
	EmployeeID uuid.UUID       `json:"employee_id"`
	Current    *StructureView  `json:"current"`
	History    []StructureView `json:"history"`
	Preview    *PreviewView    `json:"preview,omitempty"`
}

// EmpFacts are the employee attributes the calculation depends on.
type EmpFacts struct {
	ID         uuid.UUID
	Code, Name string
	Gender     string
	LocationID *uuid.UUID
	State      string // payroll state, falling back to the company's GST state
	DOJ        time.Time
}

// ProcessedPeriod is a pay period already processed for an employee, used to price a
// backdated revision.
type ProcessedPeriod struct {
	Month, Year, Basis int
	Paid               float64
	Start, End         time.Time // the attendance window of the run
}

type ProfileInput struct {
	PAN         string `json:"pan" binding:"omitempty,len=10"`
	UAN         string `json:"uan" binding:"omitempty,len=12"`
	ESICNo      string `json:"esic_no" binding:"omitempty,min=10,max=17"`
	StateCode   string `json:"state_code" binding:"omitempty,len=2"`
	BankName    string `json:"bank_name" binding:"max=80"`
	BankAccount string `json:"bank_account" binding:"omitempty,min=6,max=20"` // write-only
	IFSC        string `json:"ifsc" binding:"omitempty,len=11"`
}

type ProfileView struct {
	EmployeeID      uuid.UUID `json:"employee_id"`
	PAN             *string   `json:"pan"`
	UAN             *string   `json:"uan"`
	ESICNo          *string   `json:"esic_no"`
	StateCode       *string   `json:"state_code"`
	BankName        *string   `json:"bank_name"`
	BankAccountLast *string   `json:"bank_account_last4"`
	IFSC            *string   `json:"ifsc"`
}

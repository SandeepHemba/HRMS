package finance

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Request and response models. JSON field names and validation tags are the public HTTP
// contract and are unchanged from the pre-refactor service.

type LoanHead struct {
	ID           uuid.UUID `json:"id"`
	Code         string    `json:"code"`
	Name         string    `json:"name"`
	Category     string    `json:"category"`
	MaxAmount    int64     `json:"max_amount_paise"`
	MaxTenure    int       `json:"max_tenure_months"`
	InterestBP   int       `json:"annual_interest_rate_bps"`
	InterestMeth string    `json:"interest_method"`
	MinService   int       `json:"min_service_months"`
	IsActive     bool      `json:"is_active"`
}

type LoanHeadInput struct {
	Code         string `json:"code" binding:"omitempty,max=20"`
	Name         string `json:"name" binding:"required,max=80"`
	Category     string `json:"category" binding:"required,oneof=LOAN SALARY_ADVANCE"`
	MaxAmount    int64  `json:"max_amount_paise" binding:"required,min=1,max=10000000000"`
	MaxTenure    int    `json:"max_tenure_months" binding:"required,min=1,max=120"`
	InterestBP   int    `json:"annual_interest_rate_bps" binding:"min=0,max=6000"`
	InterestMeth string `json:"interest_method" binding:"omitempty,oneof=FLAT REDUCING"`
	MinService   int    `json:"min_service_months" binding:"min=0"`
	IsActive     *bool  `json:"is_active"`
}

type InstallmentView struct {
	No        int    `json:"installment_no"`
	Month     int    `json:"due_month"`
	Year      int    `json:"due_year"`
	Principal int64  `json:"principal_component_paise"`
	Interest  int64  `json:"interest_component_paise"`
	EMI       int64  `json:"emi_paise"`
	Paid      int64  `json:"paid_paise"`
	Status    string `json:"status"`
}

type LoanView struct {
	ID           uuid.UUID `json:"id"`
	EmployeeID   uuid.UUID `json:"employee_id"`
	EmpCode      string    `json:"emp_code"`
	EmployeeName string    `json:"employee_name"`
	HeadID       uuid.UUID `json:"head_id"`
	HeadCode     string    `json:"head_code"`
	HeadName     string    `json:"head_name"`
	Category     string    `json:"category"`
	Requested    int64     `json:"requested_paise"`
	Principal    int64     `json:"principal_paise"`
	InterestBP   int       `json:"interest_rate_bps"`
	InterestMeth string    `json:"interest_method"`
	Tenure       int       `json:"tenure_months"`
	EMI          int64     `json:"emi_amount_paise"`
	TotalPayable int64     `json:"total_payable_paise"`
	Outstanding  int64     `json:"outstanding_paise"`
	// Payoff is what foreclosing today would take (running loans, detail view only).
	Payoff         *int64            `json:"payoff_paise,omitempty"`
	Disbursed      *string           `json:"disbursement_date"`
	StartMonth     *int              `json:"start_deduction_month"`
	StartYear      *int              `json:"start_deduction_year"`
	Reason         *string           `json:"reason"`
	Status         string            `json:"status"`
	SupervisorNote *string           `json:"supervisor_notes"`
	AdminNote      *string           `json:"admin_notes"`
	CreatedAt      string            `json:"created_at"`
	Schedule       []InstallmentView `json:"schedule,omitempty"`
}

type ApplyInput struct {
	HeadID    uuid.UUID `json:"head_id" binding:"required"`
	Principal int64     `json:"principal_paise" binding:"required,min=1,max=10000000000"`
	Tenure    int       `json:"tenure_months" binding:"required,min=1,max=120"`
	Reason    string    `json:"reason" binding:"max=300"`
}

type ReviewIn struct {
	Approve bool   `json:"approve"`
	Notes   string `json:"notes" binding:"max=300"`
}

type AdminLoanDecision struct {
	Approve   bool   `json:"approve"`
	Principal *int64 `json:"principal_paise" binding:"omitempty,min=1,max=10000000000"`
	Tenure    *int   `json:"tenure_months" binding:"omitempty,min=1,max=120"`
	Notes     string `json:"notes" binding:"max=300"`
}

type DisburseInput struct {
	Date       string `json:"disbursement_date"`
	StartMonth int    `json:"start_deduction_month" binding:"omitempty,min=1,max=12"`
	StartYear  int    `json:"start_deduction_year" binding:"omitempty,min=2000,max=2100"`
}

type SkipInput struct {
	Reason string `json:"reason" binding:"required,max=200"`
}

type PrepayInput struct {
	AmountPaise int64  `json:"amount_paise" binding:"min=0,max=10000000000"`
	Foreclose   bool   `json:"foreclose"`
	Note        string `json:"note" binding:"max=200"`
}

type ExpenseHead struct {
	ID        uuid.UUID `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	Type      string    `json:"expense_type"`
	RatePerKm int64     `json:"rate_per_km_paise"`
	Fixed     int64     `json:"fixed_allowance_paise"`
	MaxLimit  int64     `json:"max_limit_paise"`
	NeedsRcpt bool      `json:"requires_receipt"`
	IsActive  bool      `json:"is_active"`
}

type ExpenseHeadInput struct {
	Code      string `json:"code" binding:"omitempty,max=20"`
	Name      string `json:"name" binding:"required,max=80"`
	Type      string `json:"expense_type" binding:"required,oneof=GENERAL_REIMBURSEMENT TRAVEL_ACTUAL TRAVEL_PER_KM TRAVEL_FIXED_ALLOWANCE FOOD MATERIAL_PURCHASE"`
	RatePerKm int64  `json:"rate_per_km_paise" binding:"min=0,max=10000000000"`
	Fixed     int64  `json:"fixed_allowance_paise" binding:"min=0,max=10000000000"`
	MaxLimit  int64  `json:"max_limit_paise" binding:"min=0,max=10000000000"`
	NeedsRcpt bool   `json:"requires_receipt"`
	IsActive  *bool  `json:"is_active"`
}

type AdvanceView struct {
	ID           uuid.UUID `json:"id"`
	EmployeeID   uuid.UUID `json:"employee_id"`
	EmpCode      string    `json:"emp_code"`
	EmployeeName string    `json:"employee_name"`
	Program      string    `json:"program_name"`
	Purpose      *string   `json:"purpose"`
	Requested    int64     `json:"requested_paise"`
	Approved     int64     `json:"approved_paise"`
	Adjusted     int64     `json:"adjusted_paise"`
	Balance      int64     `json:"balance_paise"`
	Status       string    `json:"status"`
	Mode         *string   `json:"settlement_mode"`
	PaymentRef   *string   `json:"payment_ref"`
	SupNotes     *string   `json:"supervisor_notes"`
	AdminNotes   *string   `json:"admin_notes"`
	CreatedAt    string    `json:"created_at"`
}

type AdvanceInput struct {
	Program   string `json:"program_name" binding:"required,max=120"`
	Purpose   string `json:"purpose" binding:"max=300"`
	Requested int64  `json:"requested_paise" binding:"required,min=1,max=10000000000"`
}

type AdvanceDecision struct {
	Approve    bool   `json:"approve"`
	Approved   *int64 `json:"approved_paise" binding:"omitempty,min=1,max=10000000000"`
	PaymentRef string `json:"payment_ref" binding:"max=60"`
	Notes      string `json:"notes" binding:"max=300"`
}

type SettleInput struct {
	Mode string `json:"mode" binding:"required,oneof=REFUND PAYROLL"`
	Note string `json:"note" binding:"max=200"`
}

type ClaimLine struct {
	ID          uuid.UUID `json:"id"`
	HeadID      uuid.UUID `json:"expense_head_id"`
	HeadCode    string    `json:"head_code"`
	HeadName    string    `json:"head_name"`
	HeadType    string    `json:"expense_type"`
	Date        string    `json:"expense_date"`
	Description *string   `json:"description"`
	DistanceKm  *float64  `json:"distance_km"`
	Claimed     int64     `json:"claimed_paise"`
	Approved    int64     `json:"approved_paise"`
	HasReceipt  bool      `json:"has_receipt"`
	Receipt     *string   `json:"receipt_filename"`
}

type ClaimView struct {
	ID           uuid.UUID   `json:"id"`
	No           int         `json:"claim_no"`
	EmployeeID   uuid.UUID   `json:"employee_id"`
	EmpCode      string      `json:"emp_code"`
	EmployeeName string      `json:"employee_name"`
	Title        string      `json:"title"`
	AdvanceID    *uuid.UUID  `json:"program_advance_id"`
	Program      *string     `json:"program_name"`
	Status       string      `json:"status"`
	Claimed      int64       `json:"total_claimed_paise"`
	Approved     int64       `json:"total_approved_paise"`
	Adjusted     int64       `json:"advance_adjusted_paise"`
	NetPayable   int64       `json:"net_payable_paise"`
	PaymentRef   *string     `json:"payment_ref"`
	SupNotes     *string     `json:"supervisor_notes"`
	AdminNotes   *string     `json:"admin_notes"`
	CreatedAt    string      `json:"created_at"`
	Lines        []ClaimLine `json:"lines,omitempty"`
}

type ClaimLineInput struct {
	HeadID      uuid.UUID `json:"expense_head_id" binding:"required"`
	Date        string    `json:"expense_date" binding:"required"`
	Description string    `json:"description" binding:"max=300"`
	DistanceKm  float64   `json:"distance_km" binding:"min=0,max=5000"`
	AmountPaise int64     `json:"amount_paise" binding:"min=0,max=10000000000"`
}

type ClaimInput struct {
	Title     string           `json:"title" binding:"required,max=120"`
	AdvanceID *uuid.UUID       `json:"program_advance_id"`
	Lines     []ClaimLineInput `json:"lines" binding:"required,min=1,max=50,dive"`
}

type LineApproval struct {
	ID       uuid.UUID `json:"id" binding:"required"`
	Approved int64     `json:"approved_paise" binding:"min=0,max=10000000000"`
}

type ClaimReview struct {
	Approve bool           `json:"approve"`
	Notes   string         `json:"notes" binding:"max=300"`
	Lines   []LineApproval `json:"lines" binding:"dive"`
}

type ReimburseInput struct {
	PaymentRef string `json:"payment_ref" binding:"required,max=60"`
}

type ReceiptLink struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
	Filename  string    `json:"filename"`
}

type FnfInput struct {
	EmployeeID             uuid.UUID `json:"employee_id" binding:"required"`
	LastWorkingDay         string    `json:"last_working_day" binding:"required"`
	ExitReason             string    `json:"exit_reason" binding:"required,min=5,max=500"`
	NoticeServedDays       *int      `json:"notice_served_days" binding:"omitempty,min=0,max=365"`
	EncashmentBasis        string    `json:"encashment_basis" binding:"omitempty,oneof=BASIC_26 GROSS_30"`
	ManualAdjustmentPaise  int64     `json:"manual_adjustment_paise"`
	ManualAdjustmentReason string    `json:"manual_adjustment_reason" binding:"max=500"`
}

type FnfView struct {
	ID                     uuid.UUID       `json:"id"`
	EmployeeID             uuid.UUID       `json:"employee_id"`
	EmpCode                string          `json:"emp_code"`
	EmployeeName           string          `json:"employee_name"`
	Designation            string          `json:"designation"`
	DOJ                    string          `json:"doj"`
	Status                 string          `json:"status"`
	LastWorkingDay         string          `json:"last_working_day"`
	ExitReason             string          `json:"exit_reason"`
	EncashmentBasis        string          `json:"encashment_basis"`
	MonthlyGrossPaise      int64           `json:"monthly_gross_paise"`
	MonthlyBasicDAPaise    int64           `json:"monthly_basic_da_paise"`
	RequiredNoticeDays     int             `json:"required_notice_days"`
	NoticeServedDays       int             `json:"notice_served_days"`
	NoticeShortfallDays    int             `json:"notice_shortfall_days"`
	NoticeRecoveryPaise    int64           `json:"notice_recovery_paise"`
	CompletedYears         int             `json:"completed_years"`
	GratuityEligible       bool            `json:"gratuity_eligible"`
	GratuityPaise          int64           `json:"gratuity_paise"`
	LeaveEncashmentDays    float64         `json:"leave_encashment_days"`
	LeaveEncashmentPaise   int64           `json:"leave_encashment_paise"`
	LoanRecoveryPaise      int64           `json:"loan_recovery_paise"`
	AdvanceRecoveryPaise   int64           `json:"advance_recovery_paise"`
	UniformRecoveryPaise   int64           `json:"uniform_recovery_paise"`
	ManualAdjustmentPaise  int64           `json:"manual_adjustment_paise"`
	ManualAdjustmentReason string          `json:"manual_adjustment_reason"`
	TotalEarningsPaise     int64           `json:"total_earnings_paise"`
	TotalRecoveriesPaise   int64           `json:"total_recoveries_paise"`
	NetPayablePaise        int64           `json:"net_payable_paise"`
	Breakdown              json.RawMessage `json:"breakdown"`
	ApprovedAt             *time.Time      `json:"approved_at"`
	SettledAt              *time.Time      `json:"settled_at"`
	HasPDF                 bool            `json:"has_pdf"`
	CreatedAt              time.Time       `json:"created_at"`
}

type FnfLeaveLine struct {
	Code        string  `json:"code"`
	Name        string  `json:"name"`
	BalanceDays float64 `json:"balance_days"`
	MaxDays     float64 `json:"max_encashable_days"`
	Days        float64 `json:"encashed_days"`
	AmountPaise int64   `json:"amount_paise"`
}

type FnfLoanLine struct {
	ID   uuid.UUID `json:"id"`
	Head string    `json:"head"`
	// Advance marks a salary advance, labelled "Advance Recovery" rather than a loan.
	Advance bool `json:"salary_advance,omitempty"`
	// OutstandPaise is what the settlement recovers: principal owed plus interest to the last working day.
	OutstandPaise int64 `json:"outstanding_paise"`
	WaivedPaise   int64 `json:"interest_waived_paise,omitempty"`
}

type FnfAdvanceLine struct {
	Label       string `json:"label"`
	AmountPaise int64  `json:"amount_paise"`
}

type FnfBreakdown struct {
	Leave    []FnfLeaveLine   `json:"leave"`
	Loans    []FnfLoanLine    `json:"loans"`
	Advances []FnfAdvanceLine `json:"advances"`
	Uniform  []FnfAdvanceLine `json:"uniform"`
}

type NoticePolicyView struct {
	DesignationID      uuid.UUID `json:"designation_id"`
	Code               string    `json:"code"`
	Name               string    `json:"name"`
	RequiredNoticeDays int       `json:"required_notice_days"`
	IsDefault          bool      `json:"is_default"`
}

type NoticePolicyInput struct {
	RequiredNoticeDays int `json:"required_notice_days" binding:"min=0,max=365"`
}

type EncashmentRuleView struct {
	LeaveTypeID       uuid.UUID `json:"leave_type_id"`
	Code              string    `json:"code"`
	Name              string    `json:"name"`
	MaxEncashableDays float64   `json:"max_encashable_days"`
}

type EncashmentRuleInput struct {
	MaxEncashableDays float64 `json:"max_encashable_days" binding:"min=0,max=366"`
}

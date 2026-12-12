// Package leave is the domain of leave types, the holiday calendar, applications with
// half-day slots, an append-only balance ledger and scheduled accrual. It holds the
// models, the business rules and the repository contracts; it knows nothing about SQL,
// pgx or HTTP.
package leave

import (
	"time"

	"github.com/google/uuid"
)

// Roles the rules distinguish.
const (
	RoleCompanyAdmin = "COMPANY_ADMIN"
	RoleSupervisor   = "SUPERVISOR"
	RoleEmployee     = "EMPLOYEE"
)

// Half-day selections.
const (
	HalfNone   = "NONE"
	HalfFirst  = "FIRST"
	HalfSecond = "SECOND"
)

// Application statuses.
const (
	StatusPending   = "PENDING"
	StatusApproved  = "APPROVED"
	StatusRejected  = "REJECTED"
	StatusCancelled = "CANCELLED"
)

// Accrual schemes.
const (
	AccrualYearly  = "YEARLY"
	AccrualMonthly = "MONTHLY"
	AccrualNone    = "NONE"
)

// Ledger transaction kinds.
const (
	TxnAccrual = "ACCRUAL"
	TxnCarryIn = "CARRY_IN"
	TxnLapse   = "LAPSE"
	TxnDebit   = "DEBIT"
	TxnCredit  = "CREDIT"
	TxnAdjust  = "ADJUST"
)

// Holiday kinds.
const (
	HolidayPublic   = "PUBLIC"
	HolidayOptional = "OPTIONAL"
)

// Employee statuses that may take leave.
const (
	StatusActive   = "ACTIVE"
	StatusOnNotice = "ON_NOTICE"
)

// Employee is the part of an employee record leave needs.
type Employee struct {
	ID           uuid.UUID
	CompanyID    uuid.UUID
	UserID       uuid.UUID
	EmpCode      string
	FirstName    string
	LastName     string
	Email        *string
	Gender       *string
	Status       string
	ShiftID      *uuid.UUID
	LocationID   *uuid.UUID
	SupervisorID *uuid.UUID
	DOJ          time.Time
}

// TypeSpec holds the editable properties of a leave type.
type TypeSpec struct {
	Code               string
	Name               string
	Paid               bool
	Tracked            bool
	Accrual            string
	AnnualDays         float64
	CarryForwardMax    float64
	HalfDayAllowed     bool
	Gender             *string
	MaxConsecutiveDays *int32
	CountWeeklyOffs    bool
}

// Type is a stored leave type.
type Type struct {
	ID uuid.UUID
	TypeSpec
	Active bool
}

// Application is a leave request.
type Application struct {
	ID           uuid.UUID
	CompanyID    uuid.UUID
	EmployeeID   uuid.UUID
	LeaveTypeID  uuid.UUID
	From, To     time.Time
	Half         string
	Days         float64
	Reason       string
	Status       string
	DecidedAt    *time.Time
	Remarks      *string
	CreatedAt    time.Time
	EmpCode      string
	EmployeeName string
	TypeName     string
	// AppliedByName and DecidedByName are filled on lists: who asked, and who approved, rejected or cancelled.
	AppliedByName, DecidedByName string
}

// NewApplication is the data of a filed request.
type NewApplication struct {
	CompanyID   uuid.UUID
	EmployeeID  uuid.UUID
	LeaveTypeID uuid.UUID
	From, To    time.Time
	Half        string
	Days        float64
	Reason      string
}

// LedgerEntry is one line of the append-only balance ledger.
type LedgerEntry struct {
	CompanyID     uuid.UUID
	EmployeeID    uuid.UUID
	LeaveTypeID   uuid.UUID
	Year          int
	Txn           string
	Period        int
	Qty           float64
	ApplicationID *uuid.UUID
	Note          *string
	CreatedBy     *uuid.UUID
}

// BalanceRow is one leave type's balance for an employee-year.
type BalanceRow struct {
	LeaveTypeID uuid.UUID
	Code        string
	Name        string
	Paid        bool
	Tracked     bool
	Balance     float64
	PendingDays float64
	TakenDays   float64
}

// Holiday is a calendar entry.
type Holiday struct {
	ID           uuid.UUID
	Date         time.Time
	Name         string
	Kind         string
	LocationID   *uuid.UUID
	LocationName *string
}

// AccrualCandidate is one (employee, accruing leave type) pair the accrual job handles.
type AccrualCandidate struct {
	EmployeeID      uuid.UUID
	CompanyID       uuid.UUID
	DOJ             time.Time
	Timezone        string
	LeaveTypeID     uuid.UUID
	Accrual         string
	AnnualDays      float64
	CarryForwardMax float64
}

// AppFilter narrows the application list.
type AppFilter struct {
	Status          string
	EmployeeID      *uuid.UUID
	ScopeSupervisor *uuid.UUID
	From, To        time.Time
}

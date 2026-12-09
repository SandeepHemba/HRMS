package finance

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
)

// EmpInfo is what the approval flows need to know about an employee.
type EmpInfo struct {
	ID         uuid.UUID
	Supervisor *uuid.UUID
	DOJ        time.Time
	Status     string
}

// Installment is one month of an EMI schedule, in paise.
type Installment struct{ Principal, Interest, EMI int64 }

// ScheduleRow is the stored state of one instalment.
type ScheduleRow struct {
	Principal, Interest, EMI, Paid, Reserved int64
	Status                                   string
}

// PendingInstalment is an unpaid instalment and what is still owed on it.
type PendingInstalment struct {
	No   int
	Left int64
}

// LastInstalment is the final instalment of a schedule.
type LastInstalment struct{ Month, Year, No int }

// ReceiptRef locates a stored receipt and the employee it belongs to.
type ReceiptRef struct {
	Key, Name *string
	Employee  uuid.UUID
}

// FnfEmployee is the employee's facts a settlement is calculated from.
type FnfEmployee struct {
	Status          string
	DOJ             time.Time
	DesignationID   uuid.UUID
	UserID          uuid.UUID
	Code, Name      string
	DesignationName string
}

// Salary is the structure in force on a date.
type Salary struct {
	StructureID uuid.UUID
	Gross       int64
}

// LeaveBalance is one encashable leave type's cap and balance.
type LeaveBalance struct {
	Code, Name   string
	Max, Balance float64
}

// LoanBalance is a running loan's outstanding amount; Held means an open payroll run reserves part of it.
type LoanBalance struct {
	FnfLoanLine
	Held bool
}

// RecoveryLine is an amount owed to the company; Held means an open payroll run reserves part of it.
type RecoveryLine struct {
	Label  string
	Amount int64
	Held   bool
}

// FnfWrite is a calculated settlement ready to be stored.
type FnfWrite struct {
	View      FnfView
	LWD       time.Time
	Breakdown []byte
	By        uuid.UUID
}

// Tx is the transactional boundary the finance domain works against. Every method runs inside
// the same tenant transaction; domain.ErrNoRows is returned when a looked-up row is absent.
type Tx interface {
	Audit(ctx context.Context, e domain.AuditEntry) error
	EmployeeByUser(ctx context.Context, userID uuid.UUID) (uuid.UUID, error)
	Employee(ctx context.Context, id uuid.UUID) (EmpInfo, error)
	Supervisor(ctx context.Context, emp uuid.UUID) (*uuid.UUID, error)

	LoanTx
	AdvanceTx
	ClaimTx
	FnfTx
}

// UnitOfWork opens a tenant transaction for the actor and runs fn inside it; it commits when fn
// returns nil and rolls back otherwise.
type UnitOfWork interface {
	Do(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx Tx) error) error
}

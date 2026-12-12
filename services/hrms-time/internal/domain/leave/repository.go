package leave

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
)

// Tx is the set of persistence operations available inside one atomic unit of work.
// Lookups that find nothing return domain.ErrNoRows. Audit entries and outbox events
// written through it commit with the change they describe.
type Tx interface {
	EmployeeByUser(ctx context.Context, userID uuid.UUID) (Employee, error)
	EmployeeByID(ctx context.Context, id uuid.UUID) (Employee, error)
	// EmployeeForUpdate locks the employee row, serialising that employee's leave writes.
	EmployeeForUpdate(ctx context.Context, id uuid.UUID) (Employee, error)
	CompanyTimezone(ctx context.Context, companyID uuid.UUID) (string, error)
	WeeklyOff(ctx context.Context, shiftID uuid.UUID) ([]int16, error)

	ListTypes(ctx context.Context) ([]Type, error)
	GetType(ctx context.Context, id uuid.UUID) (Type, error)
	CreateType(ctx context.Context, companyID uuid.UUID, spec TypeSpec) (Type, error)
	UpdateType(ctx context.Context, id uuid.UUID, spec TypeSpec, active bool) (Type, error)

	ListHolidays(ctx context.Context, from, to time.Time) ([]Holiday, error)
	PublicHolidayDates(ctx context.Context, from, to time.Time, locationID *uuid.UUID) ([]time.Time, error)
	CreateHoliday(ctx context.Context, companyID uuid.UUID, date time.Time, name, kind string, locationID *uuid.UUID) (Holiday, error)
	DeleteHoliday(ctx context.Context, id uuid.UUID) (Holiday, error)

	Balance(ctx context.Context, employeeID, typeID uuid.UUID, year int) (float64, error)
	Balances(ctx context.Context, employeeID uuid.UUID, year int) ([]BalanceRow, error)
	InsertLedger(ctx context.Context, e LedgerEntry) error
	// InsertLedgerOnce writes the entry unless its (employee, type, year, txn, period) key exists and reports how many lines were written.
	InsertLedgerOnce(ctx context.Context, e LedgerEntry) (int, error)

	InsertApplication(ctx context.Context, a NewApplication) (Application, error)
	InsertDay(ctx context.Context, companyID, applicationID, employeeID uuid.UUID, day time.Time, slot int) error
	ApplicationForUpdate(ctx context.Context, id uuid.UUID) (Application, error)
	Decide(ctx context.Context, id uuid.UUID, status string, decidedBy uuid.UUID, remarks string) (Application, error)
	Cancel(ctx context.Context, id uuid.UUID, decidedBy uuid.UUID, remarks string) (Application, error)
	ListApplications(ctx context.Context, f AppFilter) ([]Application, error)
	FullDays(ctx context.Context, applicationID uuid.UUID) ([]time.Time, error)
	DeactivateDays(ctx context.Context, applicationID uuid.UUID) ([]time.Time, error)
	UpsertDaily(ctx context.Context, companyID, employeeID uuid.UUID, date time.Time) error
	DeleteDaily(ctx context.Context, employeeID uuid.UUID, date time.Time) error

	AccrualCandidates(ctx context.Context) ([]AccrualCandidate, error)

	// Notify puts an in-app notification in each user's inbox; Approvers are the users who act on an employee's requests.
	Notify(ctx context.Context, companyID uuid.UUID, users []uuid.UUID, n Notice) error
	Approvers(ctx context.Context, emp Employee) ([]uuid.UUID, error)

	Recipients(ctx context.Context, emp Employee, toEmployee, toSupervisor, toAdmins bool) []string
	Publish(ctx context.Context, companyID uuid.UUID, subject string, payload any) error
	Audit(ctx context.Context, e domain.AuditEntry) error
}

// UnitOfWork runs fn in one transaction. Do scopes it (RLS) to the actor's tenant; what
// names the entity for storage-error messages. System runs it in the system context as
// the SYSTEM actor, for background jobs. An error from fn rolls the transaction back.
type UnitOfWork interface {
	Do(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx Tx) error) error
	System(ctx context.Context, fn func(ctx context.Context, tx Tx) error) error
}

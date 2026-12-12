package attendance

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
	// EmployeeByCode finds an employee of the tenant by employee code (case-insensitive).
	EmployeeByCode(ctx context.Context, code string) (Employee, error)
	EmployeeByID(ctx context.Context, id uuid.UUID) (Employee, error)
	Company(ctx context.Context, id uuid.UUID) (Company, error)
	Shift(ctx context.Context, id uuid.UUID) (Shift, error)
	CapturesGPS(ctx context.Context, locationID uuid.UUID) (bool, error)

	InsertSession(ctx context.Context, s NewSession) (Session, error)
	OpenSession(ctx context.Context, employeeID uuid.UUID) (Session, error)
	OpenSessionForUpdate(ctx context.Context, employeeID uuid.UUID) (Session, error)
	CloseSession(ctx context.Context, c SessionClose) (Session, error)
	MarkSessionAutoAbsent(ctx context.Context, id uuid.UUID) error
	LogAutoAbsent(ctx context.Context, s Session) error
	SessionsOn(ctx context.Context, employeeID uuid.UUID, date time.Time) ([]Session, error)
	CountOverlapping(ctx context.Context, employeeID uuid.UUID, in, out time.Time) (int, error)

	DaySummary(ctx context.Context, employeeID uuid.UUID, date time.Time) (DaySummary, error)
	CountLeaveSlots(ctx context.Context, employeeID uuid.UUID, date time.Time) (int, error)
	UpsertDaily(ctx context.Context, d DailyRecord) error
	// DailyOn returns the roll-up row of one employee-day (domain.ErrNoRows when there is none).
	DailyOn(ctx context.Context, employeeID uuid.UUID, date time.Time) (DailyRecord, error)
	// SaveManualDaily writes a verified manual day; unlike UpsertDaily it always replaces the row.
	SaveManualDaily(ctx context.Context, m ManualDay, workedMin int) error
	// MarkVerified records who verified a day and when, leaving status, times and source as they are.
	MarkVerified(ctx context.Context, employeeID uuid.UUID, date time.Time, by uuid.UUID, note string) error
	// InsertDailyHistory appends to the immutable override history.
	InsertDailyHistory(ctx context.Context, h DailyHistoryEntry) error
	DailyHistory(ctx context.Context, employeeID uuid.UUID, from, to time.Time) ([]DailyHistoryEntry, error)
	DailyRange(ctx context.Context, employeeID uuid.UUID, from, to time.Time) ([]DailyRecord, error)
	TeamDaily(ctx context.Context, f TeamFilter) ([]DailyRecord, error)
	AutoAbsentLog(ctx context.Context, from, to time.Time, scopeSupervisor *uuid.UUID) ([]AutoAbsentEntry, error)

	InsertRegularization(ctx context.Context, r NewRegularization) (Regularization, error)
	RegularizationForUpdate(ctx context.Context, id uuid.UUID) (Regularization, error)
	CancelRegularization(ctx context.Context, id uuid.UUID) (Regularization, error)
	DecideRegularization(ctx context.Context, id uuid.UUID, status string, decidedBy uuid.UUID, remarks string) (Regularization, error)
	InsertRegularizedSession(ctx context.Context, s RegularizedSession) error
	CorrectAutoAbsent(ctx context.Context, correctedBy uuid.UUID, reason string, employeeID uuid.UUID, date time.Time) error
	ListRegularizations(ctx context.Context, f RegFilter) ([]Regularization, error)

	// Pre-approved overtime.
	InsertOTSlot(ctx context.Context, s OTSlot) (OTSlot, error)
	OTSlotByID(ctx context.Context, id uuid.UUID) (OTSlot, error)
	CancelOTSlot(ctx context.Context, id, by uuid.UUID) (bool, error)
	ListOTSlots(ctx context.Context, f OTSlotFilter) ([]OTSlot, error)
	// RestDay reports whether the date is the employee's weekly off or a public holiday.
	RestDay(ctx context.Context, employeeID uuid.UUID, date time.Time) (bool, error)
	// PayrollClosed reports whether a processed, locked or paid run covers the date.
	PayrollClosed(ctx context.Context, date time.Time) (bool, error)

	// Background monitor.
	ClaimReminderSessions(ctx context.Context, limit int) ([]Session, error)
	MarkReminderSent(ctx context.Context, id uuid.UUID) error
	ClaimExpiredSessions(ctx context.Context, limit int) ([]Session, error)

	// Recipients resolves notification addresses for an employee event.
	Recipients(ctx context.Context, emp Employee, toEmployee, toSupervisor, toAdmins bool) []string
	// Publish enqueues an event in the transactional outbox.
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

package employee

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
)

// Tx is the set of persistence operations available inside one tenant-scoped, atomic
// unit of work. Audit entries written through it commit with the change.
type Tx interface {
	// Reference masters. Any error (including "not found") means unknown.
	Designation(ctx context.Context, id uuid.UUID) (Master, error)
	Department(ctx context.Context, id uuid.UUID) (Master, error)
	Location(ctx context.Context, id uuid.UUID) (Master, error)
	Project(ctx context.Context, id uuid.UUID) (ProjectRef, error)
	Shift(ctx context.Context, id uuid.UUID) (Master, error)
	Company(ctx context.Context, id uuid.UUID) (Company, error)
	// SupervisorOf returns the supervisor of an employee (nil for none).
	SupervisorOf(ctx context.Context, id uuid.UUID) (*uuid.UUID, error)
	// NextSeq atomically increments the (company, scope, year) employee-ID counter.
	NextSeq(ctx context.Context, companyID uuid.UUID, scopeKey string, year int32) (int64, error)

	// Employee reads.
	View(ctx context.Context, id uuid.UUID) (View, error)
	Lock(ctx context.Context, id uuid.UUID) (Record, error)
	IDByUser(ctx context.Context, userID uuid.UUID) (uuid.UUID, error)
	List(ctx context.Context, q ListQuery) ([]View, int64, error)
	HasDirectReports(ctx context.Context, id uuid.UUID, activeOnly bool) (bool, error)

	// Employee writes.
	Create(ctx context.Context, n NewEmployee) (View, error)
	Update(ctx context.Context, id uuid.UUID, f Fields) error
	// SetPlacement changes only department, designation, location, project and supervisor.
	SetPlacement(ctx context.Context, id uuid.UUID, p Placement) error
	InsertMovement(ctx context.Context, m NewMovement) error
	Movements(ctx context.Context, employeeID uuid.UUID) ([]Movement, error)
	// HasServiceRecords reports whether attendance, leave, salary or loan records exist for the employee.
	HasServiceRecords(ctx context.Context, id uuid.UUID) (bool, error)
	SetJoiningDate(ctx context.Context, id uuid.UUID, doj time.Time) error
	UpdateUserProfile(ctx context.Context, userID uuid.UUID, fullName string, email, mobile *string) error
	SetUserRole(ctx context.Context, userID uuid.UUID, role string) error
	SetExit(ctx context.Context, id uuid.UUID, status string, exit *time.Time, reason *string) error
	SetUserStatus(ctx context.Context, userID uuid.UUID, status string) error
	SetPassword(ctx context.Context, userID uuid.UUID, hash string) error
	// RevokeSessions revokes every session of the user and returns the session ids.
	RevokeSessions(ctx context.Context, userID uuid.UUID, reason string) ([]string, error)

	// Bulk-import look-ups.
	BulkRefs(ctx context.Context) (*BulkRefs, error)

	Audit(ctx context.Context, e domain.AuditEntry) error
}

// UnitOfWork runs fn in one transaction scoped (RLS) to the actor's tenant. what names the
// entity for storage-error messages. An error from fn rolls the transaction back.
type UnitOfWork interface {
	Do(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx Tx) error) error
}

// SessionStore drops live sessions from the fast session set (Redis).
type SessionStore interface {
	DropSessions(ctx context.Context, sessionIDs ...string) error
}

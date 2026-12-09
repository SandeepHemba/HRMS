package insight

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
)

// SessionRow is the caller's most recent attendance session of the day.
type SessionRow struct {
	CheckInAt  *time.Time
	CheckOutAt *time.Time
	WorkedMin  int
}

// EmployeeFigures are the employee dashboard's money and queue counters.
type EmployeeFigures struct {
	LoanOutstanding     int64
	PendingExpenses     int
	UrgentAnnouncements int
	OpenTickets         int
}

// EmployeeRow, TicketRow and AnnouncementRow are raw search matches.
type EmployeeRow struct {
	ID                                          uuid.UUID
	Code, Name, Designation, Department, Status string
}
type TicketRow struct {
	ID                      uuid.UUID
	Number, Subject, Status string
}
type AnnouncementRow struct {
	ID              uuid.UUID
	Title, Priority string
}

// Tx is the read-only view the dashboards and search work against. Every method runs inside the
// caller's tenant (RLS) transaction, and every "team" or "own" argument narrows the result to the
// caller's scope; nil means the whole company.
type Tx interface {
	EmployeeByUser(ctx context.Context, userID uuid.UUID) (uuid.UUID, error)
	// CompanyToday is the date it is now in the company's time zone.
	CompanyToday(ctx context.Context, now time.Time) (time.Time, error)

	Headcount(ctx context.Context) (Headcount, error)
	Attendance(ctx context.Context, team *uuid.UUID, today time.Time) (AttendanceToday, error)
	AdminApprovals(ctx context.Context) (Approvals, error)
	TeamApprovals(ctx context.Context, supervisor uuid.UUID) (Approvals, error)
	LatestPayroll(ctx context.Context) (*PayrollSummary, error)
	ActiveAppraisal(ctx context.Context, team *uuid.UUID) (*Appraisal, error)

	TodaySession(ctx context.Context, emp uuid.UUID, today time.Time) (*SessionRow, error)
	OnLeave(ctx context.Context, emp uuid.UUID, today time.Time) (bool, error)
	LeaveBalances(ctx context.Context, emp uuid.UUID, year int) ([]LeaveBalance, error)
	EmployeeFigures(ctx context.Context, emp uuid.UUID, now time.Time) (EmployeeFigures, error)

	SearchEmployees(ctx context.Context, team *uuid.UUID, like string, limit int) ([]EmployeeRow, error)
	SearchTickets(ctx context.Context, own *uuid.UUID, like string, limit int) ([]TicketRow, error)
	// SearchAnnouncements: forEmployee nil means an administrator (every active announcement).
	SearchAnnouncements(ctx context.Context, forEmployee *uuid.UUID, now time.Time, like string, limit int) ([]AnnouncementRow, error)
}

// UnitOfWork opens a read-only tenant transaction for the actor.
type UnitOfWork interface {
	Do(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx Tx) error) error
}

package people

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
)

// Tx is the set of persistence operations available inside one atomic, tenant-scoped
// unit of work. Lookups that find nothing return domain.ErrNoRows.
type Tx interface {
	Audit(ctx context.Context, e domain.AuditEntry) error

	// EmployeeByUser resolves the caller's employee profile.
	EmployeeByUser(ctx context.Context, userID uuid.UUID) (uuid.UUID, error)
	// ReportsTo reports whether emp's direct supervisor is me.
	ReportsTo(ctx context.Context, me, emp uuid.UUID) (bool, error)
	EmployeeInCompany(ctx context.Context, id uuid.UUID) (bool, error)
	EmployeeStatus(ctx context.Context, id uuid.UUID) (string, error)
	EmployeeDepartment(ctx context.Context, id uuid.UUID) (*uuid.UUID, error)

	PerformanceTx
	InsuranceTx
	AnnouncementTx
	TicketTx
	DocumentTx
}

// PerformanceTx persists review cycles, goals and reviews.
type PerformanceTx interface {
	ListCycles(ctx context.Context, size, offset int) ([]CycleView, error)
	InsertCycle(ctx context.Context, w CycleWrite, by uuid.UUID) (uuid.UUID, error)
	CycleStatusForUpdate(ctx context.Context, id uuid.UUID) (string, error)
	UpdateCycle(ctx context.Context, id uuid.UUID, w CycleWrite) error
	SetCycleStatus(ctx context.Context, id uuid.UUID, status string) error
	Cycle(ctx context.Context, id uuid.UUID) (CycleView, error)
	CycleWindow(ctx context.Context, id uuid.UUID) (CycleWindow, error)
	// CreateCycleReviews adds one review per working employee for a newly activated cycle.
	CreateCycleReviews(ctx context.Context, cycleID uuid.UUID) error
	// EnsureReviews creates the missing review rows of ACTIVE cycles (idempotent), optionally
	// for one employee or one supervisor's reports.
	EnsureReviews(ctx context.Context, employeeID, supervisorID *uuid.UUID) error

	CycleReviews(ctx context.Context, cycleID uuid.UUID, size, offset int) ([]ReviewView, error)
	TeamReviews(ctx context.Context, cycleID, supervisor uuid.UUID) ([]ReviewView, error)
	EmployeeReviews(ctx context.Context, employeeID uuid.UUID) ([]ReviewView, error)
	Review(ctx context.Context, id uuid.UUID) (ReviewView, error)
	ReviewForUpdate(ctx context.Context, id uuid.UUID) (ReviewState, error)
	ScoreReview(ctx context.Context, id, reviewer uuid.UUID, rating int, comments string, at time.Time) error
	SelfReviewForUpdate(ctx context.Context, cycleID, employeeID uuid.UUID) (id uuid.UUID, status string, err error)
	SubmitSelfReview(ctx context.Context, id uuid.UUID, rating int, comments string, at time.Time) error

	Goals(ctx context.Context, cycleID, employeeID uuid.UUID) ([]GoalView, error)
	GoalWeightUsed(ctx context.Context, cycleID, employeeID uuid.UUID) (int, error)
	InsertGoal(ctx context.Context, g NewGoal) (uuid.UUID, error)
	Goal(ctx context.Context, id uuid.UUID) (GoalView, error)
	GoalForUpdate(ctx context.Context, id uuid.UUID) (GoalState, error)
	UpdateGoal(ctx context.Context, id uuid.UUID, progress int, status string) error
}

// InsuranceTx persists group policies and enrollments.
type InsuranceTx interface {
	ListPolicies(ctx context.Context, size, offset int) ([]PolicyView, error)
	InsertPolicy(ctx context.Context, w PolicyWrite) (uuid.UUID, error)
	UpdatePolicy(ctx context.Context, id uuid.UUID, w PolicyWrite) (bool, error)
	Policy(ctx context.Context, id uuid.UUID) (PolicyView, error)
	// PolicyOpenState returns whether a policy is active and when it ends.
	PolicyOpenState(ctx context.Context, id uuid.UUID) (active bool, validTo time.Time, err error)

	ListEnrollments(ctx context.Context, policy, employee *uuid.UUID, size, offset int) ([]EnrollmentView, error)
	InsertEnrollment(ctx context.Context, n NewEnrollment) (uuid.UUID, error)
	Enrollment(ctx context.Context, id uuid.UUID) (EnrollmentView, error)
	CancelEnrollment(ctx context.Context, id uuid.UUID) (bool, error)
	UpdateNominee(ctx context.Context, id, employeeID uuid.UUID, nominee, relation string, dependents []byte) (bool, error)
}

// AnnouncementTx persists announcements.
type AnnouncementTx interface {
	ListAnnouncements(ctx context.Context, size, offset int) ([]AnnouncementView, error)
	InsertAnnouncement(ctx context.Context, a NewAnnouncement) (uuid.UUID, error)
	UpdateAnnouncement(ctx context.Context, id uuid.UUID, a NewAnnouncement) (bool, error)
	WithdrawAnnouncement(ctx context.Context, id uuid.UUID) (bool, error)
	Announcement(ctx context.Context, id uuid.UUID) (AnnouncementView, error)
	// Feed lists active, unexpired announcements for everyone or the department (all when admin).
	Feed(ctx context.Context, now time.Time, department *uuid.UUID, admin bool, size, offset int) ([]AnnouncementView, error)
}

// TicketTx persists HR support tickets.
type TicketTx interface {
	// NextTicketNumber serialises numbering per company and returns the next sequence number.
	NextTicketNumber(ctx context.Context) (int, error)
	InsertTicket(ctx context.Context, t NewTicket) (uuid.UUID, error)
	ListTickets(ctx context.Context, employee *uuid.UUID, status string, size, offset int) ([]TicketView, error)
	Ticket(ctx context.Context, id uuid.UUID) (TicketView, error)
	TicketMessages(ctx context.Context, id uuid.UUID) ([]MessageView, error)
	InsertTicketMessage(ctx context.Context, id, author uuid.UUID, role, message string) error
	// ApplyReply sets the status after a reply and, for an administrator, claims the ticket if unassigned.
	ApplyReply(ctx context.Context, id uuid.UUID, status string, admin bool, by uuid.UUID) error
	UpdateTicket(ctx context.Context, id uuid.UUID, status, priority string, by uuid.UUID) error
	SetTicketAttachment(ctx context.Context, id uuid.UUID, key string) error
	TicketAttachmentKey(ctx context.Context, id uuid.UUID) (*string, error)
}

// DocumentTx persists the employee document vault.
type DocumentTx interface {
	InsertDocument(ctx context.Context, d NewDocument) error
	Document(ctx context.Context, id uuid.UUID) (DocumentView, error)
	ListDocuments(ctx context.Context, employee *uuid.UUID, verified string, size, offset int) ([]DocumentView, error)
	DocumentRef(ctx context.Context, id uuid.UUID) (key, title string, employee uuid.UUID, err error)
	SetDocumentVerified(ctx context.Context, id uuid.UUID, verified bool, by uuid.UUID) (bool, error)
	OwnDocument(ctx context.Context, id, employee uuid.UUID) (key string, verified bool, err error)
	DeleteDocument(ctx context.Context, id uuid.UUID) error
}

// UnitOfWork runs fn atomically in one tenant (RLS) transaction for the actor. A domain
// error returned by fn rolls the transaction back and is returned unchanged; storage
// errors are mapped to typed domain errors using what as the subject.
type UnitOfWork interface {
	Do(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx Tx) error) error
}

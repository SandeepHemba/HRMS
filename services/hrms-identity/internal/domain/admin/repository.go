package admin

import (
	"context"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
)

// Tx is the persistence available inside one tenant-scoped, atomic unit of work.
// Look-ups that find nothing return domain.ErrNoRows.
type Tx interface {
	ListUsers(ctx context.Context, companyID uuid.UUID, f UserFilter) (items []UserView, total int, err error)
	// LockUser reads a company user FOR UPDATE.
	LockUser(ctx context.Context, id, companyID uuid.UUID) (UserView, error)
	User(ctx context.Context, id uuid.UUID) (UserView, error)
	// CountOtherActiveAdmins counts the company's active administrators except exclude.
	CountOtherActiveAdmins(ctx context.Context, companyID, exclude uuid.UUID) (int, error)
	// CountOpenReports counts the non-exited employees reporting to the user's employee record.
	CountOpenReports(ctx context.Context, userID uuid.UUID) (int, error)
	SetUserRole(ctx context.Context, id uuid.UUID, role string) error
	// ClearLockout resets failed attempts and the lock, reactivating a LOCKED account.
	ClearLockout(ctx context.Context, id uuid.UUID) error
	SetPassword(ctx context.Context, id uuid.UUID, hash string, mustChange bool) error
	ResetTOTP(ctx context.Context, id uuid.UUID) error
	RevokeSessions(ctx context.Context, userID uuid.UUID, reason string) ([]string, error)

	RoleUserCounts(ctx context.Context, companyID uuid.UUID) (map[string]int, error)
	RolePermissions(ctx context.Context) ([]RolePermission, error)

	AuditLogs(ctx context.Context, f AuditFilter) (items []AuditRow, total int, err error)
	AuditFacets(ctx context.Context) (*Facets, error)

	Audit(ctx context.Context, e domain.AuditEntry) error
}

// RolePermission is one row of the role-permission matrix.
type RolePermission struct {
	Role string
	PermissionView
}

// UnitOfWork runs fn in one transaction scoped (RLS) to the actor.
type UnitOfWork interface {
	Do(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx Tx) error) error
}

// SessionStore drops live sessions from the fast session set.
type SessionStore interface {
	DropSessions(ctx context.Context, sessionIDs ...string) error
}

package auth

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/events"
)

// Tx is the persistence available inside one atomic unit of work. Look-ups that may
// legitimately find nothing return (nil, nil); the others return domain.ErrNoRows.
type Tx interface {
	CompanyByCode(ctx context.Context, code string) (*Company, error)
	CompanyByID(ctx context.Context, id uuid.UUID) (Company, error)
	FindUserForLogin(ctx context.Context, f FindUser) (*User, error)
	UserByID(ctx context.Context, id uuid.UUID) (User, error)
	UserByIDForUpdate(ctx context.Context, id uuid.UUID) (User, error)

	RecordLoginFailure(ctx context.Context, id uuid.UUID, maxAttempts, lockSeconds int32) (FailureResult, error)
	RecordLoginSuccess(ctx context.Context, id uuid.UUID) error
	SetPasswordHash(ctx context.Context, id uuid.UUID, hash string) error
	SetPassword(ctx context.Context, id uuid.UUID, hash string, mustChange bool) error
	RecentPasswordHashes(ctx context.Context, userID uuid.UUID, n int) ([]string, error)

	CreateSession(ctx context.Context, s NewSession) error
	SessionByTokenHash(ctx context.Context, hash []byte) (*StoredSession, error)
	RevokeSession(ctx context.Context, id uuid.UUID, reason string) error
	RevokeFamily(ctx context.Context, family uuid.UUID, reason string) ([]string, error)
	RevokeUserSessions(ctx context.Context, userID uuid.UUID, reason string) ([]string, error)
	ClearSessionTOTPPending(ctx context.Context, userID uuid.UUID) error

	SetTOTPSecret(ctx context.Context, id uuid.UUID, enc []byte) error
	EnableTOTP(ctx context.Context, id uuid.UUID) error
	DisableTOTP(ctx context.Context, id uuid.UUID) error

	CountPlatformAdmins(ctx context.Context) (int64, error)
	CreatePlatformAdmin(ctx context.Context, name, email, hash string) (uuid.UUID, error)
	EnqueuePasswordReset(ctx context.Context, companyID *uuid.UUID, ev events.PasswordResetEvent) error

	Audit(ctx context.Context, e domain.AuditEntry) error
}

// UnitOfWork runs fn in one transaction in the given scope (system, platform or tenant).
type UnitOfWork interface {
	Do(ctx context.Context, scope domain.Scope, fn func(ctx context.Context, tx Tx) error) error
}

// Cache is the fast store behind sessions, TOTP replay protection, the password-reset
// codes and the request throttles (Redis in production).
type Cache interface {
	// Sessions: a session is live iff registered.
	PutSession(ctx context.Context, sessionID, userID string, ttl time.Duration) error
	DropSessions(ctx context.Context, sessionIDs ...string) error
	// ClaimTOTP records a code as used; it reports false when it was already used.
	ClaimTOTP(ctx context.Context, userID uuid.UUID, code string) (bool, error)
	// Allow is a fixed-window limiter.
	Allow(ctx context.Context, key string, limit int, window time.Duration) (allowed bool, retryAfter time.Duration, err error)

	// Password-reset one-time codes.
	StoreResetOTP(ctx context.Context, userID uuid.UUID, digest []byte, ttl time.Duration) error
	ResetOTP(ctx context.Context, userID uuid.UUID) (digest []byte, err error) // empty when none
	CountResetAttempt(ctx context.Context, userID uuid.UUID, ttl time.Duration) (int64, error)
	ClearResetAttempts(ctx context.Context, userID uuid.UUID)
	DiscardReset(ctx context.Context, userID uuid.UUID) // code and attempt counter
	ConsumeResetOTP(ctx context.Context, userID uuid.UUID) (found bool, err error)
}

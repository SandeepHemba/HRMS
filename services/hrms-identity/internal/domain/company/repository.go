package company

import (
	"context"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
)

// Tx is the persistence available inside one atomic unit of work. Look-ups that may find
// nothing return (nil, nil) where noted; the others return domain.ErrNoRows.
type Tx interface {
	ExpireDraftsByGSTIN(ctx context.Context, gstin string) ([]ExpiredDraft, error)
	// CreateDraft stores a draft, generating company codes with newCode and retrying on
	// code collisions without aborting the surrounding transaction. A duplicate GSTIN is
	// reported as ErrGSTINTaken.
	CreateDraft(ctx context.Context, d NewDraft, newCode func() (string, error)) (code string, err error)
	// DraftByToken locks the draft for the onboarding token hash; nil when none.
	DraftByToken(ctx context.Context, tokenHash []byte) (*Draft, error)
	// CreateAdmin creates the primary administrator; a taken e-mail/mobile is ErrContactInUse.
	CreateAdmin(ctx context.Context, a NewAdmin) (Admin, error)
	SubmitCompany(ctx context.Context, id uuid.UUID) (Company, error)

	Company(ctx context.Context, id uuid.UUID) (Company, error)
	List(ctx context.Context, status *string, limit, offset int32) ([]Company, error)
	// Decide moves a pending company to status; nil when it is not awaiting approval.
	Decide(ctx context.Context, id uuid.UUID, status string, decidedBy uuid.UUID, reason *string) (*Company, error)
	CompanyAdmin(ctx context.Context, companyID uuid.UUID) (Admin, error)

	Enqueue(ctx context.Context, companyID *uuid.UUID, subject string, payload any) error
	Audit(ctx context.Context, e domain.AuditEntry) error
}

// UnitOfWork runs fn in one transaction in the given scope (system for onboarding,
// the actor's scope for platform review).
type UnitOfWork interface {
	Do(ctx context.Context, scope domain.Scope, fn func(ctx context.Context, tx Tx) error) error
}

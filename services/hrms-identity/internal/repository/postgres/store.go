// Package postgres implements the identity repositories on PostgreSQL. All SQL (raw
// statements and sqlc queries) lives here; every unit of work runs inside a transaction
// scoped to the caller (tenant RLS, platform or system context) so audit and outbox rows
// commit atomically with the change they describe.
package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/audit"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/domain"
	pg "github.com/SandeepHemba/HRMS/shared/platform/postgres"
)

// Store opens scoped transactions.
type Store struct {
	DB *pg.DB
}

// run executes fn in one transaction in the given scope. A non-empty what maps storage
// errors to typed domain errors (not-found, conflicts); with an empty what errors come
// back raw except that "no rows" becomes domain.ErrNoRows, so domain code never sees the driver.
func (s *Store) run(ctx context.Context, scope domain.Scope, what string, fn func(ctx context.Context, tx pgx.Tx, q *db.Queries) error) error {
	var err error
	switch {
	case scope.System:
		err = s.DB.WithSystemTx(ctx, fn)
	case scope.Platform:
		err = s.DB.WithTenantTx(ctx, pg.PlatformTenant(scope.UserID), fn)
	default:
		err = s.DB.WithTenantTx(ctx, pg.TenantFor(*scope.CompanyID, scope.UserID, scope.Role), fn)
	}
	if what != "" {
		return pg.MapDomainError(err, what)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNoRows
	}
	return err
}

// noRows translates the driver's "no rows" into the domain sentinel.
func noRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNoRows
	}
	return err
}

// auditWith writes a domain audit entry through the transaction's queries, applying any
// actor override the entry carries.
func auditWith(ctx context.Context, q *db.Queries, e domain.AuditEntry) error {
	if m := e.Meta; m != nil {
		var meta audit.Meta
		if m.Replace {
			meta = audit.Meta{ActorUserID: m.ActorUserID, ActorRole: m.ActorRole, IP: m.IP, UserAgent: m.UserAgent, RequestID: m.RequestID}
		} else {
			meta = audit.MetaFrom(ctx)
			meta.ActorUserID, meta.ActorRole = m.ActorUserID, m.ActorRole
		}
		ctx = audit.WithMeta(ctx, meta)
	}
	return audit.Record(ctx, q, audit.Entry{CompanyID: e.CompanyID, Action: e.Action, EntityType: e.EntityType, EntityID: e.EntityID,
		Previous: e.Previous, New: e.New, Reason: e.Reason})
}

func ptr[T any](v T) *T { return &v }

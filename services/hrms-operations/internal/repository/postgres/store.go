// Package postgres implements the hrms-operations repositories on PostgreSQL. All SQL
// lives here (parameterised pgx queries). Every unit of work runs inside a tenant-scoped
// (RLS) transaction, so stock balances, the append-only stock ledger, vouchers, audit rows
// and recoveries commit or roll back together.
package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/audit"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	pg "github.com/SandeepHemba/HRMS/shared/platform/postgres"
)

// Store opens transactions.
type Store struct {
	DB *pg.DB
}

// tenantOf mirrors middleware.Principal.Tenant: platform administrators and callers
// without a company get the cross-tenant platform context, everyone else is pinned to
// their company.
func tenantOf(a domain.Actor) pg.Tenant {
	uid := a.UserID
	if a.Role == "PLATFORM_ADMIN" || a.CompanyID == nil {
		return pg.PlatformTenant(&uid)
	}
	return pg.TenantFor(*a.CompanyID, &uid, a.Role)
}

// run executes fn in one tenant transaction and maps storage errors to typed domain
// errors (domain errors pass through unchanged). The actor must belong to a company.
func (s *Store) run(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, b base) error) error {
	if a.CompanyID == nil {
		return domerr.Forbidden("a company context is required")
	}
	cid := *a.CompanyID
	return pg.MapDomainError(s.DB.WithTenantTx(ctx, tenantOf(a), func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
		return fn(ctx, base{tx: tx, q: q, cid: cid})
	}), what)
}

// base is the transaction handle shared by every repository: the open pgx transaction,
// the sqlc queries (audit/outbox) and the tenant's company id.
type base struct {
	tx  pgx.Tx
	q   *db.Queries
	cid uuid.UUID
}

// Audit writes an audit row in the same transaction as the change it describes.
func (b base) Audit(ctx context.Context, e domain.AuditEntry) error {
	return audit.Record(ctx, b.q, audit.Entry{CompanyID: e.CompanyID, Action: e.Action, EntityType: e.EntityType, EntityID: e.EntityID,
		Previous: e.Previous, New: e.New, Reason: e.Reason})
}

// EmployeeByUser resolves the caller's employee profile.
func (b base) EmployeeByUser(ctx context.Context, userID uuid.UUID) (id uuid.UUID, err error) {
	err = b.tx.QueryRow(ctx, `SELECT id FROM employees WHERE user_id = $1`, userID).Scan(&id)
	return id, nr(err)
}

// nr translates the driver's "no rows" error into the domain's.
func nr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNoRows
	}
	return err
}

// collect scans every row into a non-nil slice.
func collect[T any](rows pgx.Rows, err error, scan func(pgx.Row) (T, error)) ([]T, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

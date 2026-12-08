// Package postgres implements the workforce repositories on PostgreSQL. All SQL (raw
// statements and sqlc queries) lives here; every unit of work runs inside a tenant-scoped
// (RLS) transaction so audit rows commit atomically with the change they describe.
package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/audit"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/domain"
	pg "github.com/SandeepHemba/HRMS/shared/platform/postgres"
)

// Store opens tenant-scoped transactions.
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
// errors (domain errors pass through unchanged).
func (s *Store) run(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx pgx.Tx, q *db.Queries) error) error {
	return pg.MapDomainError(s.DB.WithTenantTx(ctx, tenantOf(a), fn), what)
}

// auditWith writes a domain audit entry through the transaction's queries.
func auditWith(ctx context.Context, q *db.Queries, e domain.AuditEntry) error {
	return audit.Record(ctx, q, audit.Entry{CompanyID: e.CompanyID, Action: e.Action, EntityType: e.EntityType, EntityID: e.EntityID,
		Previous: e.Previous, New: e.New, Reason: e.Reason})
}

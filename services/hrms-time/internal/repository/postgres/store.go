// Package postgres implements the hrms-time repositories on PostgreSQL. All SQL (sqlc
// queries) lives here; every unit of work runs inside a tenant-scoped (RLS) or system
// transaction so audit rows and outbox events commit atomically with the change they
// describe.
package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/audit"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/outbox"
	pg "github.com/SandeepHemba/HRMS/shared/platform/postgres"
	recip "github.com/SandeepHemba/HRMS/shared/recipients"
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
// errors (domain errors pass through unchanged).
func (s *Store) run(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, q *db.Queries) error) error {
	return s.runTx(ctx, a, what, func(ctx context.Context, _ pgx.Tx, q *db.Queries) error { return fn(ctx, q) })
}

// runTx is run for the statements written by hand, which need the transaction itself.
func (s *Store) runTx(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx pgx.Tx, q *db.Queries) error) error {
	return pg.MapDomainError(s.DB.WithTenantTx(ctx, tenantOf(a), fn), what)
}

// system executes fn in one system transaction attributed to the SYSTEM actor.
func (s *Store) system(ctx context.Context, fn func(ctx context.Context, q *db.Queries) error) error {
	return s.DB.WithSystemTx(ctx, func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		return fn(audit.WithMeta(ctx, audit.System("")), q)
	})
}

// nr translates the driver's "no rows" error into the domain's.
func nr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNoRows
	}
	return err
}

func auditWith(ctx context.Context, q *db.Queries, e domain.AuditEntry) error {
	return audit.Record(ctx, q, audit.Entry{CompanyID: e.CompanyID, Action: e.Action, EntityType: e.EntityType, EntityID: e.EntityID,
		Previous: e.Previous, New: e.New, Reason: e.Reason})
}

func publish(ctx context.Context, q *db.Queries, companyID uuid.UUID, subject string, payload any) error {
	return outbox.Enqueue(ctx, q, &companyID, subject, payload)
}

// recipients resolves notification addresses; it needs only the employee's identity,
// company and own address.
func recipients(ctx context.Context, q *db.Queries, id, companyID uuid.UUID, email *string, toEmployee, toSupervisor, toAdmins bool) []string {
	return recip.Resolve(ctx, q, db.Employee{ID: id, CompanyID: companyID, Email: email}, toEmployee, toSupervisor, toAdmins)
}

func genderPtr(g *db.Gender) *string {
	if g == nil {
		return nil
	}
	s := string(*g)
	return &s
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

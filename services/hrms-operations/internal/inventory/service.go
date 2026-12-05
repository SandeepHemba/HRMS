// Package inventory holds uniform and stock management: item masters, stores, an
// append-only stock ledger, designation entitlements and employee allocations.
// Queries use pgx directly (as hrms-payroll does); quantities are integers.
package inventory

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/audit"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
	"github.com/SandeepHemba/HRMS/shared/platform/postgres"
)

type Service struct {
	DB  *postgres.DB
	Now func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) tx(ctx context.Context, p middleware.Principal, what string, fn func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error) error {
	if p.CompanyID == nil {
		return httpx.Forbidden("a company context is required")
	}
	cid := *p.CompanyID
	return postgres.MapError(s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
		return fn(ctx, tx, q, cid)
	}), what)
}

func auditLog(ctx context.Context, q *db.Queries, cid uuid.UUID, action, entity, id string, prev, next any, reason string) error {
	return audit.Record(ctx, q, audit.Entry{CompanyID: &cid, Action: action, EntityType: entity, EntityID: id, Previous: prev, New: next, Reason: reason})
}

func parseDate(field, v string) (time.Time, error) {
	t, err := time.Parse("2006-01-02", v)
	if err != nil {
		return t, httpx.Validation(map[string]string{field: "use the format YYYY-MM-DD"})
	}
	return t, nil
}

func employeeOf(ctx context.Context, tx pgx.Tx, p middleware.Principal) (id uuid.UUID, err error) {
	err = tx.QueryRow(ctx, `SELECT id FROM employees WHERE user_id = $1`, p.UserID).Scan(&id)
	if err == pgx.ErrNoRows {
		return uuid.Nil, httpx.Forbidden("no employee profile is linked to this account")
	}
	return id, err
}

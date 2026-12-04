// Package postgres owns the pgx pool and the RLS-enforcing transaction wrapper.
package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SandeepHemba/HRMS/backend/internal/config"
	"github.com/SandeepHemba/HRMS/backend/internal/db"
)

// DB wraps the pool. All tenant data access goes through WithTenantTx / WithSystemTx
// so the RLS context is always set before the first query of a transaction.
type DB struct {
	Pool *pgxpool.Pool
}

func New(ctx context.Context, cfg config.Postgres) (*DB, error) {
	pc, err := pgxpool.ParseConfig(cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("postgres: parse url: %w", err)
	}
	pc.MaxConns = cfg.MaxConns
	pc.MinConns = cfg.MinConns
	pc.MaxConnLifetime = cfg.MaxConnLifetime
	pc.MaxConnIdleTime = cfg.MaxConnIdleTime
	pc.ConnConfig.RuntimeParams["application_name"] = "hrms"
	pool, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		return nil, fmt.Errorf("postgres: new pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("postgres: ping: %w", err)
	}
	return &DB{Pool: pool}, nil
}

func (d *DB) Close() { d.Pool.Close() }

func (d *DB) Ping(ctx context.Context) error { return d.Pool.Ping(ctx) }

// Tenant describes who a transaction runs as. It is written to transaction-local
// GUCs (set_tenant_context) that the RLS policies read.
type Tenant struct {
	CompanyID  *uuid.UUID // nil for platform-level contexts
	UserID     *uuid.UUID
	Role       string
	IsPlatform bool
}

// TenantFor returns a tenant-scoped context for a company user.
func TenantFor(companyID uuid.UUID, userID *uuid.UUID, role string) Tenant {
	return Tenant{CompanyID: &companyID, UserID: userID, Role: role}
}

// PlatformTenant is a cross-tenant context for PLATFORM_ADMIN requests.
func PlatformTenant(userID *uuid.UUID) Tenant {
	return Tenant{UserID: userID, Role: "PLATFORM_ADMIN", IsPlatform: true}
}

// SystemTenant is the cross-tenant context for pre-authentication lookups (login,
// refresh, onboarding) and for background workers. It must only be used by code
// paths that perform their own authorisation; never from a request handler that
// acts on behalf of a tenant user.
func SystemTenant() Tenant { return Tenant{Role: "SYSTEM", IsPlatform: true} }

// WithTenantTx runs fn inside a transaction whose first statement sets the RLS
// context. fn receives sqlc Queries bound to the transaction. The transaction is
// committed iff fn returns nil. A panic in fn rolls back and is re-raised.
func (d *DB) WithTenantTx(ctx context.Context, t Tenant, fn func(ctx context.Context, tx pgx.Tx, q *db.Queries) error) (err error) {
	tx, err := d.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return fmt.Errorf("postgres: begin: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback(context.WithoutCancel(ctx))
			panic(p)
		}
		if err != nil {
			_ = tx.Rollback(context.WithoutCancel(ctx))
		}
	}()

	var role *string
	if t.Role != "" {
		role = &t.Role
	}
	if _, err = tx.Exec(ctx, `SELECT set_tenant_context($1, $2, $3, $4)`, t.CompanyID, t.UserID, role, t.IsPlatform); err != nil {
		return fmt.Errorf("postgres: set tenant context: %w", err)
	}
	if err = fn(ctx, tx, db.New(tx)); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres: commit: %w", err)
	}
	return nil
}

// WithSystemTx is WithTenantTx under SystemTenant().
func (d *DB) WithSystemTx(ctx context.Context, fn func(ctx context.Context, tx pgx.Tx, q *db.Queries) error) error {
	return d.WithTenantTx(ctx, SystemTenant(), fn)
}

// PostgreSQL error classes used by the services.
const (
	CodeUniqueViolation = "23505"
	CodeCheckViolation  = "23514"
	CodeFKViolation     = "23503"
)

// UniqueViolation reports a unique-constraint violation and the violated constraint name.
func UniqueViolation(err error) (constraint string, ok bool) {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == CodeUniqueViolation {
		return pe.ConstraintName, true
	}
	return "", false
}

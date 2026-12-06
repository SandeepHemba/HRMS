// Package payroll is the persistence, orchestration and HTTP layer around the pure
// calculation engine in internal/engine.
//
// Deviation from the other services: queries are written with pgx directly instead of sqlc.
// shared/sqlc.yaml maps NUMERIC to float64, which is unsafe for money, and every money
// column here is BIGINT paise read as int64, so no generated code is needed.
package payroll

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/audit"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
	"github.com/SandeepHemba/HRMS/shared/platform/crypto"
	"github.com/SandeepHemba/HRMS/shared/platform/postgres"
	"github.com/SandeepHemba/HRMS/shared/platform/redis"
)

// ObjectStore is the slice of MinIO the payroll service needs.
type ObjectStore interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
	PresignGet(ctx context.Context, key, filename string) (string, time.Time, error)
}

type Service struct {
	DB     *postgres.DB
	Now    func() time.Time
	Store  ObjectStore
	Cipher *crypto.FieldCipher
	Redis  *redis.Client // drops sessions when a settlement ends an employee's access
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// tx runs fn in the caller's tenant transaction, creating the company's payroll defaults
// on first use, and maps database errors to API errors.
func (s *Service) tx(ctx context.Context, p middleware.Principal, what string, fn func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error) error {
	cid, err := companyOf(p)
	if err != nil {
		return err
	}
	err = s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
		if err := ensureDefaults(ctx, tx, cid); err != nil {
			return err
		}
		return fn(ctx, tx, q, cid)
	})
	return postgres.MapError(err, what)
}

func companyOf(p middleware.Principal) (uuid.UUID, error) {
	if p.CompanyID == nil {
		return uuid.Nil, httpx.Forbidden("a company context is required")
	}
	return *p.CompanyID, nil
}

// auditLog records an immutable audit entry in the same transaction.
func auditLog(ctx context.Context, q *db.Queries, cid uuid.UUID, action, entity, id string, prev, next any, reason string) error {
	return audit.Record(ctx, q, audit.Entry{CompanyID: &cid, Action: action, EntityType: entity, EntityID: id, Previous: prev, New: next, Reason: reason})
}

func jsonb(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("payroll: marshal: %v", err))
	}
	return b
}

// employeeOf resolves the employee row of the signed-in user.
func employeeOf(ctx context.Context, tx pgx.Tx, p middleware.Principal) (id uuid.UUID, err error) {
	err = tx.QueryRow(ctx, `SELECT id FROM employees WHERE user_id = $1`, p.UserID).Scan(&id)
	if err == pgx.ErrNoRows {
		return uuid.Nil, httpx.Forbidden("no employee profile is linked to this account")
	}
	return id, err
}

func monthStart(y, m int) time.Time { return time.Date(y, time.Month(m), 1, 0, 0, 0, 0, time.UTC) }

// financialYear returns "2026-27" for a pay month/year (April starts a year) and its first month.
func financialYear(year, month int) (fy string, start time.Time) {
	y := year
	if month < 4 {
		y--
	}
	return fmt.Sprintf("%d-%02d", y, (y+1)%100), time.Date(y, 4, 1, 0, 0, 0, 0, time.UTC)
}

func itoa(n int) string { return strconv.Itoa(n) }

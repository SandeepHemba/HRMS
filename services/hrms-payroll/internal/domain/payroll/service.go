// Package payroll is the pure domain of salary administration and payroll processing: payroll
// settings, salary heads, statutory configuration, tax slabs, salary fixation, the payroll
// run state machine (DRAFT -> PROCESSED -> LOCKED -> PAID), arrears, payslips and statutory
// exports. It imports no database driver and no HTTP framework; persistence is behind Tx and
// UnitOfWork, and all arithmetic is integer paise delegated to the engine package.
package payroll

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// ObjectStore is the slice of object storage the payroll service needs.
type ObjectStore interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
	PresignGet(ctx context.Context, key, filename string) (string, time.Time, error)
}

// FieldCipher encrypts personal data (bank account numbers) at rest.
type FieldCipher interface {
	Encrypt(plaintext, aad []byte) ([]byte, error)
	Decrypt(blob, aad []byte) ([]byte, error)
}

// Service holds the payroll use cases.
type Service struct {
	UoW    UnitOfWork
	Store  ObjectStore
	Cipher FieldCipher      // nil when no field key is configured
	Render Renderer         // PDF / spreadsheet generators
	Clock  func() time.Time // injectable clock; nil = wall clock
	// Mail sends payslips; nil when no SMTP server is configured. PublicURL is the web application's address.
	Mail      Mailer
	PublicURL string
}

func (s *Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock()
	}
	return time.Now()
}

// do runs fn in a tenant unit of work; the caller must belong to a company. The repository
// seeds the company's payroll defaults on first use.
func (s *Service) do(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx Tx, cid uuid.UUID) error) error {
	if a.CompanyID == nil {
		return domerr.Forbidden("a company context is required")
	}
	cid := *a.CompanyID
	return s.UoW.Do(ctx, a, what, func(ctx context.Context, tx Tx) error { return fn(ctx, tx, cid) })
}

// Audit writes an immutable audit entry in the same transaction.
func audit(ctx context.Context, tx Tx, cid uuid.UUID, action, entity, id string, prev, next any, reason string) error {
	return tx.Audit(ctx, domain.AuditEntry{CompanyID: &cid, Action: action, EntityType: entity, EntityID: id, Previous: prev, New: next, Reason: reason})
}

func parseDate(field, v string) (time.Time, error) {
	t, err := time.Parse("2006-01-02", v)
	if err != nil {
		return t, domerr.Validation(map[string]string{field: "use the format YYYY-MM-DD"})
	}
	return t, nil
}

// FinancialYear returns "2026-27" for a pay month/year (April starts a year) and its first month.
func FinancialYear(year, month int) (fy string, start time.Time) {
	y := year
	if month < 4 {
		y--
	}
	return fmt.Sprintf("%d-%02d", y, (y+1)%100), time.Date(y, 4, 1, 0, 0, 0, 0, time.UTC)
}

func monthStart(y, m int) time.Time { return time.Date(y, time.Month(m), 1, 0, 0, 0, 0, time.UTC) }

func itoa(n int) string { return strconv.Itoa(n) }

func bv(p *bool, d bool) bool {
	if p != nil {
		return *p
	}
	return d
}

func iv(p *int, d int) int {
	if p != nil {
		return *p
	}
	return d
}

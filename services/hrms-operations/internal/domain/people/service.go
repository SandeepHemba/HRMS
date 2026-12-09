// Package people is the pure domain of the employee-facing HR modules: performance
// reviews, group insurance, announcements, HR support tickets and the employee document
// vault. It imports no database driver and no HTTP framework; persistence is behind Tx and
// UnitOfWork, and file storage behind ObjectStore. Money is integer paise.
package people

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// ObjectStore is the slice of object storage (MinIO) the vault and ticket attachments need.
type ObjectStore interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
	Remove(ctx context.Context, key string) error
	PresignGet(ctx context.Context, key, filename string) (string, time.Time, error)
}

// Service holds the people use cases.
type Service struct {
	UoW   UnitOfWork
	Store ObjectStore      // nil when file storage is not configured
	Clock func() time.Time // injectable clock; nil = wall clock
}

func (s *Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock()
	}
	return time.Now()
}

// today is the current calendar day in UTC.
func (s *Service) today() time.Time {
	n := s.now().UTC()
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// do runs fn in a tenant unit of work; the caller must belong to a company.
func (s *Service) do(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx Tx, cid uuid.UUID) error) error {
	if a.CompanyID == nil {
		return domerr.Forbidden("a company context is required")
	}
	cid := *a.CompanyID
	return s.UoW.Do(ctx, a, what, func(ctx context.Context, tx Tx) error { return fn(ctx, tx, cid) })
}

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

func noRows(err error) bool { return errors.Is(err, domain.ErrNoRows) }

// employeeOf resolves the caller's employee profile.
func employeeOf(ctx context.Context, tx Tx, a domain.Actor) (uuid.UUID, error) {
	id, err := tx.EmployeeByUser(ctx, a.UserID)
	if noRows(err) {
		return uuid.Nil, domerr.Forbidden("no employee profile is linked to this account")
	}
	return id, err
}

func clean(s string) string { return strings.TrimSpace(s) }

// nonNil keeps list responses as [] rather than null.
func nonNil[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

// fileTypes lists the upload types accepted for tickets and documents; the content is
// sniffed, not the name.
var fileTypes = map[string]string{".pdf": "application/pdf", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg"}

// MaxFileBytes caps ticket attachments and vault documents.
const MaxFileBytes = 5 << 20

// checkFile validates name, size and leading magic bytes and returns a reader that still
// yields the whole file.
func checkFile(filename string, size int64, r io.Reader) (io.Reader, string, string, error) {
	ext := strings.ToLower(path.Ext(filename))
	want, ok := fileTypes[ext]
	if !ok {
		return nil, "", "", domerr.BadRequest("only PDF, PNG or JPG files are accepted")
	}
	if size <= 0 || size > MaxFileBytes {
		return nil, "", "", domerr.BadRequest("file must be under 5 MB")
	}
	br := bufio.NewReader(r)
	head, _ := br.Peek(512)
	if http.DetectContentType(head) != want {
		return nil, "", "", domerr.BadRequest("the file content does not match a PDF, PNG or JPG file")
	}
	return br, ext, want, nil
}

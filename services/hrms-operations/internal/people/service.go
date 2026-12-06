// Package people holds the employee-facing HR modules: performance reviews, group insurance,
// announcements, HR support tickets and the employee document vault. Queries use pgx directly
// inside the tenant transaction; money is integer paise.
package people

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/audit"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
	"github.com/SandeepHemba/HRMS/shared/platform/postgres"
)

// ObjectStore is the slice of MinIO this package needs.
type ObjectStore interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
	Remove(ctx context.Context, key string) error
	PresignGet(ctx context.Context, key, filename string) (string, time.Time, error)
}

type Service struct {
	DB    *postgres.DB
	Now   func() time.Time
	Store ObjectStore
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

// employeeOf resolves the caller's employee profile.
func employeeOf(ctx context.Context, tx pgx.Tx, p middleware.Principal) (id uuid.UUID, err error) {
	err = tx.QueryRow(ctx, `SELECT id FROM employees WHERE user_id = $1`, p.UserID).Scan(&id)
	if err == pgx.ErrNoRows {
		return uuid.Nil, httpx.Forbidden("no employee profile is linked to this account")
	}
	return id, err
}

// reportsTo reports whether emp's direct supervisor is me (the reporting chain used for team scoring).
func reportsTo(ctx context.Context, tx pgx.Tx, cid, me, emp uuid.UUID) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM employees WHERE company_id=$1 AND id=$2 AND supervisor_id=$3)`, cid, emp, me).Scan(&ok)
	return ok, err
}

func clean(s string) string { return strings.TrimSpace(s) }

// fileTypes lists the upload types accepted for tickets and documents; the content is sniffed, not the name.
var fileTypes = map[string]string{".pdf": "application/pdf", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg"}

const maxFile = 5 << 20

// checkFile validates name, size and leading magic bytes and returns a reader that still yields the whole file.
func checkFile(filename string, size int64, r io.Reader) (io.Reader, string, string, error) {
	ext := strings.ToLower(path.Ext(filename))
	want, ok := fileTypes[ext]
	if !ok {
		return nil, "", "", httpx.BadRequest("only PDF, PNG or JPG files are accepted")
	}
	if size <= 0 || size > maxFile {
		return nil, "", "", httpx.BadRequest("file must be under 5 MB")
	}
	br := bufio.NewReader(r)
	head, _ := br.Peek(512)
	if http.DetectContentType(head) != want {
		return nil, "", "", httpx.BadRequest("the file content does not match a PDF, PNG or JPG file")
	}
	return br, ext, want, nil
}

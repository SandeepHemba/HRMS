// Package finance is the pure domain of employee money flows outside the salary run: loans and
// salary advances with their EMI schedules, per-km and receipt expense claims, program advances
// and full-and-final settlement. It imports no database driver and no HTTP framework; all
// persistence goes through Tx / UnitOfWork so a multi-step action (an approval that adjusts an
// advance, a settlement that closes recoveries and ends an employee's access) commits or rolls
// back as one unit.
package finance

import (
	"context"
	"errors"
	"io"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// ObjectStore is the slice of object storage the finance service needs.
type ObjectStore interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
	PresignGet(ctx context.Context, key, filename string) (string, time.Time, error)
}

// SessionStore drops live sessions when a settlement ends an employee's access.
type SessionStore interface {
	DropSessions(ctx context.Context, sessionIDs ...string) error
}

// Renderer draws the full-and-final statement of account.
type Renderer interface {
	Fnf(company string, v FnfView, bd FnfBreakdown, at time.Time) ([]byte, error)
}

// Service holds the finance use cases.
type Service struct {
	UoW      UnitOfWork
	Store    ObjectStore  // nil when object storage is not configured
	Sessions SessionStore // nil when there is no session store
	Render   Renderer
	Payroll  Payroll          // nil leaves the final salary out of settlements
	Clock    func() time.Time // injectable clock; nil = wall clock
}

func (s *Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock()
	}
	return time.Now()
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

func noRows(err error) bool { return errors.Is(err, domain.ErrNoRows) }

func parseDate(field, v string) (time.Time, error) {
	t, err := time.Parse("2006-01-02", v)
	if err != nil {
		return t, domerr.Validation(map[string]string{field: "use the format YYYY-MM-DD"})
	}
	return t, nil
}

func itoa(n int) string { return strconv.Itoa(n) }

// me resolves the caller's employee profile.
func me(ctx context.Context, tx Tx, a domain.Actor) (uuid.UUID, error) {
	id, err := tx.EmployeeByUser(ctx, a.UserID)
	if noRows(err) {
		return uuid.Nil, domerr.Forbidden("no employee profile is linked to this account")
	}
	return id, err
}

// employee loads what the approval flows need to know about an employee.
func employee(ctx context.Context, tx Tx, id uuid.UUID) (EmpInfo, error) {
	e, err := tx.Employee(ctx, id)
	if noRows(err) {
		return e, domerr.NotFound("employee not found")
	}
	return e, err
}

// Scope narrows a list to the caller's audience: "admin" sees everyone, "mine" the caller's own
// records and "team" the caller's direct reports.
type Scope struct {
	Mode string
	Me   uuid.UUID
	// Project limits a list to the employees of one project (nil: no limit).
	Project *uuid.UUID
}

func scopeOf(ctx context.Context, tx Tx, a domain.Actor, mode string) (Scope, error) {
	if mode == "admin" {
		return Scope{Mode: mode}, nil
	}
	id, err := me(ctx, tx, a)
	return Scope{Mode: mode, Me: id}, err
}

// canSee reports whether the actor may read or act on an employee's records, and whether
// they are that employee's supervisor.
func canSee(ctx context.Context, tx Tx, a domain.Actor, emp uuid.UUID) (ok, supervisor bool, err error) {
	if a.Role == "COMPANY_ADMIN" {
		return true, false, nil
	}
	id, err := me(ctx, tx, a)
	if err != nil {
		return false, false, err
	}
	if id == emp {
		return true, false, nil
	}
	sup, err := tx.Supervisor(ctx, emp)
	if err != nil && !noRows(err) {
		return false, false, err
	}
	if sup != nil && *sup == id && a.Role == "SUPERVISOR" {
		return true, true, nil
	}
	return false, false, nil
}

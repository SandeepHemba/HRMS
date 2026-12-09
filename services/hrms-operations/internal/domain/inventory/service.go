// Package inventory is the pure domain of uniform and stock management: item masters,
// stores, an append-only stock ledger with a non-negative guard, GST vouchers with a party
// ledger, designation entitlements, employee allocations, replacements, damage/loss and
// exchange. It imports no database driver and no HTTP framework; persistence is behind Tx
// and UnitOfWork. Quantities are integers and money is integer paise.
package inventory

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// Service holds the inventory use cases.
type Service struct {
	UoW   UnitOfWork
	Clock func() time.Time // injectable clock; nil = wall clock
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

func parseDate(field, v string) (time.Time, error) {
	t, err := time.Parse("2006-01-02", v)
	if err != nil {
		return t, domerr.Validation(map[string]string{field: "use the format YYYY-MM-DD"})
	}
	return t, nil
}

// date parses an optional date; empty means today (UTC).
func (s *Service) date(v string) (time.Time, error) {
	if v == "" {
		n := s.now()
		return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC), nil
	}
	return parseDate("date", v)
}

func dateRange(from, to string) (f, t *time.Time, err error) {
	if from != "" {
		d, e := parseDate("from_date", from)
		if e != nil {
			return nil, nil, e
		}
		f = &d
	}
	if to != "" {
		d, e := parseDate("to_date", to)
		if e != nil {
			return nil, nil, e
		}
		t = &d
	}
	if f != nil && t != nil && t.Before(*f) {
		return nil, nil, domerr.Validation(map[string]string{"to_date": "must not be before from_date"})
	}
	return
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

func norm(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

func itoa(n int) string { return strconv.Itoa(n) }

// checkItemSize validates the size against the item master and returns the normalised size
// ("" for items without sizes).
func checkItemSize(ctx context.Context, tx Tx, itemID uuid.UUID, size string) (string, error) {
	it, err := tx.ItemSizing(ctx, itemID)
	if err != nil {
		return "", err
	}
	if !it.Active {
		return "", domerr.Conflict("this item is inactive")
	}
	size = strings.ToUpper(strings.TrimSpace(size))
	if !it.Applicable {
		if size != "" {
			return "", domerr.Validation(map[string]string{"size": "this item has no sizes"})
		}
		return "", nil
	}
	for _, z := range it.Sizes {
		if z == size {
			return size, nil
		}
	}
	return "", domerr.Validation(map[string]string{"size": "choose one of: " + strings.Join(it.Sizes, ", ")})
}

// ensureEmployeeParty returns the employee's party, creating it on first use.
func ensureEmployeeParty(ctx context.Context, tx Tx, empID uuid.UUID) (uuid.UUID, error) {
	id, err := tx.PartyForEmployee(ctx, empID)
	if err == nil {
		return id, nil
	}
	if !noRows(err) {
		return id, err
	}
	return tx.CreateEmployeeParty(ctx, empID)
}

// addRecovery queues a salary recovery and audits it.
func addRecovery(ctx context.Context, tx Tx, cid, emp uuid.UUID, source string, sourceID uuid.UUID, amount int64, note string) error {
	id, err := tx.InsertRecovery(ctx, emp, source, sourceID, amount, note)
	if err != nil {
		return err
	}
	return audit(ctx, tx, cid, "inventory.recovery.create", "inv_salary_recoveries", id.String(), nil, map[string]any{"employee_id": emp, "source": source, "amount_paise": amount}, "")
}

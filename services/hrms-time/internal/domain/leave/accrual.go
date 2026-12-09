package leave

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/SandeepHemba/HRMS/shared/domain"
)

// Accrual grants leave and applies year-end carry-forward. Every grant is keyed
// (employee, type, year, txn, period) and written once, so the job is idempotent: it can
// run hourly, on several workers, and catch up after downtime.
type Accrual struct {
	UoW   UnitOfWork
	Clock func() time.Time // nil = wall clock
}

func (a *Accrual) now() time.Time {
	if a.Clock != nil {
		return a.Clock()
	}
	return time.Now()
}

func round(v float64, places int) float64 {
	p := math.Pow10(places)
	return math.Round(v*p) / p
}

// Run processes every active employee and returns the number of new ledger lines.
func (a *Accrual) Run(ctx context.Context) (int, error) {
	var rows []AccrualCandidate
	if err := a.UoW.System(ctx, func(ctx context.Context, tx Tx) error {
		var e error
		rows, e = tx.AccrualCandidates(ctx)
		return e
	}); err != nil {
		return 0, err
	}
	total := 0
	for start := 0; start < len(rows); {
		end := start
		for end < len(rows) && rows[end].CompanyID == rows[start].CompanyID {
			end++
		}
		chunk := rows[start:end]
		start = end
		n := 0
		err := a.UoW.System(ctx, func(ctx context.Context, tx Tx) error {
			n = 0
			for _, r := range chunk {
				c, err := a.employee(ctx, tx, r)
				if err != nil {
					return err
				}
				n += c
			}
			if n > 0 {
				cid := chunk[0].CompanyID
				return tx.Audit(ctx, domain.AuditEntry{CompanyID: &cid, Action: "LEAVE_ACCRUAL_RUN", EntityType: "company", EntityID: cid.String(),
					New: map[string]any{"ledger_entries": n}})
			}
			return nil
		})
		if err != nil {
			return total, fmt.Errorf("company %s: %w", chunk[0].CompanyID, err)
		}
		total += n
	}
	return total, nil
}

func (a *Accrual) employee(ctx context.Context, tx Tx, r AccrualCandidate) (int, error) {
	loc, err := time.LoadLocation(r.Timezone)
	if err != nil {
		loc = time.UTC
	}
	now := a.now().In(loc)
	year, month := now.Year(), int(now.Month())
	doj := r.DOJ
	if dateOnly(doj).After(dateOnly(now)) {
		return 0, nil // not joined yet
	}
	n := 0
	put := func(y int, txn string, period int, qty float64, note string) error {
		if qty == 0 {
			return nil
		}
		c, err := tx.InsertLedgerOnce(ctx, LedgerEntry{CompanyID: r.CompanyID, EmployeeID: r.EmployeeID, LeaveTypeID: r.LeaveTypeID,
			Year: y, Txn: txn, Period: period, Qty: qty, Note: &note})
		n += c
		return err
	}

	// Year-end: lapse what was left of last year and carry the allowed part forward.
	if doj.Year() < year {
		prev, err := tx.Balance(ctx, r.EmployeeID, r.LeaveTypeID, year-1)
		if err != nil {
			return n, err
		}
		if prev > 0 {
			carry := math.Min(prev, r.CarryForwardMax)
			if err := put(year-1, TxnLapse, 0, -prev, fmt.Sprintf("closed for %d", year-1)); err != nil {
				return n, err
			}
			if err := put(year, TxnCarryIn, 0, carry, fmt.Sprintf("carried from %d", year-1)); err != nil {
				return n, err
			}
		}
	}

	switch r.Accrual {
	case AccrualYearly:
		qty := r.AnnualDays
		if doj.Year() == year { // joined this year: pro-rata by whole months, to the nearest half day
			months := 12 - int(doj.Month()) + 1
			qty = math.Round(r.AnnualDays*float64(months)/12*2) / 2
		}
		if err := put(year, TxnAccrual, 0, qty, "annual grant"); err != nil {
			return n, err
		}
	case AccrualMonthly:
		first := 1
		if doj.Year() == year {
			first = int(doj.Month())
		}
		per := round(r.AnnualDays/12, 2)
		for m := first; m <= month; m++ {
			if err := put(year, TxnAccrual, m, per, fmt.Sprintf("monthly accrual %d-%02d", year, m)); err != nil {
				return n, err
			}
		}
	}
	return n, nil
}

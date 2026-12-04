package leave

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/backend/internal/audit"
	"github.com/SandeepHemba/HRMS/backend/internal/db"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/postgres"
)

// Accrual grants leave and applies year-end carry-forward. Every grant is keyed
// (employee, type, year, txn, period) and written with ON CONFLICT DO NOTHING, so the
// job is idempotent: it can run hourly, on several workers, and catch up after downtime.
type Accrual struct {
	DB       *postgres.DB
	Log      *slog.Logger
	Interval time.Duration
	Now      func() time.Time
}

func (a *Accrual) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *Accrual) Run(ctx context.Context) {
	iv := a.Interval
	if iv <= 0 {
		iv = time.Hour
	}
	t := time.NewTicker(iv)
	defer t.Stop()
	for {
		if n, err := a.RunOnce(ctx); err != nil {
			a.Log.ErrorContext(ctx, "leave accrual", "error", err)
		} else if n > 0 {
			a.Log.InfoContext(ctx, "leave accrual", "ledger_entries", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func round(v float64, places int) float64 {
	p := math.Pow10(places)
	return math.Round(v*p) / p
}

// RunOnce processes every active employee and returns the number of new ledger lines.
func (a *Accrual) RunOnce(ctx context.Context) (int, error) {
	var rows []db.ListAccrualCandidatesRow
	if err := a.DB.WithSystemTx(ctx, func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		var e error
		rows, e = q.ListAccrualCandidates(ctx)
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
		err := a.DB.WithSystemTx(ctx, func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
			ctx = audit.WithMeta(ctx, audit.System(""))
			n = 0
			for _, r := range chunk {
				c, err := a.employee(ctx, q, r)
				if err != nil {
					return err
				}
				n += c
			}
			if n > 0 {
				cid := chunk[0].CompanyID
				return audit.Record(ctx, q, audit.Entry{CompanyID: &cid, Action: "LEAVE_ACCRUAL_RUN", EntityType: "company", EntityID: cid.String(),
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

func (a *Accrual) employee(ctx context.Context, q *db.Queries, r db.ListAccrualCandidatesRow) (int, error) {
	loc, err := time.LoadLocation(r.Timezone)
	if err != nil {
		loc = time.UTC
	}
	now := a.now().In(loc)
	year, month := now.Year(), int(now.Month())
	doj := r.Doj
	if dateOnly(doj).After(dateOnly(now)) {
		return 0, nil // not joined yet
	}
	n := 0
	put := func(y int, txn db.LeaveTxn, period int, qty float64, note string) error {
		if qty == 0 {
			return nil
		}
		c, err := q.InsertLedgerOnce(ctx, db.InsertLedgerOnceParams{CompanyID: r.CompanyID, EmployeeID: r.EmployeeID, LeaveTypeID: r.LeaveTypeID,
			Year: int32(y), Txn: txn, Period: int16(period), Qty: qty, Note: &note})
		n += int(c)
		return err
	}

	// Year-end: lapse what was left of last year and carry the allowed part forward.
	if doj.Year() < year {
		prev, err := q.LeaveBalance(ctx, db.LeaveBalanceParams{EmployeeID: r.EmployeeID, LeaveTypeID: r.LeaveTypeID, Year: int32(year - 1)})
		if err != nil {
			return n, err
		}
		if prev > 0 {
			carry := math.Min(prev, r.CarryForwardMax)
			if err := put(year-1, db.LeaveTxnLAPSE, 0, -prev, fmt.Sprintf("closed for %d", year-1)); err != nil {
				return n, err
			}
			if err := put(year, db.LeaveTxnCARRYIN, 0, carry, fmt.Sprintf("carried from %d", year-1)); err != nil {
				return n, err
			}
		}
	}

	switch r.Accrual {
	case db.LeaveAccrualYEARLY:
		qty := r.AnnualDays
		if doj.Year() == year { // joined this year: pro-rata by whole months, to the nearest half day
			months := 12 - int(doj.Month()) + 1
			qty = math.Round(r.AnnualDays*float64(months)/12*2) / 2
		}
		if err := put(year, db.LeaveTxnACCRUAL, 0, qty, "annual grant"); err != nil {
			return n, err
		}
	case db.LeaveAccrualMONTHLY:
		first := 1
		if doj.Year() == year {
			first = int(doj.Month())
		}
		per := round(r.AnnualDays/12, 2)
		for m := first; m <= month; m++ {
			if err := put(year, db.LeaveTxnACCRUAL, m, per, fmt.Sprintf("monthly accrual %d-%02d", year, m)); err != nil {
				return n, err
			}
		}
	}
	return n, nil
}

var _ = uuid.Nil

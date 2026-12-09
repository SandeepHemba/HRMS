package leave

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
)

// accrualTx records the ledger lines the job writes and honours the once-only key.
type accrualTx struct {
	Tx
	cands []AccrualCandidate
	prev  float64
	seen  map[string]bool
	lines []LedgerEntry
}

func (f *accrualTx) AccrualCandidates(context.Context) ([]AccrualCandidate, error) {
	return f.cands, nil
}
func (f *accrualTx) Balance(context.Context, uuid.UUID, uuid.UUID, int) (float64, error) {
	return f.prev, nil
}
func (f *accrualTx) InsertLedgerOnce(_ context.Context, e LedgerEntry) (int, error) {
	k := e.Txn + "/" + string(rune(e.Year)) + "/" + string(rune(e.Period))
	if f.seen[k] {
		return 0, nil
	}
	f.seen[k] = true
	f.lines = append(f.lines, e)
	return 1, nil
}
func (f *accrualTx) Audit(context.Context, domain.AuditEntry) error { return nil }

func sum(lines []LedgerEntry, txn string) (n int, qty float64) {
	for _, l := range lines {
		if l.Txn == txn {
			n++
			qty += l.Qty
		}
	}
	return
}

func runAccrual(t *testing.T, c AccrualCandidate, prev float64, now time.Time) (*accrualTx, int) {
	t.Helper()
	tx := &accrualTx{cands: []AccrualCandidate{c}, prev: prev, seen: map[string]bool{}}
	acc := &Accrual{UoW: fakeUoW{tx: tx}, Clock: func() time.Time { return now }}
	n, err := acc.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return tx, n
}

func cand(accrual string, annual, carry float64, doj time.Time) AccrualCandidate {
	return AccrualCandidate{EmployeeID: uuid.New(), CompanyID: uuid.New(), DOJ: doj, Timezone: "UTC", LeaveTypeID: uuid.New(),
		Accrual: accrual, AnnualDays: annual, CarryForwardMax: carry}
}

func TestYearlyAccrualIsProRataForNewJoiners(t *testing.T) {
	now := time.Date(2026, 3, 11, 9, 0, 0, 0, time.UTC)
	// joined 1 March: 10 of 12 months -> 12 * 10/12 = 10 days
	tx, n := runAccrual(t, cand(AccrualYearly, 12, 0, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)), 0, now)
	if c, q := sum(tx.lines, TxnAccrual); n != 1 || c != 1 || q != 10 {
		t.Fatalf("n=%d lines=%+v", n, tx.lines)
	}
	// joined 1 Oct: 3 of 12 months of 10 days = 2.5 (nearest half day)
	tx, _ = runAccrual(t, cand(AccrualYearly, 10, 0, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)), 0, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if _, q := sum(tx.lines, TxnAccrual); q != 2.5 {
		t.Fatalf("pro-rata = %v", q)
	}
}

func TestMonthlyAccrualCatchesUpToTheCurrentMonth(t *testing.T) {
	now := time.Date(2026, 3, 11, 9, 0, 0, 0, time.UTC)
	tx, n := runAccrual(t, cand(AccrualMonthly, 15, 0, time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC)), 0, now)
	if c, q := sum(tx.lines, TxnAccrual); n != 3 || c != 3 || q != 3.75 { // Jan, Feb, Mar x 1.25
		t.Fatalf("n=%d lines=%+v", n, tx.lines)
	}
}

func TestAccrualIsIdempotent(t *testing.T) {
	now := time.Date(2026, 3, 11, 9, 0, 0, 0, time.UTC)
	tx := &accrualTx{cands: []AccrualCandidate{cand(AccrualMonthly, 12, 0, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC))}, seen: map[string]bool{}}
	acc := &Accrual{UoW: fakeUoW{tx: tx}, Clock: func() time.Time { return now }}
	first, _ := acc.Run(context.Background())
	second, _ := acc.Run(context.Background())
	if first != 3 || second != 0 {
		t.Fatalf("first=%d second=%d", first, second)
	}
}

func TestYearEndCarryForwardIsCapped(t *testing.T) {
	now := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	// 9 days left last year, only 5 may be carried: LAPSE -9, CARRY_IN +5
	tx, _ := runAccrual(t, cand(AccrualYearly, 12, 5, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)), 9, now)
	if _, q := sum(tx.lines, TxnLapse); q != -9 {
		t.Fatalf("lapse=%v lines=%+v", q, tx.lines)
	}
	if _, q := sum(tx.lines, TxnCarryIn); q != 5 {
		t.Fatalf("carry=%v lines=%+v", q, tx.lines)
	}
}

func TestNotYetJoinedAccruesNothing(t *testing.T) {
	now := time.Date(2026, 3, 11, 9, 0, 0, 0, time.UTC)
	_, n := runAccrual(t, cand(AccrualYearly, 12, 0, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)), 0, now)
	if n != 0 {
		t.Fatalf("future joiner accrued %d lines", n)
	}
}

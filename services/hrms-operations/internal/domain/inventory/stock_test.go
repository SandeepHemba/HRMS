package inventory

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domerr"
)

func kindOf(err error) domerr.Kind {
	var e *domerr.Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return 0
}

func TestMoveRejectsNegativeStock(t *testing.T) {
	f, store, item := newFake(), uuid.New(), uuid.New()
	f.storeActive[store] = true
	f.balance[key(store, item, "M")] = 3
	ctx := context.Background()

	err := move(ctx, f, Movement{StoreID: store, ItemID: item, Size: "M", Type: "ISSUE", Qty: -4})
	if kindOf(err) != domerr.KindConflict {
		t.Fatalf("want conflict for over-issue, got %v", err)
	}
	if f.balance[key(store, item, "M")] != 3 || len(f.ledger) != 0 {
		t.Fatalf("a rejected movement must change nothing: balance=%d ledger=%d", f.balance[key(store, item, "M")], len(f.ledger))
	}
	if err := move(ctx, f, Movement{StoreID: store, ItemID: item, Size: "M", Type: "ISSUE", Qty: -3}); err != nil {
		t.Fatalf("draining to exactly zero is allowed: %v", err)
	}
	if f.balance[key(store, item, "M")] != 0 || len(f.ledger) != 1 || f.ledger[0].Qty != -3 {
		t.Fatalf("ledger/balance after issue: %v %v", f.balance, f.ledger)
	}
	if err := move(ctx, f, Movement{StoreID: store, ItemID: item, Size: "M", Type: "RECEIPT", Qty: 5}); err != nil {
		t.Fatal(err)
	}
	if f.balance[key(store, item, "M")] != 5 {
		t.Fatalf("receipt not applied: %v", f.balance)
	}
}

func TestMoveRejectsInactiveStore(t *testing.T) {
	f, store := newFake(), uuid.New()
	f.storeActive[store] = false
	err := move(context.Background(), f, Movement{StoreID: store, ItemID: uuid.New(), Qty: 1})
	if kindOf(err) != domerr.KindConflict || len(f.ledger) != 0 {
		t.Fatalf("inactive store must reject: %v", err)
	}
}

// Concurrent issues against a small balance: the guard must let exactly the available
// units out and never push the balance below zero.
func TestConcurrentIssuesNeverGoNegative(t *testing.T) {
	f, store, item := newFake(), uuid.New(), uuid.New()
	f.storeActive[store] = true
	const stock, attempts = 10, 50
	f.balance[key(store, item, "")] = stock

	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, rejected := 0, 0
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := move(context.Background(), f, Movement{StoreID: store, ItemID: item, Type: "ISSUE", Qty: -1})
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				ok++
			} else if kindOf(err) == domerr.KindConflict {
				rejected++
			}
		}()
	}
	wg.Wait()
	if ok != stock || rejected != attempts-stock {
		t.Fatalf("succeeded=%d rejected=%d, want %d/%d", ok, rejected, stock, attempts-stock)
	}
	if b := f.balance[key(store, item, "")]; b != 0 {
		t.Fatalf("balance = %d, want 0", b)
	}
	if len(f.ledger) != stock {
		t.Fatalf("ledger rows = %d, want %d (rejected moves must not be logged)", len(f.ledger), stock)
	}
}

func TestAdjustRules(t *testing.T) {
	svc := &Service{UoW: fakeUoW{newFake()}}
	if err := svc.Adjust(context.Background(), actor(), AdjustInput{Qty: 0, Reason: "none"}); kindOf(err) != domerr.KindValidation {
		t.Fatalf("zero adjustment must be rejected: %v", err)
	}
	if err := svc.Adjust(context.Background(), actor(), AdjustInput{Qty: 1, Reason: "x", Date: "31/12/2025"}); kindOf(err) != domerr.KindValidation {
		t.Fatalf("bad date must be rejected: %v", err)
	}
}

func TestCompanyContextRequired(t *testing.T) {
	svc := &Service{UoW: fakeUoW{newFake()}}
	a := actor()
	a.CompanyID = nil
	if _, err := svc.ListGroups(context.Background(), a); kindOf(err) != domerr.KindForbidden {
		t.Fatalf("want forbidden without a company, got %v", err)
	}
}

func TestReturnedQty(t *testing.T) {
	st := AllocationState{Qty: 5, Returned: 2}
	for name, c := range map[string]struct {
		ask    int
		n      int
		status string
		bad    bool
	}{
		"everything still out": {0, 3, "RETURNED", false},
		"partial":              {2, 2, "ISSUED", false},
		"exactly the rest":     {3, 3, "RETURNED", false},
		"more than held":       {4, 0, "", true},
		"negative":             {-1, 0, "", true},
	} {
		n, status, err := returnedQty(st, c.ask)
		if c.bad {
			if kindOf(err) != domerr.KindValidation {
				t.Errorf("%s: want validation, got %v", name, err)
			}
			continue
		}
		if err != nil || n != c.n || status != c.status {
			t.Errorf("%s: got %d %s %v", name, n, status, err)
		}
	}
	if _, _, err := returnedQty(AllocationState{Qty: 2, Returned: 2}, 0); err == nil {
		t.Error("an allocation with nothing left cannot be returned")
	}
}

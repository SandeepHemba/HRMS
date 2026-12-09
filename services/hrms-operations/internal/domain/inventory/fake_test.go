package inventory

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
)

// fakeTx is an in-memory Tx for the operations the tests exercise; any other method
// panics on the embedded nil interface, which flags an unexpected persistence call.
type fakeTx struct {
	Tx
	mu sync.Mutex

	companyState string
	parties      map[uuid.UUID]PartyRef
	items        map[uuid.UUID]ItemTax
	storeActive  map[uuid.UUID]bool
	balance      map[string]int
	ledger       []Movement
	counter      map[string]int
	vouchers     []VoucherRecord
	lines        []VoucherLine
	partyLedger  []partyEntry
	audits       []domain.AuditEntry
}

type partyEntry struct {
	Party         uuid.UUID
	Debit, Credit int64
	Narration     string
}

func newFake() *fakeTx {
	return &fakeTx{companyState: "29", parties: map[uuid.UUID]PartyRef{}, items: map[uuid.UUID]ItemTax{}, storeActive: map[uuid.UUID]bool{},
		balance: map[string]int{}, counter: map[string]int{}}
}

func key(store, item uuid.UUID, size string) string {
	return store.String() + "/" + item.String() + "/" + size
}

func (f *fakeTx) Audit(_ context.Context, e domain.AuditEntry) error {
	f.audits = append(f.audits, e)
	return nil
}
func (f *fakeTx) CompanyState(context.Context) (string, error) { return f.companyState, nil }
func (f *fakeTx) PartyRef(_ context.Context, id uuid.UUID) (PartyRef, error) {
	p, ok := f.parties[id]
	if !ok {
		return PartyRef{}, domain.ErrNoRows
	}
	return p, nil
}
func (f *fakeTx) ItemTax(_ context.Context, id uuid.UUID) (ItemTax, error) {
	it, ok := f.items[id]
	if !ok {
		return ItemTax{}, domain.ErrNoRows
	}
	return it, nil
}
func (f *fakeTx) NextVoucherNo(_ context.Context, t string) (int, error) {
	f.counter[t]++
	return f.counter[t], nil
}
func (f *fakeTx) InsertVoucher(_ context.Context, v VoucherRecord) (uuid.UUID, error) {
	f.vouchers = append(f.vouchers, v)
	return uuid.New(), nil
}
func (f *fakeTx) InsertVoucherLine(_ context.Context, _ uuid.UUID, l VoucherLine) error {
	f.lines = append(f.lines, l)
	return nil
}
func (f *fakeTx) InsertPartyLedger(_ context.Context, p, _ uuid.UUID, _ time.Time, debit, credit int64, narration string) error {
	f.partyLedger = append(f.partyLedger, partyEntry{p, debit, credit, narration})
	return nil
}
func (f *fakeTx) StoreActive(_ context.Context, id uuid.UUID) (bool, error) {
	a, ok := f.storeActive[id]
	if !ok {
		return false, domain.ErrNoRows
	}
	return a, nil
}

// DebitStock mirrors the SQL guard: the balance changes only when it stays >= 0, atomically.
func (f *fakeTx) DebitStock(_ context.Context, s, i uuid.UUID, size string, n int) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := key(s, i, size)
	if f.balance[k]-n < 0 {
		return false, nil
	}
	f.balance[k] -= n
	return true, nil
}
func (f *fakeTx) CreditStock(_ context.Context, s, i uuid.UUID, size string, n int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.balance[key(s, i, size)] += n
	return nil
}
func (f *fakeTx) AppendLedger(_ context.Context, m Movement) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ledger = append(f.ledger, m)
	return nil
}

// fakeUoW runs fn against one shared fake, as one transaction would.
type fakeUoW struct{ tx *fakeTx }

func (u fakeUoW) Do(ctx context.Context, _ domain.Actor, _ string, fn func(context.Context, Tx) error) error {
	return fn(ctx, u.tx)
}

func actor() domain.Actor {
	c := uuid.New()
	return domain.Actor{UserID: uuid.New(), CompanyID: &c, Role: "COMPANY_ADMIN"}
}

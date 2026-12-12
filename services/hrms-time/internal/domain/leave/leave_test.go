package leave

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// ---- fakes -----------------------------------------------------------------------

type fakeUoW struct{ tx Tx }

func (f fakeUoW) Do(ctx context.Context, _ domain.Actor, _ string, fn func(context.Context, Tx) error) error {
	return fn(ctx, f.tx)
}
func (f fakeUoW) System(ctx context.Context, fn func(context.Context, Tx) error) error {
	return fn(ctx, f.tx)
}

// fakeTx implements only what the tested paths call; any other call panics on the nil embedded Tx.
type fakeTx struct {
	Tx
	emp       Employee
	typ       Type
	balance   float64
	slotTaken bool
	ledger    []LedgerEntry
	apps      int
	events    []string
	audits    []string
	approvers []uuid.UUID
	notices   map[uuid.UUID][]Notice
	app       Application
}

func (f *fakeTx) Approvers(context.Context, Employee) ([]uuid.UUID, error) { return f.approvers, nil }
func (f *fakeTx) Notify(_ context.Context, _ uuid.UUID, users []uuid.UUID, n Notice) error {
	if f.notices == nil {
		f.notices = map[uuid.UUID][]Notice{}
	}
	for _, u := range users {
		f.notices[u] = append(f.notices[u], n)
	}
	return nil
}
func (f *fakeTx) ApplicationForUpdate(context.Context, uuid.UUID) (Application, error) {
	return f.app, nil
}
func (f *fakeTx) Cancel(context.Context, uuid.UUID, uuid.UUID, string) (Application, error) {
	f.app.Status = StatusCancelled
	return f.app, nil
}
func (f *fakeTx) Decide(_ context.Context, _ uuid.UUID, status string, _ uuid.UUID, _ string) (Application, error) {
	f.app.Status = status
	return f.app, nil
}
func (f *fakeTx) DeactivateDays(context.Context, uuid.UUID) ([]time.Time, error) { return nil, nil }
func (f *fakeTx) FullDays(context.Context, uuid.UUID) ([]time.Time, error)       { return nil, nil }

func (f *fakeTx) EmployeeByUser(context.Context, uuid.UUID) (Employee, error) { return f.emp, nil }
func (f *fakeTx) EmployeeForUpdate(context.Context, uuid.UUID) (Employee, error) {
	return f.emp, nil
}
func (f *fakeTx) GetType(context.Context, uuid.UUID) (Type, error)           { return f.typ, nil }
func (f *fakeTx) CompanyTimezone(context.Context, uuid.UUID) (string, error) { return "UTC", nil }
func (f *fakeTx) PublicHolidayDates(context.Context, time.Time, time.Time, *uuid.UUID) ([]time.Time, error) {
	return nil, nil
}
func (f *fakeTx) WeeklyOff(context.Context, uuid.UUID) ([]int16, error) { return []int16{0}, nil }
func (f *fakeTx) Balance(context.Context, uuid.UUID, uuid.UUID, int) (float64, error) {
	return f.balance, nil
}
func (f *fakeTx) InsertApplication(_ context.Context, a NewApplication) (Application, error) {
	f.apps++
	return Application{ID: uuid.New(), CompanyID: a.CompanyID, EmployeeID: a.EmployeeID, LeaveTypeID: a.LeaveTypeID, From: a.From, To: a.To,
		Half: a.Half, Days: a.Days, Reason: a.Reason, Status: StatusPending}, nil
}
func (f *fakeTx) InsertDay(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, time.Time, int) error {
	if f.slotTaken {
		return ErrSlotTaken()
	}
	return nil
}
func (f *fakeTx) InsertLedger(_ context.Context, e LedgerEntry) error {
	f.ledger = append(f.ledger, e)
	return nil
}
func (f *fakeTx) Recipients(context.Context, Employee, bool, bool, bool) []string {
	return []string{"boss@example.com"}
}
func (f *fakeTx) Publish(_ context.Context, _ uuid.UUID, subject string, _ any) error {
	f.events = append(f.events, subject)
	return nil
}
func (f *fakeTx) Audit(_ context.Context, e domain.AuditEntry) error {
	f.audits = append(f.audits, e.Action)
	return nil
}

func fixture() (*Service, *fakeTx, domain.Actor) {
	cid := uuid.New()
	emp := Employee{ID: uuid.New(), CompanyID: cid, UserID: uuid.New(), Status: StatusActive, DOJ: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)}
	typ := Type{ID: uuid.New(), Active: true, TypeSpec: TypeSpec{Code: "CL", Name: "Casual", Paid: true, Tracked: true, Accrual: AccrualYearly,
		AnnualDays: 12, HalfDayAllowed: true}}
	tx := &fakeTx{emp: emp, typ: typ, balance: 5}
	now := time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC) // a Monday
	svc := &Service{UoW: fakeUoW{tx: tx}, Clock: func() time.Time { return now }}
	return svc, tx, domain.Actor{UserID: emp.UserID, CompanyID: &cid, Role: RoleEmployee}
}

func apply(typ Type, from, to, half string) ApplyInput {
	return ApplyInput{LeaveTypeID: typ.ID, FromDate: from, ToDate: to, HalfDay: half, Reason: "family event"}
}

func detail(t *testing.T, err error, key string) {
	t.Helper()
	de, ok := domerr.As(err)
	if !ok || de.Details[key] == "" {
		t.Fatalf("expected validation error on %q, got %v", key, err)
	}
}

// ---- balance and overlap rules ----------------------------------------------------

func TestApplyReservesBalanceAndNotifies(t *testing.T) {
	svc, tx, a := fixture()
	out, err := svc.Apply(context.Background(), a, apply(tx.typ, "2026-03-03", "2026-03-05", ""))
	if err != nil {
		t.Fatal(err)
	}
	if out.Days != 3 || out.Status != StatusPending {
		t.Fatalf("view: %+v", out)
	}
	if len(tx.ledger) != 1 || tx.ledger[0].Txn != TxnDebit || tx.ledger[0].Qty != -3 {
		t.Fatalf("balance must be reserved with a DEBIT of 3 days: %+v", tx.ledger)
	}
	if len(tx.events) != 1 || len(tx.audits) != 1 || tx.audits[0] != "LEAVE_APPLIED" {
		t.Fatalf("events=%v audits=%v", tx.events, tx.audits)
	}
}

func TestApplyRejectsInsufficientBalance(t *testing.T) {
	svc, tx, a := fixture()
	tx.balance = 2
	_, err := svc.Apply(context.Background(), a, apply(tx.typ, "2026-03-03", "2026-03-05", ""))
	detail(t, err, "leave_type_id")
	if tx.apps != 0 || len(tx.ledger) != 0 {
		t.Fatal("nothing may be written when the balance is short")
	}
	// the exact balance is enough
	tx.balance = 3
	if _, err := svc.Apply(context.Background(), a, apply(tx.typ, "2026-03-03", "2026-03-05", "")); err != nil {
		t.Fatalf("exact balance rejected: %v", err)
	}
}

func TestApplyUntrackedTypeSkipsLedger(t *testing.T) {
	svc, tx, a := fixture()
	tx.typ.Tracked, tx.typ.Accrual = false, AccrualNone
	tx.balance = 0
	if _, err := svc.Apply(context.Background(), a, apply(tx.typ, "2026-03-03", "2026-03-04", "")); err != nil {
		t.Fatal(err)
	}
	if len(tx.ledger) != 0 {
		t.Fatalf("untracked leave must not touch the ledger: %+v", tx.ledger)
	}
}

func TestApplyOverlapIsAConflict(t *testing.T) {
	svc, tx, a := fixture()
	tx.slotTaken = true
	_, err := svc.Apply(context.Background(), a, apply(tx.typ, "2026-03-03", "2026-03-03", ""))
	de, ok := domerr.As(err)
	if !ok || de.Kind != domerr.KindConflict {
		t.Fatalf("want conflict, got %v", err)
	}
}

func TestApplyDateRules(t *testing.T) {
	svc, tx, a := fixture()
	ctx := context.Background()
	cases := []struct {
		name string
		in   ApplyInput
		key  string
	}{
		{"to before from", apply(tx.typ, "2026-03-05", "2026-03-03", ""), "to_date"},
		{"spans two years", apply(tx.typ, "2026-12-30", "2027-01-02", ""), "to_date"},
		{"half day over a range", apply(tx.typ, "2026-03-03", "2026-03-04", HalfFirst), "half_day"},
		{"back-dated beyond 30 days", apply(tx.typ, "2026-01-01", "2026-01-01", ""), "from_date"},
		{"too far in the future", apply(tx.typ, "2027-06-01", "2027-06-01", ""), "to_date"},
		{"bad date", apply(tx.typ, "03/03/2026", "", ""), "from_date"},
		{"only a Sunday", apply(tx.typ, "2026-03-08", "2026-03-08", ""), "from_date"},
	}
	for _, c := range cases {
		_, err := svc.Preview(ctx, a, c.in)
		if de, ok := domerr.As(err); !ok || de.Details[c.key] == "" {
			t.Errorf("%s: expected %q error, got %v", c.name, c.key, err)
		}
	}
	// half days need the type's permission
	tx.typ.HalfDayAllowed = false
	_, err := svc.Preview(ctx, a, apply(tx.typ, "2026-03-03", "2026-03-03", HalfFirst))
	detail(t, err, "half_day")
}

func TestApplyGenderRestrictedType(t *testing.T) {
	svc, tx, a := fixture()
	f := "FEMALE"
	tx.typ.Gender = &f
	_, err := svc.Preview(context.Background(), a, apply(tx.typ, "2026-03-03", "2026-03-03", ""))
	detail(t, err, "leave_type_id")
	tx.emp.Gender = &f
	if _, err := svc.Preview(context.Background(), a, apply(tx.typ, "2026-03-03", "2026-03-03", "")); err != nil {
		t.Fatalf("matching gender rejected: %v", err)
	}
}

func TestPreviewReportsRemaining(t *testing.T) {
	svc, tx, a := fixture()
	p, err := svc.Preview(context.Background(), a, apply(tx.typ, "2026-03-03", "2026-03-04", ""))
	if err != nil {
		t.Fatal(err)
	}
	if p.Days != 2 || p.Balance == nil || *p.Balance != 5 || p.Remaining == nil || *p.Remaining != 3 {
		t.Fatalf("preview: %+v", p)
	}
}

func TestMaxConsecutiveDays(t *testing.T) {
	svc, tx, a := fixture()
	m := int32(2)
	tx.typ.MaxConsecutiveDays = &m
	_, err := svc.Preview(context.Background(), a, apply(tx.typ, "2026-03-03", "2026-03-05", ""))
	detail(t, err, "to_date")
}

// ---- manual adjustments, types and holidays (pure validation) --------------------------

func TestAdjustValidation(t *testing.T) {
	ok := AdjustInput{EmployeeID: uuid.New(), LeaveTypeID: uuid.New(), Year: 2026, Days: 1.25, Reason: "goodwill grant"}
	if _, err := ok.validate(); err != nil {
		t.Fatal(err)
	}
	for name, mut := range map[string]func(*AdjustInput){
		"reason": func(i *AdjustInput) { i.Reason = "no" },
		"year":   func(i *AdjustInput) { i.Year = 1999 },
		"days":   func(i *AdjustInput) { i.Days = 400 },
	} {
		in := ok
		mut(&in)
		if _, err := in.validate(); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	in := ok
	in.Days = 1.005
	if _, err := in.validate(); err == nil {
		t.Error("more than two decimals accepted")
	}
}

func TestTypeInputRules(t *testing.T) {
	yes, no := true, false
	days := 12.0
	good := TypeInput{Code: "cl", Name: "Casual", Paid: &yes, Tracked: &yes, Accrual: AccrualYearly, AnnualDays: &days}
	spec, err := good.resolve(nil)
	if err != nil || spec.Code != "CL" || spec.Accrual != AccrualYearly {
		t.Fatalf("spec=%+v err=%v", spec, err)
	}
	bad := map[string]TypeInput{
		"code":    {Code: "bad code!", Name: "X"},
		"accrual": {Code: "X", Name: "X", Accrual: AccrualMonthly}, // accrues without annual days
		"tracked": {Code: "X", Name: "X", Tracked: &no, Accrual: AccrualYearly, AnnualDays: &days},
	}
	for key, in := range bad {
		_, err := in.resolve(nil)
		if de, ok := domerr.As(err); !ok || de.Details[key] == "" {
			t.Errorf("expected %q error, got %v", key, err)
		}
	}
	// an update keeps the code and the unspecified fields of the stored type
	base := Type{TypeSpec: spec}
	up, err := TypeInput{Name: "Casual leave"}.resolve(&base)
	if err != nil || up.Code != "CL" || up.AnnualDays != 12 || up.Name != "Casual leave" {
		t.Fatalf("update spec=%+v err=%v", up, err)
	}
	if long := strings.Repeat("x", 81); true {
		if _, err := (TypeInput{Code: "X", Name: long}).resolve(nil); err == nil {
			t.Error("over-long name accepted")
		}
	}
}

// ---- in-app notifications ---------------------------------------------------------

func TestNotificationsFollowTheRequest(t *testing.T) {
	svc, tx, owner := fixture()
	sup, admin := uuid.New(), domain.Actor{UserID: uuid.New(), CompanyID: owner.CompanyID, Role: RoleCompanyAdmin}
	tx.approvers = []uuid.UUID{sup}
	if _, err := svc.Apply(context.Background(), owner, apply(tx.typ, "2026-03-03", "2026-03-04", "")); err != nil {
		t.Fatal(err)
	}
	if len(tx.notices[sup]) != 1 || tx.notices[sup][0].Link != LinkApprovals || len(tx.notices[owner.UserID]) != 0 {
		t.Fatalf("applying tells the approver only: %+v", tx.notices)
	}
	pending := Application{ID: uuid.New(), EmployeeID: tx.emp.ID, LeaveTypeID: tx.typ.ID, Days: 2, Status: StatusPending,
		From: time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)}

	tx.notices, tx.app = nil, pending
	if _, err := svc.Decide(context.Background(), admin, pending.ID, false, "short staffed"); err != nil {
		t.Fatal(err)
	}
	got := tx.notices[owner.UserID]
	if len(got) != 1 || got[0].Kind != "LEAVE_REJECTED" || !strings.Contains(got[0].Body, "short staffed") {
		t.Fatalf("rejecting tells the employee why: %+v", tx.notices)
	}

	tx.notices, tx.app = nil, pending
	if _, err := svc.Cancel(context.Background(), admin, pending.ID, "office closed"); err != nil {
		t.Fatal(err)
	}
	if len(tx.notices[owner.UserID]) != 1 || len(tx.notices[sup]) != 1 || len(tx.notices[admin.UserID]) != 0 {
		t.Fatalf("an admin cancellation tells the employee and the supervisor: %+v", tx.notices)
	}
}

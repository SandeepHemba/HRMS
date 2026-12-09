package attendance

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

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
	emp      Employee
	co       Company
	open     *Session
	inserted []NewSession
	closed   []SessionClose
	absent   []uuid.UUID
	daily    []DailyRecord
	events   []string
	audits   []string
}

func (f *fakeTx) EmployeeByUser(context.Context, uuid.UUID) (Employee, error) { return f.emp, nil }
func (f *fakeTx) EmployeeByID(context.Context, uuid.UUID) (Employee, error)   { return f.emp, nil }
func (f *fakeTx) Company(context.Context, uuid.UUID) (Company, error)         { return f.co, nil }
func (f *fakeTx) Shift(context.Context, uuid.UUID) (Shift, error)             { return Shift{}, domain.ErrNoRows }
func (f *fakeTx) CapturesGPS(context.Context, uuid.UUID) (bool, error)        { return true, nil }
func (f *fakeTx) InsertSession(_ context.Context, s NewSession) (Session, error) {
	f.inserted = append(f.inserted, s)
	return Session{ID: uuid.New(), CompanyID: s.CompanyID, EmployeeID: s.EmployeeID, BusinessDate: s.BusinessDate, State: "OPEN",
		CheckInAt: s.CheckInAt, DeadlineAt: s.DeadlineAt, LateMin: s.LateMin}, nil
}
func (f *fakeTx) OpenSessionForUpdate(context.Context, uuid.UUID) (Session, error) {
	if f.open == nil {
		return Session{}, domain.ErrNoRows
	}
	return *f.open, nil
}
func (f *fakeTx) CloseSession(_ context.Context, c SessionClose) (Session, error) {
	f.closed = append(f.closed, c)
	return Session{ID: c.ID, State: "CLOSED", WorkedMin: c.WorkedMin, CheckOutAt: &c.At}, nil
}
func (f *fakeTx) MarkSessionAutoAbsent(_ context.Context, id uuid.UUID) error {
	f.absent = append(f.absent, id)
	return nil
}
func (f *fakeTx) LogAutoAbsent(context.Context, Session) error { return nil }
func (f *fakeTx) DaySummary(context.Context, uuid.UUID, time.Time) (DaySummary, error) {
	return DaySummary{}, nil
}
func (f *fakeTx) CountLeaveSlots(context.Context, uuid.UUID, time.Time) (int, error) { return 0, nil }
func (f *fakeTx) UpsertDaily(_ context.Context, d DailyRecord) error {
	f.daily = append(f.daily, d)
	return nil
}
func (f *fakeTx) Recipients(context.Context, Employee, bool, bool, bool) []string {
	return []string{"x@example.com"}
}
func (f *fakeTx) Publish(_ context.Context, _ uuid.UUID, subject string, _ any) error {
	f.events = append(f.events, subject)
	return nil
}
func (f *fakeTx) Audit(_ context.Context, e domain.AuditEntry) error {
	f.audits = append(f.audits, e.Action)
	return nil
}

func fixture(now time.Time) (*Service, *fakeTx, domain.Actor) {
	cid := uuid.New()
	emp := Employee{ID: uuid.New(), CompanyID: cid, UserID: uuid.New(), Status: StatusActive, DOJ: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)}
	tx := &fakeTx{emp: emp, co: Company{ID: cid, Timezone: "UTC", AutoAbsentHours: 24, CheckoutReminderHours: 12}}
	return &Service{UoW: fakeUoW{tx: tx}, Clock: func() time.Time { return now }}, tx, domain.Actor{UserID: emp.UserID, CompanyID: &cid, Role: RoleEmployee}
}

func kind(t *testing.T, err error) domerr.Kind {
	t.Helper()
	de, ok := domerr.As(err)
	if !ok {
		t.Fatalf("not a typed error: %v", err)
	}
	return de.Kind
}

func TestCheckInSetsDeadlineAndReminderFromCompanyPolicy(t *testing.T) {
	now := time.Date(2026, 3, 11, 9, 0, 0, 0, time.UTC)
	svc, tx, a := fixture(now)
	out, err := svc.CheckIn(context.Background(), a, CheckInput{}, nil, "test-agent")
	if err != nil {
		t.Fatal(err)
	}
	s := tx.inserted[0]
	if !s.DeadlineAt.Equal(now.Add(24*time.Hour)) || !s.ReminderAt.Equal(now.Add(12*time.Hour)) {
		t.Fatalf("deadline=%v reminder=%v", s.DeadlineAt, s.ReminderAt)
	}
	if out.State != "OPEN" || out.BusinessDate != "2026-03-11" || len(tx.audits) != 1 || len(tx.daily) != 1 {
		t.Fatalf("out=%+v audits=%v daily=%v", out, tx.audits, tx.daily)
	}
}

func TestCheckInRecordsGPSOnlyWhenLocationAsks(t *testing.T) {
	now := time.Date(2026, 3, 11, 9, 0, 0, 0, time.UTC)
	svc, tx, a := fixture(now)
	lat, lng := 12.9, 77.6
	loc := uuid.New()
	tx.emp.LocationID = &loc
	if _, err := svc.CheckIn(context.Background(), a, CheckInput{Lat: &lat, Lng: &lng}, nil, ""); err != nil {
		t.Fatal(err)
	}
	if tx.inserted[0].Lat == nil || *tx.inserted[0].Lat != lat {
		t.Fatalf("coordinates dropped: %+v", tx.inserted[0])
	}
	// half a coordinate pair, or out of range, is rejected before storage is touched
	for _, in := range []CheckInput{{Lat: &lat}, {Lat: ptrf(91), Lng: &lng}} {
		if _, err := svc.CheckIn(context.Background(), a, in, nil, ""); kind(t, err) != domerr.KindValidation {
			t.Errorf("input %+v accepted", in)
		}
	}
}

func ptrf(v float64) *float64 { return &v }

func TestCheckOutBeforeDeadlineClosesTheSession(t *testing.T) {
	in := time.Date(2026, 3, 11, 9, 0, 0, 0, time.UTC)
	svc, tx, a := fixture(in.Add(8*time.Hour + 30*time.Minute))
	tx.open = &Session{ID: uuid.New(), CompanyID: tx.emp.CompanyID, EmployeeID: tx.emp.ID, BusinessDate: in, CheckInAt: in, DeadlineAt: in.Add(24 * time.Hour)}
	ip := netip.MustParseAddr("10.0.0.1")
	out, err := svc.CheckOut(context.Background(), a, CheckInput{}, &ip)
	if err != nil {
		t.Fatal(err)
	}
	if out.WorkedMin != 510 || len(tx.closed) != 1 || len(tx.absent) != 0 {
		t.Fatalf("out=%+v closed=%v absent=%v", out, tx.closed, tx.absent)
	}
}

func TestCheckOutAfterDeadlineMarksAutoAbsentAndConflicts(t *testing.T) {
	in := time.Date(2026, 3, 11, 9, 0, 0, 0, time.UTC)
	svc, tx, a := fixture(in.Add(25 * time.Hour))
	tx.open = &Session{ID: uuid.New(), CompanyID: tx.emp.CompanyID, EmployeeID: tx.emp.ID, BusinessDate: in, CheckInAt: in, DeadlineAt: in.Add(24 * time.Hour)}
	_, err := svc.CheckOut(context.Background(), a, CheckInput{}, nil)
	if kind(t, err) != domerr.KindConflict {
		t.Fatalf("want conflict, got %v", err)
	}
	if len(tx.absent) != 1 || len(tx.closed) != 0 || len(tx.events) != 1 {
		t.Fatalf("absent=%v closed=%v events=%v", tx.absent, tx.closed, tx.events)
	}
}

func TestCheckOutWithoutOpenSessionIsAConflict(t *testing.T) {
	svc, _, a := fixture(time.Now())
	_, err := svc.CheckOut(context.Background(), a, CheckInput{}, nil)
	if kind(t, err) != domerr.KindConflict {
		t.Fatalf("got %v", err)
	}
}

func TestEmployeeWithoutAllowedStatusCannotCheckIn(t *testing.T) {
	svc, tx, a := fixture(time.Now())
	tx.emp.Status = "SUSPENDED"
	_, err := svc.CheckIn(context.Background(), a, CheckInput{}, nil, "")
	if kind(t, err) != domerr.KindForbidden {
		t.Fatalf("got %v", err)
	}
	if errors.Is(err, domain.ErrNoRows) {
		t.Fatal("must not leak a storage error")
	}
}

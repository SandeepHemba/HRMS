package attendance

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// teamTx is the in-memory Tx for the supervisor use cases.
type teamTx struct {
	overrideTx
	me, target Employee
	verified   int
	events     []string
	audits     []string
}

func (f *teamTx) EmployeeByUser(context.Context, uuid.UUID) (Employee, error) { return f.me, nil }
func (f *teamTx) EmployeeByID(_ context.Context, id uuid.UUID) (Employee, error) {
	if id == f.target.ID {
		return f.target, nil
	}
	if id == f.me.ID {
		return f.me, nil
	}
	return Employee{}, domain.ErrNoRows
}
func (f *teamTx) Company(context.Context, uuid.UUID) (Company, error) {
	return Company{Timezone: "UTC"}, nil
}
func (f *teamTx) MarkVerified(context.Context, uuid.UUID, time.Time, uuid.UUID, string) error {
	f.verified++
	return nil
}
func (f *teamTx) Recipients(context.Context, Employee, bool, bool, bool) []string {
	return []string{"e@x"}
}
func (f *teamTx) Publish(_ context.Context, _ uuid.UUID, subject string, _ any) error {
	f.events = append(f.events, subject)
	return nil
}
func (f *teamTx) Audit(_ context.Context, e domain.AuditEntry) error {
	f.audits = append(f.audits, e.Action)
	return nil
}

var now = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

func teamFixture() (*Service, *teamTx, domain.Actor) {
	cid := uuid.New()
	sup := Employee{ID: uuid.New(), CompanyID: cid, UserID: uuid.New(), DOJ: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)}
	emp := Employee{ID: uuid.New(), CompanyID: cid, UserID: uuid.New(), SupervisorID: &sup.ID, DOJ: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)}
	tx := &teamTx{me: sup, target: emp}
	return &Service{UoW: fakeUoW{tx: tx}, Clock: func() time.Time { return now }}, tx, domain.Actor{UserID: sup.UserID, CompanyID: &cid, Role: RoleSupervisor}
}

func entry(emp uuid.UUID, date, status string) EntryInput {
	return EntryInput{EmployeeID: emp, BusinessDate: date, Status: status, Reason: "gate register checked"}
}

func TestSupervisorScopeIsDirectReportsOnly(t *testing.T) {
	s, tx, a := teamFixture()
	// someone else's report: indistinguishable from missing
	tx.target.SupervisorID = func() *uuid.UUID { u := uuid.New(); return &u }()
	if _, err := s.EnterDay(context.Background(), a, entry(tx.target.ID, "2026-12-09", DayPresent)); err == nil || err.Error() == "" {
		t.Fatal("a non-report must be rejected")
	} else if _, ok := domerr.As(err); ok {
		t.Fatalf("expected the raw not-found error, got typed %v", err)
	}
	if len(tx.history) != 0 {
		t.Fatal("nothing may be written for a non-report")
	}
	// oneself
	s, tx, a = teamFixture()
	if _, err := s.EnterDay(context.Background(), a, entry(tx.me.ID, "2026-12-09", DayPresent)); kind(t, err) != domerr.KindForbidden {
		t.Fatalf("own attendance: %v", err)
	}
	// a non-supervisor role
	s, tx, a = teamFixture()
	a.Role = RoleCompanyAdmin
	if _, err := s.VerifyDay(context.Background(), a, VerifyInput{EmployeeID: tx.target.ID, BusinessDate: "2026-12-09"}); kind(t, err) != domerr.KindForbidden {
		t.Fatalf("admin on the supervisor endpoint: %v", err)
	}
}

func TestSupervisorWindowBoundaries(t *testing.T) {
	cases := []struct {
		date string
		ok   bool
	}{
		{"2026-12-10", true},  // today
		{"2026-10-26", true},  // exactly 45 days back
		{"2026-10-25", false}, // 46 days back
		{"2026-12-11", false}, // future
		{"2024-12-31", false}, // before the DOJ and far too old
		{"10-12-2026", false}, // malformed
	}
	for _, c := range cases {
		s, tx, a := teamFixture()
		_, err := s.EnterDay(context.Background(), a, entry(tx.target.ID, c.date, DayAbsent))
		if c.ok && err != nil {
			t.Errorf("%s should be accepted: %v", c.date, err)
		}
		if !c.ok && (err == nil || kind(t, err) != domerr.KindValidation) {
			t.Errorf("%s should be a validation error: %v", c.date, err)
		}
	}
	s, tx, a := teamFixture()
	tx.target.DOJ = time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	if _, err := s.EnterDay(context.Background(), a, entry(tx.target.ID, "2026-12-04", DayAbsent)); kind(t, err) != domerr.KindValidation {
		t.Fatalf("before DOJ: %v", err)
	}
}

func TestSupervisorEntryNeedsAReasonAndLogsEverything(t *testing.T) {
	s, tx, a := teamFixture()
	in := entry(tx.target.ID, "2026-12-09", DayPresent)
	in.Reason = "ok"
	if _, err := s.EnterDay(context.Background(), a, in); kind(t, err) != domerr.KindValidation {
		t.Fatalf("short reason: %v", err)
	}
	if len(tx.history)+len(tx.events)+len(tx.audits) != 0 {
		t.Fatal("a rejected entry must write nothing")
	}
	res, err := s.EnterDay(context.Background(), a, entry(tx.target.ID, "2026-12-09", DayHalfDay))
	if err != nil || res.Action != HistoryAdd {
		t.Fatalf("entry: %v %v", res, err)
	}
	if h := tx.history[0]; h.NewSource != SourceSupervisorEntry || h.ActorID != a.UserID || h.NewStatus != DayHalfDay {
		t.Fatalf("history: %+v", h)
	}
	if len(tx.events) != 1 || tx.events[0] != "hrms.attendance.overridden" || len(tx.audits) != 1 || tx.audits[0] != "ATTENDANCE_ADD" {
		t.Fatalf("events/audits: %v %v", tx.events, tx.audits)
	}
}

func TestVerifyKeepsThePunchOrigin(t *testing.T) {
	s, tx, a := teamFixture()
	if _, err := s.VerifyDay(context.Background(), a, VerifyInput{EmployeeID: tx.target.ID, BusinessDate: "2026-12-09"}); kind(t, err) != domerr.KindConflict {
		t.Fatalf("verify with no record must conflict: %v", err)
	}
	in := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	tx.row = &DailyRecord{Status: DayPresent, FirstIn: &in, Source: SourcePunch}
	res, err := s.VerifyDay(context.Background(), a, VerifyInput{EmployeeID: tx.target.ID, BusinessDate: "2026-12-09", Note: "seen on CCTV"})
	if err != nil || res.Action != HistoryVerify {
		t.Fatalf("verify: %v %v", res, err)
	}
	if tx.verified != 1 || len(tx.saved) != 0 {
		t.Fatalf("verify must only mark, not rewrite: verified=%d saved=%d", tx.verified, len(tx.saved))
	}
	if h := tx.history[0]; h.Action != HistoryVerify || h.OldSource != SourcePunch || h.NewSource != SourcePunch || h.OldStatus != DayPresent || h.Reason != "seen on CCTV" {
		t.Fatalf("history: %+v", h)
	}
	if len(tx.events) != 1 || tx.events[0] != "hrms.attendance.verified" || tx.audits[0] != "ATTENDANCE_VERIFIED" {
		t.Fatalf("events/audits: %v %v", tx.events, tx.audits)
	}
	// outside the window
	if _, err := s.VerifyDay(context.Background(), a, VerifyInput{EmployeeID: tx.target.ID, BusinessDate: "2026-10-01"}); kind(t, err) != domerr.KindValidation {
		t.Fatalf("old verify: %v", err)
	}
}

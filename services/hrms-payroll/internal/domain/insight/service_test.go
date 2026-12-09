package insight

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

var (
	cid   = uuid.New()
	now   = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	today = time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
)

func actor(role string) domain.Actor {
	return domain.Actor{UserID: uuid.New(), CompanyID: &cid, Role: role}
}

// fakeTx records the scope every query was called with so the tests can prove who sees what.
type fakeTx struct {
	Tx
	me        uuid.UUID
	noProfile bool

	attTeam, apprTeam, apprisalTeam *uuid.UUID
	empScope, ticketScope, annScope *uuid.UUID
	empCalled, annCalled            bool
	session                         *SessionRow
	onLeave                         bool
	teamSize                        int
}

func (f *fakeTx) EmployeeByUser(context.Context, uuid.UUID) (uuid.UUID, error) {
	if f.noProfile {
		return uuid.Nil, domain.ErrNoRows
	}
	return f.me, nil
}
func (f *fakeTx) CompanyToday(context.Context, time.Time) (time.Time, error) { return today, nil }
func (f *fakeTx) Headcount(context.Context) (Headcount, error)               { return Headcount{Active: 9}, nil }
func (f *fakeTx) Attendance(_ context.Context, team *uuid.UUID, _ time.Time) (AttendanceToday, error) {
	f.attTeam = team
	return AttendanceToday{TotalWorkforce: f.teamSize}, nil
}
func (f *fakeTx) AdminApprovals(context.Context) (Approvals, error) {
	return Approvals{Leaves: 1, Regularizations: 2, Loans: 3, Advances: 4, Expenses: 5, Replacements: 6, OpenTickets: 7}, nil
}
func (f *fakeTx) TeamApprovals(_ context.Context, sup uuid.UUID) (Approvals, error) {
	f.apprTeam = &sup
	return Approvals{Leaves: 1, Regularizations: 1, Loans: 1, Advances: 1, Expenses: 1}, nil
}
func (f *fakeTx) LatestPayroll(context.Context) (*PayrollSummary, error) { return nil, nil }
func (f *fakeTx) ActiveAppraisal(_ context.Context, team *uuid.UUID) (*Appraisal, error) {
	f.apprisalTeam = team
	return nil, nil
}
func (f *fakeTx) TodaySession(context.Context, uuid.UUID, time.Time) (*SessionRow, error) {
	return f.session, nil
}
func (f *fakeTx) OnLeave(context.Context, uuid.UUID, time.Time) (bool, error) { return f.onLeave, nil }
func (f *fakeTx) LeaveBalances(context.Context, uuid.UUID, int) ([]LeaveBalance, error) {
	return []LeaveBalance{}, nil
}
func (f *fakeTx) EmployeeFigures(context.Context, uuid.UUID, time.Time) (EmployeeFigures, error) {
	return EmployeeFigures{LoanOutstanding: 500, OpenTickets: 2}, nil
}
func (f *fakeTx) SearchEmployees(_ context.Context, team *uuid.UUID, _ string, _ int) ([]EmployeeRow, error) {
	f.empCalled, f.empScope = true, team
	return []EmployeeRow{{ID: uuid.New(), Code: "E1", Name: "Asha Rao", Designation: "Engineer", Department: "Tech", Status: "EXITED"}}, nil
}
func (f *fakeTx) SearchTickets(_ context.Context, own *uuid.UUID, _ string, _ int) ([]TicketRow, error) {
	f.ticketScope = own
	return []TicketRow{{ID: uuid.New(), Number: "T-1", Subject: "Laptop", Status: "OPEN"}}, nil
}
func (f *fakeTx) SearchAnnouncements(_ context.Context, forEmp *uuid.UUID, _ time.Time, _ string, _ int) ([]AnnouncementRow, error) {
	f.annCalled, f.annScope = true, forEmp
	return []AnnouncementRow{{ID: uuid.New(), Title: "Fire drill", Priority: "URGENT"}}, nil
}

type uow struct{ tx Tx }

func (u uow) Do(ctx context.Context, _ domain.Actor, _ string, fn func(context.Context, Tx) error) error {
	return fn(ctx, u.tx)
}

func svc(tx Tx) *Service { return &Service{UoW: uow{tx}, Clock: func() time.Time { return now }} }

func kind(err error) domerr.Kind {
	if e, ok := domerr.As(err); ok {
		return e.Kind
	}
	return 0
}

func TestUnknownRolesHaveNoDashboardOrSearch(t *testing.T) {
	ctx := context.Background()
	if _, err := svc(&fakeTx{}).Summary(ctx, actor("PLATFORM_ADMIN")); kind(err) != domerr.KindForbidden {
		t.Errorf("summary: %v", err)
	}
	if _, err := svc(&fakeTx{}).Search(ctx, actor("PLATFORM_ADMIN"), "asha"); kind(err) != domerr.KindForbidden {
		t.Errorf("search: %v", err)
	}
}

func TestAdminSummaryTotalsEveryQueue(t *testing.T) {
	out, err := svc(&fakeTx{}).Summary(context.Background(), actor(RoleAdmin))
	if err != nil || out.Approvals.Total != 28 || out.Headcount.Active != 9 || out.AsOf != "2026-12-09" || out.Role != RoleAdmin {
		t.Fatalf("%+v %v", out, err)
	}
}

func TestSupervisorSummaryIsScopedToTheirTeam(t *testing.T) {
	tx := &fakeTx{me: uuid.New(), teamSize: 4}
	out, err := svc(tx).Summary(context.Background(), actor(RoleSupervisor))
	if err != nil {
		t.Fatal(err)
	}
	if tx.attTeam == nil || *tx.attTeam != tx.me || tx.apprTeam == nil || *tx.apprTeam != tx.me || tx.apprisalTeam == nil || *tx.apprisalTeam != tx.me {
		t.Fatalf("every supervisor query must carry the supervisor's id: %v %v %v", tx.attTeam, tx.apprTeam, tx.apprisalTeam)
	}
	if out.TeamSize == nil || *out.TeamSize != 4 || out.Approvals.Total != 5 || out.Headcount != nil || out.Payroll != nil {
		t.Fatalf("a supervisor sees the team, never company-wide figures: %+v", out)
	}
}

func TestEmployeeNeedsAProfile(t *testing.T) {
	tx := &fakeTx{noProfile: true}
	if _, err := svc(tx).Summary(context.Background(), actor(RoleEmployee)); kind(err) != domerr.KindForbidden {
		t.Fatalf("%v", err)
	}
}

func TestEmployeeCheckInStates(t *testing.T) {
	in := now.Add(-90 * time.Minute)
	out := now.Add(-time.Minute)
	for name, c := range map[string]struct {
		tx    *fakeTx
		state string
		el    int64
	}{
		"none":        {&fakeTx{me: uuid.New()}, "NOT_CHECKED_IN", 0},
		"on leave":    {&fakeTx{me: uuid.New(), onLeave: true}, "ON_LEAVE", 0},
		"checked in":  {&fakeTx{me: uuid.New(), session: &SessionRow{CheckInAt: &in}}, "CHECKED_IN", 5400},
		"checked out": {&fakeTx{me: uuid.New(), session: &SessionRow{CheckInAt: &in, CheckOutAt: &out, WorkedMin: 89}}, "CHECKED_OUT", 0},
	} {
		s, err := svc(c.tx).Summary(context.Background(), actor(RoleEmployee))
		if err != nil || s.CheckIn.State != c.state || s.CheckIn.ElapsedSec != c.el {
			t.Errorf("%s: %+v %v", name, s.CheckIn, err)
		}
		if *s.LoanOutstanding != 500 || *s.OpenTickets != 2 {
			t.Errorf("%s: figures %+v", name, s)
		}
	}
}

func TestSearchValidatesTheQuery(t *testing.T) {
	for _, q := range []string{"", "a", " a ", string(make([]rune, 65))} {
		if _, err := svc(&fakeTx{}).Search(context.Background(), actor(RoleAdmin), q); kind(err) != domerr.KindValidation {
			t.Errorf("%q: %v", q, err)
		}
	}
}

func TestSearchScopeByRole(t *testing.T) {
	ctx := context.Background()

	adminTx := &fakeTx{}
	res, err := svc(adminTx).Search(ctx, actor(RoleAdmin), "  asha ")
	if err != nil || res.Query != "asha" {
		t.Fatalf("%+v %v", res, err)
	}
	if adminTx.empScope != nil || adminTx.ticketScope != nil || adminTx.annScope != nil {
		t.Error("an administrator searches the whole company")
	}
	if res.Results[0].Route[:17] != "/admin/employees/" || res.Results[0].Subtitle != "E1 · Engineer · Tech · Exited" {
		t.Errorf("employee hit: %+v", res.Results[0])
	}

	supTx := &fakeTx{me: uuid.New()}
	res, _ = svc(supTx).Search(ctx, actor(RoleSupervisor), "asha")
	if supTx.empScope == nil || *supTx.empScope != supTx.me {
		t.Error("a supervisor finds only their direct reports")
	}
	if supTx.ticketScope == nil || *supTx.ticketScope != supTx.me {
		t.Error("a supervisor sees only their own tickets, never a report's")
	}
	if res.Results[0].Route[:17] != "/supervisor/team/" {
		t.Errorf("supervisor route: %+v", res.Results[0])
	}

	empTx := &fakeTx{me: uuid.New()}
	res, _ = svc(empTx).Search(ctx, actor(RoleEmployee), "pay")
	if empTx.empCalled {
		t.Error("employees never search other employees")
	}
	if empTx.ticketScope == nil || empTx.annScope == nil || *empTx.annScope != empTx.me {
		t.Error("employees see their own tickets and the announcements addressed to them")
	}
	var modules []string
	for _, h := range res.Results {
		if h.Type == "MODULE" {
			modules = append(modules, h.Title)
		}
	}
	if len(modules) != 1 || modules[0] != "My Payslips" {
		t.Errorf("module shortcuts: %v", modules)
	}
	if res.Results[1].Subtitle != "Urgent announcement" && res.Results[2].Subtitle != "Urgent announcement" {
		t.Errorf("urgent announcements are flagged: %+v", res.Results)
	}
}

func TestModuleShortcutsAreCappedPerKind(t *testing.T) {
	res, _ := svc(&fakeTx{me: uuid.New()}).Search(context.Background(), actor(RoleEmployee), "my")
	n := 0
	for _, h := range res.Results {
		if h.Type == "MODULE" {
			n++
		}
	}
	if n != perKind {
		t.Fatalf("modules = %d, want %d", n, perKind)
	}
}

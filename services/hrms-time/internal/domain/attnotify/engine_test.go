package attnotify

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/events"
)

type published struct {
	Subject string
	Payload events.AttendanceNotice
}

type fakeTx struct {
	rules   []Rule
	facts   map[string][]EmpDay // by ISO date
	report  []ReportRow
	pending []PendingReg
	gaps    []Gap
	admins  []string
	logs    map[string]LogEntry
	pubs    []published
	audits  []domain.AuditEntry
	saved   []Rule
}

func newTx() *fakeTx { return &fakeTx{facts: map[string][]EmpDay{}, logs: map[string]LogEntry{}} }

func (f *fakeTx) Company(context.Context, uuid.UUID) (Company, error) {
	return Company{Timezone: "Asia/Kolkata"}, nil
}
func (f *fakeTx) Rules(context.Context, uuid.UUID) ([]Rule, error) { return f.rules, nil }
func (f *fakeTx) SaveRule(_ context.Context, _ uuid.UUID, r Rule, _ uuid.UUID) error {
	f.saved = append(f.saved, r)
	return nil
}
func (f *fakeTx) DayFacts(_ context.Context, _ uuid.UUID, d time.Time) ([]EmpDay, error) {
	return f.facts[d.Format(time.DateOnly)], nil
}
func (f *fakeTx) RegGaps(context.Context, uuid.UUID, time.Time, time.Time) ([]Gap, error) {
	return f.gaps, nil
}
func (f *fakeTx) PendingRegs(context.Context, uuid.UUID) ([]PendingReg, error) { return f.pending, nil }
func (f *fakeTx) Report(context.Context, uuid.UUID, time.Time, time.Time) ([]ReportRow, error) {
	return f.report, nil
}
func (f *fakeTx) AdminEmails(context.Context, uuid.UUID) ([]string, error) { return f.admins, nil }
func (f *fakeTx) InsertLog(_ context.Context, e LogEntry) (uuid.UUID, bool, error) {
	if _, dup := f.logs[e.DedupeKey]; dup {
		return uuid.Nil, false, nil
	}
	f.logs[e.DedupeKey] = e
	return uuid.New(), true, nil
}
func (f *fakeTx) Logs(context.Context, uuid.UUID, LogFilter) ([]LogRow, int, error) {
	return nil, 0, nil
}
func (f *fakeTx) Publish(_ context.Context, _ uuid.UUID, subject string, p any) error {
	f.pubs = append(f.pubs, published{subject, p.(events.AttendanceNotice)})
	return nil
}
func (f *fakeTx) Audit(_ context.Context, e domain.AuditEntry) error {
	f.audits = append(f.audits, e)
	return nil
}

var (
	co  = Company{ID: uuid.New(), Timezone: "Asia/Kolkata"}
	tue = time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC) // a Tuesday
)

// ist builds an instant from a company-local time on 15-12-2026.
func ist(h, m int) time.Time {
	return time.Date(2026, 12, 15, h, m, 0, 0, time.FixedZone("IST", 5*3600+1800))
}

func emp(code string) EmpDay {
	return EmpDay{EmployeeID: uuid.New(), EmpCode: code, Name: "Emp " + code, Email: strings.ToLower(code) + "@x.test", SupervisorEmail: "sup@x.test", ShiftStartMin: 540, ShiftEndMin: 1080}
}

func enable(f *fakeTx, r Rule) {
	r.IsDefault = false
	f.rules = append(f.rules, r)
}

func TestDefaultsSendNothingExceptLateArrival(t *testing.T) {
	f := newTx()
	e := emp("A")
	f.facts["2026-12-15"] = []EmpDay{e} // nobody punched: every reminder would fire if it were on
	res, err := Evaluate(context.Background(), f, co, ist(20, 0))
	if err != nil || res.Queued != 0 || len(f.pubs) != 0 {
		t.Fatalf("defaults must be silent: %+v %v", res, err)
	}
	late := emp("L")
	late.HasSession, late.LateMin = true, 25
	f.facts["2026-12-15"] = []EmpDay{late}
	res, _ = Evaluate(context.Background(), f, co, ist(10, 0))
	if res.Queued != 2 { // employee and supervisor, as before this engine existed
		t.Fatalf("late alert should go to employee and supervisor: %+v", res)
	}
	for _, p := range f.pubs {
		if p.Subject != events.SubjectAttNotice || len(p.Payload.To) != 1 {
			t.Fatalf("one notice per recipient: %+v", p)
		}
	}
}

func TestCheckinReminderRespectsShiftAndRestDays(t *testing.T) {
	f := newTx()
	working, leave, off, hol, punched, noShiftTime := emp("W"), emp("LV"), emp("OFF"), emp("HOL"), emp("IN"), emp("EARLY")
	leave.OnLeave, off.WeeklyOff, hol.Holiday = true, true, true
	punched.HasSession = true
	noShiftTime.ShiftStartMin, noShiftTime.ShiftEndMin = 12*60, 20*60 // starts at noon: not due at 09:30
	f.facts["2026-12-15"] = []EmpDay{working, leave, off, hol, punched, noShiftTime}
	enable(f, Rule{Type: CheckinReminder, Enabled: true, Frequency: Daily, OffsetMin: 15, Recipients: []string{RoleEmployee}})

	if res, _ := Evaluate(context.Background(), f, co, ist(9, 10)); res.Queued != 0 {
		t.Fatalf("09:10 is before shift start + 15 min: %+v", res)
	}
	res, _ := Evaluate(context.Background(), f, co, ist(9, 20))
	if res.Queued != 1 || f.pubs[0].Payload.To[0] != "w@x.test" {
		t.Fatalf("only the working, unpunched employee is reminded: %+v %+v", res, f.pubs)
	}
	if !strings.Contains(f.pubs[0].Payload.Body, "09:00 AM to 06:00 PM") {
		t.Fatalf("shift times shown in 12-hour form: %q", f.pubs[0].Payload.Body)
	}
	// the next minute's pass, and a pass much later the same day, send nothing more
	for _, at := range []time.Time{ist(9, 21), ist(12, 0)} {
		res, _ = Evaluate(context.Background(), f, co, at)
		if res.Queued != 0 || res.Duplicates == 0 {
			t.Fatalf("deduplicated at %v: %+v", at, res)
		}
	}
	if len(f.pubs) != 1 {
		t.Fatalf("one e-mail in total, got %d", len(f.pubs))
	}
	// after the shift ended a check-in reminder is pointless
	f2 := newTx()
	f2.facts["2026-12-15"] = []EmpDay{working}
	enable(f2, Rule{Type: CheckinReminder, Enabled: true, Frequency: Daily, OffsetMin: 15, Recipients: []string{RoleEmployee}})
	if res, _ := Evaluate(context.Background(), f2, co, ist(19, 0)); res.Queued != 0 {
		t.Fatalf("shift is over: %+v", res)
	}
}

func TestOpenSessionAlertsAndMissingEmail(t *testing.T) {
	f := newTx()
	open := emp("O")
	open.HasSession, open.OpenSession = true, true
	noMail := emp("N")
	noMail.Email = ""
	noMail.HasSession, noMail.OpenSession = true, true
	f.facts["2026-12-15"] = []EmpDay{open, noMail}
	enable(f, Rule{Type: CheckoutReminder, Enabled: true, Frequency: Daily, OffsetMin: 15, Recipients: []string{RoleEmployee}})
	enable(f, Rule{Type: MissingPunch, Enabled: true, Frequency: Daily, OffsetMin: 120, Recipients: []string{RoleSupervisor, RoleAdmin}})
	f.admins = []string{"boss@x.test"}

	res, _ := Evaluate(context.Background(), f, co, ist(18, 20))
	if res.Queued != 1 || res.Skipped != 1 { // checkout reminder to O; N has no address -> SKIPPED, logged
		t.Fatalf("18:20: %+v", res)
	}
	skipped := 0
	for _, l := range f.logs {
		if l.Status == "SKIPPED" {
			skipped++
			if l.Error == "" || l.Type != CheckoutReminder {
				t.Fatalf("skipped rows say why: %+v", l)
			}
		}
	}
	if skipped != 1 {
		t.Fatalf("skipped rows: %d", skipped)
	}
	res, _ = Evaluate(context.Background(), f, co, ist(20, 5)) // 2 h after shift end
	if res.Queued != 4 {                                       // 2 employees x (supervisor + admin), supervisor mails are shared but keyed per employee
		t.Fatalf("20:05: %+v", res)
	}
	var sawTeam bool
	for _, p := range f.pubs {
		if strings.Contains(p.Payload.Subject, "Missing check-out: Emp O (O)") {
			sawTeam = true
		}
	}
	if !sawTeam {
		t.Fatal("third-person wording for supervisors/admins")
	}
}

func TestAbsentSkipsRestDaysAndAppliesToOvernight(t *testing.T) {
	f := newTx()
	a, off := emp("A"), emp("B")
	off.WeeklyOff = true
	f.facts["2026-12-15"] = []EmpDay{a, off}
	enable(f, Rule{Type: Absent, Enabled: true, Frequency: Daily, OffsetMin: 60, Recipients: []string{RoleSupervisor}})
	if res, _ := Evaluate(context.Background(), f, co, ist(18, 30)); res.Queued != 0 {
		t.Fatalf("not yet: %+v", res)
	}
	if res, _ := Evaluate(context.Background(), f, co, ist(19, 5)); res.Queued != 1 {
		t.Fatalf("only the working employee: %+v", res)
	}
	// a night shift 22:00-06:00 that began yesterday is still evaluated against yesterday's date at 07:30 today
	f2 := newTx()
	n := emp("NIGHT")
	n.ShiftStartMin, n.ShiftEndMin, n.Overnight = 22*60, 6*60, true
	n.HasSession, n.OpenSession = true, true
	f2.facts["2026-12-14"] = []EmpDay{n}
	enable(f2, Rule{Type: MissingPunch, Enabled: true, Frequency: Daily, OffsetMin: 60, Recipients: []string{RoleSupervisor}})
	if res, _ := Evaluate(context.Background(), f2, co, ist(7, 30)); res.Queued != 1 {
		t.Fatalf("overnight shift ended 06:00 today: %+v", res)
	}
}

func TestSupervisorSummaryAndAdminReportSchedule(t *testing.T) {
	sup := uuid.New()
	f := newTx()
	f.admins = []string{"boss@x.test"}
	f.report = []ReportRow{
		{EmployeeID: uuid.New(), Name: "A", EmpCode: "A", SupervisorID: &sup, SupervisorName: "Sam", SupervisorEmail: "sup@x.test", WorkDays: 1, Present: 1},
		{EmployeeID: uuid.New(), Name: "B", EmpCode: "B", SupervisorID: &sup, SupervisorName: "Sam", SupervisorEmail: "sup@x.test", WorkDays: 1, NoRecord: 1},
		{EmployeeID: uuid.New(), Name: "C", EmpCode: "C", WorkDays: 1, Present: 1}, // no supervisor: admin report only
	}
	enable(f, Rule{Type: SupervisorSummary, Enabled: true, Frequency: Daily, SendMinute: 18 * 60, Recipients: []string{RoleSupervisor}})
	enable(f, Rule{Type: AdminDaily, Enabled: true, Frequency: Weekly, SendMinute: 19 * 60, WeekDay: 2, Recipients: []string{RoleAdmin}}) // Tuesdays
	enable(f, Rule{Type: AdminMonthly, Enabled: true, Frequency: Monthly, SendMinute: 9 * 60, MonthDay: 1, Recipients: []string{RoleAdmin}})

	res, _ := Evaluate(context.Background(), f, co, ist(17, 59))
	if res.Queued != 1 { // only the monthly report (day >= 1, after 09:00)
		t.Fatalf("17:59: %+v %+v", res, f.pubs)
	}
	if !strings.Contains(f.pubs[0].Payload.Subject, "November 2026") {
		t.Fatalf("monthly report is for the previous month: %q", f.pubs[0].Payload.Subject)
	}
	res, _ = Evaluate(context.Background(), f, co, ist(18, 1))
	if res.Queued != 1 || !strings.Contains(f.pubs[1].Payload.Body, "Emp") && !strings.Contains(f.pubs[1].Payload.Body, "- A (A)") {
		t.Fatalf("18:01 supervisor summary: %+v", res)
	}
	if !strings.Contains(f.pubs[1].Payload.Body, "- B (B)") || strings.Contains(f.pubs[1].Payload.Body, "- C (C)") {
		t.Fatalf("summary lists only that supervisor's team: %q", f.pubs[1].Payload.Body)
	}
	res, _ = Evaluate(context.Background(), f, co, ist(19, 1)) // Tuesday: the weekly admin report is due
	if res.Queued != 1 || !strings.Contains(f.pubs[2].Payload.Subject, "09-12-2026 to 15-12-2026") {
		t.Fatalf("19:01 weekly admin report covers 7 days: %+v %q", res, f.pubs[2].Payload.Subject)
	}
	res, _ = Evaluate(context.Background(), f, co, ist(23, 0))
	if res.Queued != 0 {
		t.Fatalf("each cycle once: %+v", res)
	}
	// a day off for everyone: no report at all
	off := newTx()
	off.report = []ReportRow{{EmployeeID: uuid.New(), Name: "A", EmpCode: "A", SupervisorID: &sup, SupervisorEmail: "sup@x.test"}}
	enable(off, Rule{Type: SupervisorSummary, Enabled: true, Frequency: Daily, SendMinute: 0, Recipients: []string{RoleSupervisor}})
	if res, _ := Evaluate(context.Background(), off, co, ist(20, 0)); res.Queued != 0 || len(off.logs) != 0 {
		t.Fatalf("holiday/weekly off: %+v", res)
	}
	// weekly rule on the wrong weekday
	wk := newTx()
	wk.report = f.report
	enable(wk, Rule{Type: SupervisorSummary, Enabled: true, Frequency: Weekly, SendMinute: 0, WeekDay: 5, Recipients: []string{RoleSupervisor}})
	if res, _ := Evaluate(context.Background(), wk, co, ist(20, 0)); res.Queued != 0 {
		t.Fatalf("Tuesday is not Friday: %+v", res)
	}
}

func TestRegularizationReminderAndPendingApprovals(t *testing.T) {
	f := newTx()
	id := uuid.New()
	d1, d2 := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	f.gaps = []Gap{{EmployeeID: id, Name: "Zed", EmpCode: "Z", Email: "z@x.test", SupervisorEmail: "sup@x.test", Date: d1}, {EmployeeID: id, Name: "Zed", EmpCode: "Z", Email: "z@x.test", SupervisorEmail: "sup@x.test", Date: d2}}
	f.pending = []PendingReg{
		{EmployeeID: id, Name: "Zed", EmpCode: "Z", SupervisorEmail: "sup@x.test", Date: d1, CreatedAt: ist(1, 0).AddDate(0, 0, -2)},
		{EmployeeID: uuid.New(), Name: "Yan", EmpCode: "Y", SupervisorEmail: "sup@x.test", Date: d2, CreatedAt: ist(9, 0)}, // raised an hour ago
	}
	f.admins = []string{"boss@x.test"}
	enable(f, Rule{Type: RegReminder, Enabled: true, Frequency: Daily, SendMinute: 10 * 60, Recipients: []string{RoleEmployee}})
	enable(f, Rule{Type: PendingApproval, Enabled: true, Frequency: Daily, SendMinute: 10 * 60, OffsetMin: 180, Recipients: []string{RoleSupervisor, RoleAdmin}})
	if res, _ := Evaluate(context.Background(), f, co, ist(9, 59)); res.Queued != 0 {
		t.Fatalf("before 10:00: %+v", res)
	}
	res, _ := Evaluate(context.Background(), f, co, ist(10, 0))
	if res.Queued != 3 { // one reminder listing both days, one digest to the supervisor and one to the admin
		t.Fatalf("10:00: %+v", res)
	}
	for _, p := range f.pubs {
		if strings.Contains(p.Payload.Subject, "Regularization reminder") && !(strings.Contains(p.Payload.Subject, "11-12-2026") && strings.Contains(p.Payload.Subject, "14-12-2026")) {
			t.Fatalf("both days in one mail: %q", p.Payload.Subject)
		}
		if strings.Contains(p.Payload.Subject, "awaiting") && strings.Contains(p.Payload.Body, "Yan") {
			t.Fatalf("only requests older than the 3 h threshold are listed: %q", p.Payload.Body)
		}
	}
}

func TestSaveRuleValidationAndAudit(t *testing.T) {
	f := newTx()
	svc := &Service{Repo: fakeRepo{f}, Clock: func() time.Time { return ist(10, 0) }}
	cid := uuid.New()
	a := domain.Actor{UserID: uuid.New(), CompanyID: &cid, Role: "COMPANY_ADMIN"}
	ctx := context.Background()
	bad := []struct {
		t  Type
		in RuleInput
	}{
		{CheckinReminder, RuleInput{Enabled: true, Frequency: "DAILY", Recipients: nil}},                                         // enabled with nobody to tell
		{CheckinReminder, RuleInput{Enabled: true, Frequency: "MONTHLY", Recipients: []string{"EMPLOYEE"}}},                      // frequency not offered
		{SupervisorSummary, RuleInput{Enabled: true, Frequency: "DAILY", SendTime: "25:99", Recipients: []string{"SUPERVISOR"}}}, // bad time
		{SupervisorSummary, RuleInput{Enabled: true, Frequency: "DAILY", SendTime: "18:00", Recipients: []string{"EMPLOYEE"}}},   // not an allowed recipient
		{CheckinReminder, RuleInput{Enabled: true, Frequency: "DAILY", OffsetMin: 5000, Recipients: []string{"EMPLOYEE"}}},       // offset out of range
		{AdminMonthly, RuleInput{Enabled: true, Frequency: "MONTHLY", SendTime: "09:00", MonthDay: 31, Recipients: []string{"ADMIN"}}},
	}
	for i, b := range bad {
		if _, err := svc.SaveRule(ctx, a, b.t, b.in); !isValidation(err) {
			t.Fatalf("case %d should be a validation error: %v", i, err)
		}
	}
	if _, err := svc.SaveRule(ctx, a, "NOPE", RuleInput{Frequency: "DAILY"}); err == nil {
		t.Fatal("unknown type")
	}
	v, err := svc.SaveRule(ctx, a, SupervisorSummary, RuleInput{Enabled: true, Frequency: "weekly", SendTime: "18:30", WeekDay: 5, MonthDay: 1, Recipients: []string{"supervisor", "SUPERVISOR"}})
	if err != nil || v.SendTime != "18:30" || len(v.Recipients) != 1 || v.IsDefault || v.Frequency != "WEEKLY" {
		t.Fatalf("saved view: %+v %v", v, err)
	}
	if len(f.saved) != 1 || f.saved[0].SendMinute != 18*60+30 {
		t.Fatalf("stored: %+v", f.saved)
	}
	if len(f.audits) != 1 || f.audits[0].Action != "ATTENDANCE_NOTIFICATION_RULE_UPDATED" || f.audits[0].Previous == nil || f.audits[0].New == nil {
		t.Fatalf("audit with previous and new: %+v", f.audits)
	}
	// a disabled rule needs no recipients
	if _, err := svc.SaveRule(ctx, a, CheckinReminder, RuleInput{Frequency: "DAILY"}); err != nil {
		t.Fatalf("switching off is always allowed: %v", err)
	}
	views, _ := svc.Rules(ctx, a)
	if len(views) != len(Catalog()) {
		t.Fatalf("every type is listed: %d", len(views))
	}
}

func isValidation(err error) bool {
	e, ok := domerr.As(err)
	return ok && e.Kind == domerr.KindValidation
}

type fakeRepo struct{ tx *fakeTx }

func (r fakeRepo) Companies(context.Context) ([]Company, error) { return []Company{co}, nil }
func (r fakeRepo) System(ctx context.Context, fn func(context.Context, Tx) error) error {
	return fn(ctx, r.tx)
}
func (r fakeRepo) Do(ctx context.Context, _ domain.Actor, _ string, fn func(context.Context, Tx) error) error {
	return fn(ctx, r.tx)
}

func TestRunAllEvaluatesEveryCompany(t *testing.T) {
	f := newTx()
	e := emp("L")
	e.HasSession, e.LateMin = true, 5
	f.facts[time.Now().Format(time.DateOnly)] = nil
	svc := &Service{Repo: fakeRepo{f}, Clock: func() time.Time { return ist(10, 0) }}
	f.facts["2026-12-15"] = []EmpDay{e}
	res, err := svc.RunAll(context.Background())
	if err != nil || res.Queued != 2 {
		t.Fatalf("%+v %v", res, err)
	}
}

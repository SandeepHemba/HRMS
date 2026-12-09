package people

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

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

func want(t *testing.T, err error, k domerr.Kind) {
	t.Helper()
	if kindOf(err) != k {
		t.Fatalf("want error kind %d, got %v", k, err)
	}
}

// ---- performance ----

func TestCycleDatesAreValidated(t *testing.T) {
	ok := CycleInput{Name: " FY26 ", PeriodStart: "2026-04-01", PeriodEnd: "2027-03-31", SelfReviewDeadline: "2027-04-10", ManagerReviewDeadline: "2027-04-20"}
	w, err := ok.write()
	if err != nil || w.Name != "FY26" || !w.End.After(w.Start) {
		t.Fatalf("valid cycle: %+v %v", w, err)
	}
	for name, mut := range map[string]func(*CycleInput){
		"end before start":             func(c *CycleInput) { c.PeriodEnd = "2026-03-31" },
		"self deadline before start":   func(c *CycleInput) { c.SelfReviewDeadline = "2026-03-01" },
		"manager before self deadline": func(c *CycleInput) { c.ManagerReviewDeadline = "2027-04-09" },
		"unparseable date":             func(c *CycleInput) { c.PeriodStart = "01/04/2026" },
	} {
		in := ok
		mut(&in)
		if _, err := in.write(); kindOf(err) != domerr.KindValidation {
			t.Errorf("%s: want validation, got %v", name, err)
		}
	}
}

func TestCycleTransitions(t *testing.T) {
	for _, c := range []struct {
		from, to string
		ok       bool
	}{{"DRAFT", "ACTIVE", true}, {"ACTIVE", "CLOSED", true}, {"ACTIVE", "ACTIVE", false}, {"CLOSED", "ACTIVE", false}, {"DRAFT", "CLOSED", false}, {"CLOSED", "CLOSED", false}} {
		if got := cycleTransitionOK(c.from, c.to); got != c.ok {
			t.Errorf("%s -> %s: got %v", c.from, c.to, got)
		}
	}
}

func TestGoalScoreWeightsAndRounds(t *testing.T) {
	if goalScore(nil) != nil {
		t.Fatal("no goals, no score")
	}
	if goalScore([]GoalView{{WeightagePct: 50, ProgressPct: 100, Status: "CANCELLED"}}) != nil {
		t.Fatal("cancelled goals carry no weight")
	}
	s := goalScore([]GoalView{
		{WeightagePct: 60, ProgressPct: 100, Status: "COMPLETED"},
		{WeightagePct: 40, ProgressPct: 25, Status: "IN_PROGRESS"},
		{WeightagePct: 30, ProgressPct: 0, Status: "CANCELLED"},
	})
	if s == nil || *s != 70 { // (6000+1000)/100
		t.Fatalf("score = %v, want 70", s)
	}
	if r := goalScore([]GoalView{{WeightagePct: 3, ProgressPct: 50, Status: "IN_PROGRESS"}, {WeightagePct: 2, ProgressPct: 1, Status: "IN_PROGRESS"}}); *r != 30 { // 152/5 = 30.4
		t.Fatalf("rounding: %d", *r)
	}
}

func pi(n int) *int { return &n }

func TestGoalStatusDerivation(t *testing.T) {
	for name, c := range map[string]struct {
		cur      string
		progress int
		in       GoalUpdate
		wp       int
		ws       string
	}{
		"100% completes":             {"IN_PROGRESS", 10, GoalUpdate{ProgressPct: pi(100)}, 100, "COMPLETED"},
		"lowering reopens":           {"COMPLETED", 100, GoalUpdate{ProgressPct: pi(60)}, 60, "IN_PROGRESS"},
		"partial keeps status":       {"IN_PROGRESS", 10, GoalUpdate{ProgressPct: pi(40)}, 40, "IN_PROGRESS"},
		"explicit status wins":       {"IN_PROGRESS", 10, GoalUpdate{ProgressPct: pi(100), Status: "CANCELLED"}, 100, "CANCELLED"},
		"status only keeps progress": {"IN_PROGRESS", 10, GoalUpdate{Status: "COMPLETED"}, 10, "COMPLETED"},
	} {
		p, s := goalStatus(c.cur, c.progress, c.in)
		if p != c.wp || s != c.ws {
			t.Errorf("%s: got %d/%s want %d/%s", name, p, s, c.wp, c.ws)
		}
	}
}

func TestManagerFeedbackHiddenUntilComplete(t *testing.T) {
	r := ReviewView{Status: "PENDING_MANAGER", ManagerRating: pi(4), FinalRating: pi(4), ManagerComments: "good"}
	hideManagerFeedback(&r)
	if r.ManagerRating != nil || r.FinalRating != nil || r.ManagerComments != "" {
		t.Fatalf("feedback leaked: %+v", r)
	}
	done := ReviewView{Status: "COMPLETED", ManagerRating: pi(4), FinalRating: pi(4), ManagerComments: "good"}
	hideManagerFeedback(&done)
	if done.ManagerRating == nil || done.ManagerComments != "good" {
		t.Fatalf("completed review must keep feedback: %+v", done)
	}
}

func perfFixture() (*Service, *fakeTx, uuid.UUID) {
	emp := uuid.New()
	f := &fakeTx{me: uuid.New(), reports: map[uuid.UUID]bool{emp: true}, windowOK: true,
		window: CycleWindow{Status: "ACTIVE", SelfDeadline: day(2026, 6, 10), MgrDeadline: day(2026, 6, 20)}}
	return &Service{UoW: fakeUoW{f}, Clock: clockAt(day(2026, 6, 5).Add(9 * time.Hour))}, f, emp
}

func TestAssignGoalRules(t *testing.T) {
	ctx, a := context.Background(), actor("SUPERVISOR")
	svc, f, emp := perfFixture()
	in := GoalInput{CycleID: uuid.New(), EmployeeID: emp, Title: " Ship ", WeightagePct: 20}

	f.used = 80
	if _, err := svc.AssignGoal(ctx, a, in); err != nil || len(f.inserted) != 1 || f.inserted[0].Title != "Ship" || f.inserted[0].AssignedBy != f.me {
		t.Fatalf("80+20 is exactly 100 and allowed: %v %+v", err, f.inserted)
	}
	in.WeightagePct = 21
	_, err := svc.AssignGoal(ctx, a, in)
	want(t, err, domerr.KindValidation)

	in.EmployeeID = uuid.New() // not a direct report
	_, err = svc.AssignGoal(ctx, a, in)
	want(t, err, domerr.KindNotFound)

	in.EmployeeID = emp
	f.window.Status = "CLOSED"
	_, err = svc.AssignGoal(ctx, a, in)
	want(t, err, domerr.KindConflict)

	f.windowOK = false
	_, err = svc.AssignGoal(ctx, a, in)
	want(t, err, domerr.KindNotFound)

	in.Title = "   "
	_, err = svc.AssignGoal(ctx, a, in)
	want(t, err, domerr.KindValidation)
}

func TestUpdateGoalAuthority(t *testing.T) {
	ctx, a := context.Background(), actor("EMPLOYEE")
	svc, f, emp := perfFixture()
	f.goal = GoalState{CycleID: uuid.New(), EmployeeID: f.me, Status: "IN_PROGRESS", Progress: 10}

	_, err := svc.UpdateGoal(ctx, a, uuid.New(), GoalUpdate{Status: "COMPLETED"}, false)
	want(t, err, domerr.KindForbidden) // employees never change status

	_, err = svc.UpdateGoal(ctx, a, uuid.New(), GoalUpdate{}, false)
	want(t, err, domerr.KindValidation)

	if _, err := svc.UpdateGoal(ctx, a, uuid.New(), GoalUpdate{ProgressPct: pi(100)}, false); err != nil {
		t.Fatal(err)
	}
	if len(f.updated) != 1 || f.updated[0][0] != 100 || f.updated[0][1] != "COMPLETED" {
		t.Fatalf("progress to 100 completes the goal: %v", f.updated)
	}

	f.goal.EmployeeID = emp // someone else's goal
	_, err = svc.UpdateGoal(ctx, a, uuid.New(), GoalUpdate{ProgressPct: pi(5)}, false)
	want(t, err, domerr.KindNotFound)

	f.goal = GoalState{CycleID: uuid.New(), EmployeeID: f.me, Status: "CANCELLED"}
	_, err = svc.UpdateGoal(ctx, a, uuid.New(), GoalUpdate{ProgressPct: pi(5)}, false)
	want(t, err, domerr.KindConflict)

	// a supervisor may act only on their own reports
	f.goal = GoalState{CycleID: uuid.New(), EmployeeID: uuid.New(), Status: "IN_PROGRESS"}
	_, err = svc.UpdateGoal(ctx, a, uuid.New(), GoalUpdate{Status: "CANCELLED"}, true)
	want(t, err, domerr.KindNotFound)
}

func TestScoreRules(t *testing.T) {
	ctx, a := context.Background(), actor("SUPERVISOR")
	svc, f, emp := perfFixture()
	f.review = ReviewState{CycleID: uuid.New(), EmployeeID: emp, Status: "PENDING_MANAGER"}

	if _, err := svc.Score(ctx, a, uuid.New(), ScoreInput{Rating: 4}); err != nil || f.scored != 1 {
		t.Fatalf("a pending review of a report is scorable: %v", err)
	}
	f.review.Status = "PENDING_SELF"
	_, err := svc.Score(ctx, a, uuid.New(), ScoreInput{Rating: 4})
	want(t, err, domerr.KindConflict)

	f.review.Status = "PENDING_MANAGER"
	f.window.MgrDeadline = day(2026, 6, 4) // yesterday
	_, err = svc.Score(ctx, a, uuid.New(), ScoreInput{Rating: 4})
	want(t, err, domerr.KindConflict)

	f.window.MgrDeadline = day(2026, 6, 5) // today still counts
	if _, err := svc.Score(ctx, a, uuid.New(), ScoreInput{Rating: 4}); err != nil {
		t.Fatalf("the deadline day is inclusive: %v", err)
	}

	f.review.EmployeeID = uuid.New()
	_, err = svc.Score(ctx, a, uuid.New(), ScoreInput{Rating: 4})
	want(t, err, domerr.KindNotFound)
}

func TestSubmitSelfRules(t *testing.T) {
	ctx, a := context.Background(), actor("EMPLOYEE")
	svc, f, _ := perfFixture()
	f.selfStat = "PENDING_SELF"
	if _, err := svc.SubmitSelf(ctx, a, uuid.New(), SelfInput{Rating: 3}); err != nil || f.submitted != 1 {
		t.Fatalf("submit: %v", err)
	}
	f.selfStat = "PENDING_MANAGER"
	_, err := svc.SubmitSelf(ctx, a, uuid.New(), SelfInput{Rating: 3})
	want(t, err, domerr.KindConflict)

	f.selfStat = "PENDING_SELF"
	f.window.SelfDeadline = day(2026, 6, 1)
	_, err = svc.SubmitSelf(ctx, a, uuid.New(), SelfInput{Rating: 3})
	want(t, err, domerr.KindConflict)
}

// ---- insurance ----

func TestPolicyDatesAndText(t *testing.T) {
	w, err := policyWrite(PolicyInput{PolicyNumber: " P-1 ", ProviderName: " Acme ", PolicyType: "GROUP_HEALTH", ValidFrom: "2026-04-01", ValidTo: "2027-03-31"})
	if err != nil || w.Number != "P-1" || w.Provider != "Acme" || !w.Active {
		t.Fatalf("%+v %v", w, err)
	}
	_, err = policyWrite(PolicyInput{ValidFrom: "2026-04-01", ValidTo: "2026-03-31"})
	want(t, err, domerr.KindValidation)
	_, err = policyWrite(PolicyInput{ValidFrom: "x", ValidTo: "2026-03-31"})
	want(t, err, domerr.KindValidation)
	off := false
	if w, _ := policyWrite(PolicyInput{ValidFrom: "2026-04-01", ValidTo: "2026-04-01", IsActive: &off}); w.Active {
		t.Fatal("is_active=false must be honoured")
	}
}

func TestDependentsValidation(t *testing.T) {
	b, err := depsJSON(nil)
	if err != nil || string(b) != "[]" {
		t.Fatalf("no dependents serialise as []: %s %v", b, err)
	}
	b, err = depsJSON([]Dependent{{Name: " Asha ", Relation: " Spouse ", DOB: "1990-02-03"}})
	if err != nil || !strings.Contains(string(b), `"name":"Asha"`) {
		t.Fatalf("names are trimmed: %s %v", b, err)
	}
	for name, d := range map[string]Dependent{
		"blank name":     {Name: " ", Relation: "Spouse"},
		"blank relation": {Name: "A", Relation: ""},
		"bad dob":        {Name: "A", Relation: "Son", DOB: "3rd Feb"},
	} {
		if _, err := depsJSON([]Dependent{d}); kindOf(err) != domerr.KindValidation {
			t.Errorf("%s: want validation, got %v", name, err)
		}
	}
}

func TestEnrollRules(t *testing.T) {
	ctx, a := context.Background(), actor("COMPANY_ADMIN")
	f := &fakeTx{policyActive: true, policyTo: day(2026, 12, 31), empStatus: "ACTIVE"}
	svc := &Service{UoW: fakeUoW{f}, Clock: clockAt(day(2026, 6, 5))}
	in := EnrollInput{PolicyID: uuid.New(), EmployeeID: uuid.New(), MemberCardNumber: " C1 "}

	if _, err := svc.Enroll(ctx, a, in); err != nil || len(f.enrolled) != 1 || f.enrolled[0].Card != "C1" || string(f.enrolled[0].Dependents) != "[]" {
		t.Fatalf("open policy, active employee: %v %+v", err, f.enrolled)
	}
	f.policyActive = false
	_, err := svc.Enroll(ctx, a, in)
	want(t, err, domerr.KindConflict)

	f.policyActive, f.policyTo = true, day(2026, 6, 4)
	_, err = svc.Enroll(ctx, a, in)
	want(t, err, domerr.KindConflict)

	f.policyTo = day(2026, 6, 5) // ends today: still open
	if _, err := svc.Enroll(ctx, a, in); err != nil {
		t.Fatalf("a policy ending today is open: %v", err)
	}
	f.empStatus = "EXITED"
	_, err = svc.Enroll(ctx, a, in)
	want(t, err, domerr.KindConflict)
}

// ---- tickets ----

func TestTicketRules(t *testing.T) {
	if TicketNumber(7) != "TKT-000007" {
		t.Fatal(TicketNumber(7))
	}
	for _, c := range []struct {
		status string
		admin  bool
		next   string
	}{{"OPEN", true, "IN_PROGRESS"}, {"OPEN", false, "OPEN"}, {"RESOLVED", false, "OPEN"}, {"RESOLVED", true, "RESOLVED"}, {"IN_PROGRESS", true, "IN_PROGRESS"}, {"IN_PROGRESS", false, "IN_PROGRESS"}} {
		if got := statusAfterReply(c.status, c.admin); got != c.next {
			t.Errorf("%s admin=%v: got %s want %s", c.status, c.admin, got, c.next)
		}
	}
}

func TestTicketAccessAndLifecycle(t *testing.T) {
	ctx := context.Background()
	owner, other := uuid.New(), uuid.New()
	f := &fakeTx{me: other, ticket: TicketView{ID: uuid.New(), EmployeeID: owner, Status: "OPEN"}}
	svc := &Service{UoW: fakeUoW{f}}

	// an employee cannot read or reply to a colleague's ticket (IDOR guard)
	_, err := svc.GetTicket(ctx, actor("EMPLOYEE"), false, f.ticket.ID)
	want(t, err, domerr.KindNotFound)
	_, err = svc.PostMessage(ctx, actor("EMPLOYEE"), false, f.ticket.ID, MessageInput{Message: "hi"})
	want(t, err, domerr.KindNotFound)

	// an administrator can, and the first reply starts work
	if _, err := svc.PostMessage(ctx, actor("COMPANY_ADMIN"), true, f.ticket.ID, MessageInput{Message: " on it "}); err != nil {
		t.Fatal(err)
	}
	if len(f.replied) != 1 || f.replied[0] != "IN_PROGRESS" {
		t.Fatalf("admin reply on OPEN -> IN_PROGRESS, got %v", f.replied)
	}

	f.ticket.Status = "CLOSED"
	_, err = svc.PostMessage(ctx, actor("COMPANY_ADMIN"), true, f.ticket.ID, MessageInput{Message: "more"})
	want(t, err, domerr.KindConflict)
	_, err = svc.UpdateTicket(ctx, actor("COMPANY_ADMIN"), f.ticket.ID, TicketUpdate{Status: "OPEN"})
	want(t, err, domerr.KindConflict)

	_, err = svc.UpdateTicket(ctx, actor("COMPANY_ADMIN"), f.ticket.ID, TicketUpdate{})
	want(t, err, domerr.KindValidation)
	_, err = svc.PostMessage(ctx, actor("COMPANY_ADMIN"), true, f.ticket.ID, MessageInput{Message: "  "})
	want(t, err, domerr.KindValidation)
	_, err = svc.ListTickets(ctx, actor("COMPANY_ADMIN"), true, "DONE", 1, 20)
	want(t, err, domerr.KindValidation)
}

// ---- files and documents ----

var (
	pngHead = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)
	pdfHead = append([]byte("%PDF-1.4\n"), make([]byte, 64)...)
)

func TestCheckFile(t *testing.T) {
	if _, ext, ct, err := checkFile("a.PNG", int64(len(pngHead)), bytes.NewReader(pngHead)); err != nil || ext != ".png" || ct != "image/png" {
		t.Fatalf("a real png: %v %s %s", err, ext, ct)
	}
	r, _, _, err := checkFile("a.pdf", int64(len(pdfHead)), bytes.NewReader(pdfHead))
	if err != nil {
		t.Fatal(err)
	}
	if b := make([]byte, len(pdfHead)); func() int { n, _ := r.Read(b); return n }() == 0 || !bytes.HasPrefix(b, []byte("%PDF")) {
		t.Fatal("the returned reader must still yield the whole file")
	}
	for name, c := range map[string]struct {
		file string
		size int64
		body []byte
	}{
		"wrong extension":  {"a.exe", 10, pngHead},
		"content mismatch": {"a.pdf", int64(len(pngHead)), pngHead},
		"too large":        {"a.png", MaxFileBytes + 1, pngHead},
		"empty":            {"a.png", 0, pngHead},
		"no extension":     {"noext", 10, pngHead},
	} {
		if _, _, _, err := checkFile(c.file, c.size, bytes.NewReader(c.body)); kindOf(err) != domerr.KindBadRequest {
			t.Errorf("%s: want bad request, got %v", name, err)
		}
	}
}

func TestUploadDocumentRules(t *testing.T) {
	ctx := context.Background()
	store := &fakeStore{}
	f := &fakeTx{me: uuid.New()}
	svc := &Service{UoW: fakeUoW{f}, Store: store}
	emp := uuid.New()
	up := func(a func() error) error { return a() }
	_ = up

	// unknown type, blank title, bad file: nothing reaches storage
	_, err := svc.UploadDocument(ctx, actor("EMPLOYEE"), nil, "SELFIE", "t", "a.png", bytes.NewReader(pngHead), int64(len(pngHead)))
	want(t, err, domerr.KindValidation)
	_, err = svc.UploadDocument(ctx, actor("EMPLOYEE"), nil, "PAN", "  ", "a.png", bytes.NewReader(pngHead), int64(len(pngHead)))
	want(t, err, domerr.KindValidation)
	_, err = svc.UploadDocument(ctx, actor("EMPLOYEE"), nil, "PAN", "t", "a.exe", bytes.NewReader(pngHead), int64(len(pngHead)))
	want(t, err, domerr.KindBadRequest)
	// a non-admin cannot upload for someone else
	_, err = svc.UploadDocument(ctx, actor("EMPLOYEE"), &emp, "PAN", "t", "a.png", bytes.NewReader(pngHead), int64(len(pngHead)))
	want(t, err, domerr.KindForbidden)
	if len(store.puts) != 0 {
		t.Fatalf("rejected uploads must not store anything: %v", store.puts)
	}
	// storage not configured
	_, err = (&Service{UoW: fakeUoW{f}}).UploadDocument(ctx, actor("EMPLOYEE"), nil, "PAN", "t", "a.png", bytes.NewReader(pngHead), int64(len(pngHead)))
	want(t, err, domerr.KindConflict)
}

func TestDeleteDocumentRules(t *testing.T) {
	ctx := context.Background()
	store := &fakeStore{}
	f := &fakeTx{me: uuid.New(), docKey: "documents/k", docVerified: true}
	svc := &Service{UoW: fakeUoW{f}, Store: store}

	want(t, svc.DeleteDocument(ctx, actor("EMPLOYEE"), uuid.New()), domerr.KindConflict)
	if len(store.removes) != 0 {
		t.Fatal("a refused delete must keep the file")
	}
	f.docVerified = false
	if err := svc.DeleteDocument(ctx, actor("EMPLOYEE"), uuid.New()); err != nil {
		t.Fatal(err)
	}
	if len(store.removes) != 1 || store.removes[0] != "documents/k" {
		t.Fatalf("the stored object is removed after the row: %v", store.removes)
	}
}

func TestDocumentListFilterValidated(t *testing.T) {
	svc := &Service{UoW: fakeUoW{&fakeTx{}}}
	_, err := svc.ListDocuments(context.Background(), actor("COMPANY_ADMIN"), true, nil, "maybe", 1, 20)
	want(t, err, domerr.KindValidation)
}

// ---- announcements ----

func TestAnnouncementValidation(t *testing.T) {
	ctx := context.Background()
	svc := &Service{UoW: fakeUoW{&fakeTx{}}, Clock: clockAt(day(2026, 6, 5))}
	a := actor("COMPANY_ADMIN")
	_, err := svc.SaveAnnouncement(ctx, a, nil, AnnouncementInput{Title: "  ", Body: "x"})
	want(t, err, domerr.KindValidation)
	past := day(2026, 6, 1)
	_, err = svc.SaveAnnouncement(ctx, a, nil, AnnouncementInput{Title: "t", Body: "b", ExpiresAt: &past})
	want(t, err, domerr.KindValidation)
}

func TestCompanyContextRequired(t *testing.T) {
	svc := &Service{UoW: fakeUoW{&fakeTx{}}}
	a := actor("EMPLOYEE")
	a.CompanyID = nil
	_, err := svc.MyPerformance(context.Background(), a)
	want(t, err, domerr.KindForbidden)
}

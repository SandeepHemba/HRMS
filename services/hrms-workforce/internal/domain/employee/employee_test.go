package employee

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

func TestTemporaryPasswordPolicy(t *testing.T) {
	for i := 0; i < 50; i++ {
		p, err := TemporaryPassword()
		if err != nil || len(p) != 12 {
			t.Fatalf("%q %v", p, err)
		}
		var l, u, d bool
		for _, c := range p {
			switch {
			case c >= 'a' && c <= 'z':
				l = true
			case c >= 'A' && c <= 'Z':
				u = true
			case c >= '0' && c <= '9':
				d = true
			}
		}
		if !l || !u || !d || strings.ContainsAny(p, "0O1lI") {
			t.Fatalf("policy violated: %q", p)
		}
	}
}

func validInput() Input {
	return Input{FirstName: " Asha ", DesignationID: uuid.New(), DOJ: time.Now().Format(dateLayout), Role: "SUPERVISOR"}
}

func TestParse(t *testing.T) {
	p, err := validInput().parse(true, nil)
	if err != nil || p.in.FirstName != "Asha" || p.role != RoleSupervisor {
		t.Fatalf("%v %+v", err, p)
	}
	bad := Input{DOB: time.Now().Format(dateLayout), DOJ: "1900-01-01", Email: "nope", Mobile: "12"}
	_, err = bad.parse(true, nil)
	de, ok := domerr.As(err)
	if !ok {
		t.Fatalf("want domain error, got %v", err)
	}
	for _, k := range []string{"first_name", "dob", "doj", "email", "mobile"} {
		if de.Details[k] == "" {
			t.Errorf("missing %s: %v", k, de.Details)
		}
	}
	if _, err := (Input{FirstName: "A"}).parse(true, nil); err == nil {
		t.Error("doj required on create")
	}
	cur := &Record{Doj: time.Date(2020, 1, 2, 0, 0, 0, 0, time.UTC)}
	p, err = (Input{FirstName: "A"}).parse(false, cur)
	if err != nil || !p.doj.Equal(cur.Doj) {
		t.Errorf("update keeps doj: %v %v", err, p)
	}
}

// ---- fake ---------------------------------------------------------------------

type fakeTx struct {
	Tx
	views    map[uuid.UUID]View
	sup      map[uuid.UUID]*uuid.UUID
	rec      Record
	reports  bool
	revoked  []string
	audits   []domain.AuditEntry
	exitSet  string
	userStat string
}

func (f *fakeTx) Designation(context.Context, uuid.UUID) (Master, error) {
	return Master{Code: "D", IDPrefix: "ENG", Active: true}, nil
}
func (f *fakeTx) View(_ context.Context, id uuid.UUID) (View, error) {
	v, ok := f.views[id]
	if !ok {
		return View{}, errors.New("no rows")
	}
	return v, nil
}
func (f *fakeTx) SupervisorOf(_ context.Context, id uuid.UUID) (*uuid.UUID, error) {
	return f.sup[id], nil
}
func (f *fakeTx) Lock(context.Context, uuid.UUID) (Record, error) { return f.rec, nil }
func (f *fakeTx) HasDirectReports(context.Context, uuid.UUID, bool) (bool, error) {
	return f.reports, nil
}
func (f *fakeTx) SetExit(_ context.Context, _ uuid.UUID, st string, _ *time.Time, _ *string) error {
	f.exitSet = st
	return nil
}
func (f *fakeTx) SetUserStatus(_ context.Context, _ uuid.UUID, st string) error {
	f.userStat = st
	return nil
}
func (f *fakeTx) RevokeSessions(context.Context, uuid.UUID, string) ([]string, error) {
	return []string{"s1"}, nil
}
func (f *fakeTx) Audit(_ context.Context, e domain.AuditEntry) error {
	f.audits = append(f.audits, e)
	return nil
}

type fakeUoW struct{ tx *fakeTx }

func (u fakeUoW) Do(ctx context.Context, _ domain.Actor, _ string, fn func(context.Context, Tx) error) error {
	return fn(ctx, u.tx)
}

type fakeSessions struct{ dropped []string }

func (s *fakeSessions) DropSessions(_ context.Context, ids ...string) error {
	s.dropped = append(s.dropped, ids...)
	return nil
}

func TestCheckRefsSupervisorRules(t *testing.T) {
	self, sup, top := uuid.New(), uuid.New(), uuid.New()
	tx := &fakeTx{
		views: map[uuid.UUID]View{
			sup: {ID: sup, Status: StatusActive, Role: RoleSupervisor},
			top: {ID: top, Status: StatusActive, Role: RoleEmployee},
		},
		sup: map[uuid.UUID]*uuid.UUID{sup: &self}, // sup reports to self -> assigning sup as self's supervisor is a cycle
	}
	p := &parsed{in: Input{DesignationID: uuid.New(), SupervisorID: &sup}}
	err := checkRefs(context.Background(), tx, p, &self)
	if de, _ := domerr.As(err); de == nil || de.Details["supervisor_id"] != "would create a reporting cycle" {
		t.Fatalf("cycle: %v", err)
	}
	p.in.SupervisorID = &top
	if de, _ := domerr.As(checkRefs(context.Background(), tx, p, &self)); de == nil || !strings.Contains(de.Details["supervisor_id"], "SUPERVISOR role") {
		t.Fatalf("role: %v", de)
	}
	unknown := uuid.New()
	p.in.SupervisorID = &unknown
	if de, _ := domerr.As(checkRefs(context.Background(), tx, p, nil)); de == nil || de.Details["supervisor_id"] != "unknown supervisor" {
		t.Fatalf("unknown: %v", de)
	}
}

func TestSetStatusRules(t *testing.T) {
	admin, target := uuid.New(), uuid.New()
	cid := uuid.New()
	mk := func(rec Record, reports bool) (*Service, *fakeTx, *fakeSessions) {
		tx := &fakeTx{rec: rec, reports: reports, views: map[uuid.UUID]View{rec.ID: {ID: rec.ID}}}
		ss := &fakeSessions{}
		return &Service{UoW: fakeUoW{tx}, Sessions: ss}, tx, ss
	}
	a := domain.Actor{UserID: admin, CompanyID: &cid}
	doj := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	rec := Record{ID: uuid.New(), UserID: target, CompanyID: cid, Status: StatusActive, Doj: doj}
	ctx := context.Background()

	s, _, _ := mk(rec, false)
	if _, err := s.SetStatus(ctx, a, rec.ID, StatusInput{Status: StatusSuspended, Reason: "no"}); !errors.Is(err, domerr.ErrValidation) {
		t.Errorf("short reason: %v", err)
	}
	if _, err := s.SetStatus(ctx, a, rec.ID, StatusInput{Status: StatusExited, Reason: "resigned"}); !errors.Is(err, domerr.ErrValidation) {
		t.Errorf("exit date required: %v", err)
	}
	if _, err := s.SetStatus(ctx, a, rec.ID, StatusInput{Status: StatusExited, ExitDate: "2019-01-01", Reason: "resigned"}); !errors.Is(err, domerr.ErrValidation) {
		t.Errorf("exit before doj: %v", err)
	}
	if _, err := s.SetStatus(ctx, domain.Actor{UserID: target, CompanyID: &cid}, rec.ID, StatusInput{Status: StatusOnNotice, Reason: "resigned"}); !errors.Is(err, domerr.ErrForbidden) {
		t.Errorf("self change: %v", err)
	}
	if _, err := s.SetStatus(ctx, a, rec.ID, StatusInput{Status: StatusActive}); !errors.Is(err, domerr.ErrConflict) {
		t.Errorf("same status: %v", err)
	}
	s, _, _ = mk(rec, true)
	if _, err := s.SetStatus(ctx, a, rec.ID, StatusInput{Status: StatusSuspended, Reason: "investigation"}); !errors.Is(err, domerr.ErrConflict) {
		t.Errorf("active reports: %v", err)
	}
	s, tx, ss := mk(rec, false)
	if _, err := s.SetStatus(ctx, a, rec.ID, StatusInput{Status: StatusSuspended, Reason: "investigation"}); err != nil {
		t.Fatal(err)
	}
	if tx.exitSet != StatusSuspended || tx.userStat != AccountDisabled || len(ss.dropped) != 1 || len(tx.audits) != 1 || tx.audits[0].Action != "EMPLOYEE_STATUS_CHANGED" {
		t.Errorf("suspend side effects: %+v %v", tx, ss.dropped)
	}
	rec.Status = StatusExited
	s, _, _ = mk(rec, false)
	if _, err := s.SetStatus(ctx, a, rec.ID, StatusInput{Status: StatusActive}); !errors.Is(err, domerr.ErrConflict) {
		t.Errorf("exited: %v", err)
	}
}

func TestListValidatesStatusAndClampsPaging(t *testing.T) {
	s := &Service{UoW: fakeUoW{&fakeTx{}}}
	if _, err := s.List(context.Background(), domain.Actor{}, ListParams{Status: "BOGUS"}); !errors.Is(err, domerr.ErrValidation) {
		t.Fatalf("status: %v", err)
	}
}

func TestBulkValidateRows(t *testing.T) {
	refs := NewBulkRefs()
	desg := uuid.New()
	refs.Desg["OPR"] = desg
	refs.Emails["taken@example.com"] = true
	hdr := map[string]int{}
	for i, c := range BulkColumns {
		hdr[c] = i
	}
	row := func(first, email, desgCode, doj string) []string {
		r := make([]string, len(BulkColumns))
		r[hdr["first_name"]], r[hdr["email"]], r[hdr["designation_code"]], r[hdr["doj"]] = first, email, desgCode, doj
		return r
	}
	today := time.Now().Format(dateLayout)
	data := [][]string{
		row("Ok", "ok@example.com", "OPR", today),
		row("Dup", "ok@example.com", "OPR", today),      // duplicate within the file
		row("Taken", "taken@example.com", "OPR", today), // already in DB
		row("Nodesg", "", "NOPE", today),
	}
	res, in := validateRows(hdr, data, refs, "preview")
	if res.Valid != 1 || res.Invalid != 3 || in[0] == nil || in[1] != nil {
		t.Fatalf("%+v", res)
	}
	if res.Rows[1].Errors["email"] != "already used" || res.Rows[2].Errors["email"] != "already used" || !strings.HasPrefix(res.Rows[3].Errors["designation_code"], "unknown") {
		t.Fatalf("%+v", res.Rows)
	}
}

func TestBulkImportRejectsBadFiles(t *testing.T) {
	cid := uuid.New()
	s := &Service{UoW: fakeUoW{&fakeTx{}}}
	a := domain.Actor{CompanyID: &cid}
	for name, csv := range map[string]string{"empty": "", "no columns": "a,b\n1,2\n", "no rows": "first_name,designation_code,doj\n", "nul": "first_name,designation_code,doj\nA\x00,B,C\n"} {
		if _, err := s.BulkImport(context.Background(), a, "preview", strings.NewReader(csv)); !errors.Is(err, domerr.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.BulkImport(context.Background(), domain.Actor{}, "preview", strings.NewReader("x")); !errors.Is(err, domerr.ErrForbidden) {
		t.Error("company required")
	}
}

func TestBulkProjectCode(t *testing.T) {
	refs := NewBulkRefs()
	desg, proj := uuid.New(), uuid.New()
	refs.Desg["OPR"] = desg
	refs.Proj["ALPHA"] = proj
	hdr := map[string]int{}
	for i, c := range BulkColumns {
		hdr[c] = i
	}
	row := func(email, project string) []string {
		r := make([]string, len(BulkColumns))
		r[hdr["first_name"]], r[hdr["email"]], r[hdr["designation_code"]], r[hdr["doj"]], r[hdr["project_code"]] = "A", email, "OPR", time.Now().Format(dateLayout), project
		return r
	}
	res, in := validateRows(hdr, [][]string{row("a@example.com", "alpha"), row("b@example.com", ""), row("c@example.com", "NOPE")}, refs, "preview")
	if res.Valid != 2 || res.Invalid != 1 {
		t.Fatalf("%+v", res)
	}
	if in[0] == nil || in[0].ProjectID == nil || *in[0].ProjectID != proj {
		t.Fatalf("project not resolved from its code: %+v", in[0])
	}
	if in[1] == nil || in[1].ProjectID != nil {
		t.Fatalf("a blank project must stay unassigned: %+v", in[1])
	}
	if !strings.HasPrefix(res.Rows[2].Errors["project_code"], "unknown") {
		t.Fatalf("unknown project code accepted: %+v", res.Rows[2])
	}
}

package employee

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
)

// moveTx is a fake whose placement writes show up in later reads, and which records the history rows.
type moveTx struct {
	fakeTx
	projects map[uuid.UUID]string // id -> status
	moves    []NewMovement
}

func (m *moveTx) Department(context.Context, uuid.UUID) (Master, error) {
	return Master{Active: true}, nil
}
func (m *moveTx) Location(context.Context, uuid.UUID) (Master, error) {
	return Master{Active: true}, nil
}
func (m *moveTx) Project(_ context.Context, id uuid.UUID) (ProjectRef, error) {
	st, ok := m.projects[id]
	if !ok {
		return ProjectRef{}, context.Canceled
	}
	return ProjectRef{Status: st}, nil
}
func (m *moveTx) SetPlacement(_ context.Context, id uuid.UUID, p Placement) error {
	v := m.views[id]
	v.DepartmentID, v.DesignationID, v.LocationID, v.ProjectID, v.SupervisorID = p.DepartmentID, p.DesignationID, p.LocationID, p.ProjectID, p.SupervisorID
	m.views[id] = v
	return nil
}
func (m *moveTx) InsertMovement(_ context.Context, n NewMovement) error {
	m.moves = append(m.moves, n)
	return nil
}

type moveUoW struct{ tx *moveTx }

func (u moveUoW) Do(ctx context.Context, _ domain.Actor, _ string, fn func(context.Context, Tx) error) error {
	return fn(ctx, u.tx)
}

func moveFixture() (*Service, *moveTx, uuid.UUID, domain.Actor) {
	id, co := uuid.New(), uuid.New()
	desg, dept, proj := uuid.New(), uuid.New(), uuid.New()
	tx := &moveTx{projects: map[uuid.UUID]string{proj: "ACTIVE"}}
	tx.rec = Record{ID: id, CompanyID: co, Status: StatusActive, Doj: time.Date(2025, 1, 6, 0, 0, 0, 0, time.UTC)}
	tx.views = map[uuid.UUID]View{id: {ID: id, DesignationID: desg, DepartmentID: &dept, Status: StatusActive, Role: RoleEmployee}}
	s := &Service{UoW: moveUoW{tx}, Now: func() time.Time { return time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC) }}
	return s, tx, id, domain.Actor{UserID: uuid.New(), CompanyID: &co, Role: "COMPANY_ADMIN"}
}

func TestClassify(t *testing.T) {
	d1, d2, p1 := uuid.New(), uuid.New(), uuid.New()
	g1, g2 := uuid.New(), uuid.New()
	base := Placement{DepartmentID: &d1, DesignationID: g1}
	cases := []struct {
		name    string
		to      Placement
		profile bool
		typ     string
		changed bool
	}{
		{"nothing", base, false, "", false},
		{"department", Placement{DepartmentID: &d2, DesignationID: g1}, false, MoveTransfer, true},
		{"project set", Placement{DepartmentID: &d1, DesignationID: g1, ProjectID: &p1}, true, MoveTransfer, true},
		{"designation", Placement{DepartmentID: &d1, DesignationID: g2}, false, MovePromotion, true},
		{"both", Placement{DepartmentID: &d2, DesignationID: g2}, true, MoveTransferPromotion, true},
		{"supervisor only (action)", Placement{DepartmentID: &d1, DesignationID: g1, SupervisorID: &p1}, false, MoveTransfer, true},
		{"supervisor only (profile)", Placement{DepartmentID: &d1, DesignationID: g1, SupervisorID: &p1}, true, "", false},
	}
	for _, c := range cases {
		if typ, ch := classify(base, c.to, c.profile); typ != c.typ || ch != c.changed {
			t.Errorf("%s: got %q %v", c.name, typ, ch)
		}
	}
}

func TestRecordTransferAndPromotion(t *testing.T) {
	s, tx, id, a := moveFixture()
	newDept, newDesg := uuid.New(), uuid.New()

	if _, err := s.Record(context.Background(), a, id, MovementInput{EffectiveDate: "2026-06-01", Remarks: "plant move", DepartmentID: &newDept}); err != nil {
		t.Fatal(err)
	}
	if len(tx.moves) != 1 || tx.moves[0].Type != MoveTransfer || tx.moves[0].Source != SourceAction || tx.moves[0].ApprovedBy != a.UserID || *tx.moves[0].New.DepartmentID != newDept {
		t.Fatalf("transfer row: %+v", tx.moves)
	}
	if tx.moves[0].Old.DepartmentID == nil || *tx.moves[0].Old.DepartmentID == newDept {
		t.Fatalf("old placement lost: %+v", tx.moves[0].Old)
	}
	if _, err := s.Record(context.Background(), a, id, MovementInput{Type: MovePromotion, EffectiveDate: "2026-06-10", Remarks: "grade up", DesignationID: &newDesg}); err != nil {
		t.Fatal(err)
	}
	if tx.moves[1].Type != MovePromotion || tx.moves[1].New.DesignationID != newDesg {
		t.Fatalf("promotion row: %+v", tx.moves[1])
	}
	// both audit entries carry previous and new values
	if len(tx.audits) != 2 || tx.audits[0].Action != "EMPLOYEE_TRANSFERRED" || tx.audits[1].Action != "EMPLOYEE_PROMOTED" {
		t.Fatalf("audits: %+v", tx.audits)
	}
	prev, _ := tx.audits[1].Previous.(map[string]any)
	next, _ := tx.audits[1].New.(map[string]any)
	if _, ok := prev["designation"]; !ok || next["effective_date"] != "2026-06-10" || next["remarks"] != "grade up" {
		t.Fatalf("audit diff: %v / %v", prev, next)
	}
}

func TestRecordRules(t *testing.T) {
	s, tx, id, a := moveFixture()
	newDept := uuid.New()
	done, closed := uuid.New(), uuid.New()
	tx.projects[done], tx.projects[closed] = "ACTIVE", "COMPLETED"
	cases := map[string]MovementInput{
		"no date":           {Remarks: "x", DepartmentID: &newDept},
		"future date":       {EffectiveDate: "2026-06-16", Remarks: "x", DepartmentID: &newDept},
		"before joining":    {EffectiveDate: "2025-01-05", Remarks: "x", DepartmentID: &newDept},
		"no remarks":        {EffectiveDate: "2026-06-01", DepartmentID: &newDept},
		"nothing changes":   {EffectiveDate: "2026-06-01", Remarks: "x"},
		"wrong type":        {Type: MovePromotion, EffectiveDate: "2026-06-01", Remarks: "x", DepartmentID: &newDept},
		"completed project": {EffectiveDate: "2026-06-01", Remarks: "x", ProjectID: &closed},
		"unknown project":   {EffectiveDate: "2026-06-01", Remarks: "x", ProjectID: ptr(uuid.New())},
		"same department":   {EffectiveDate: "2026-06-01", Remarks: "x", DepartmentID: tx.views[id].DepartmentID},
		"bad date":          {EffectiveDate: "2026-13-01", Remarks: "x", DepartmentID: &newDept},
	}
	for name, in := range cases {
		if _, err := s.Record(context.Background(), a, id, in); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	if len(tx.moves) != 0 || len(tx.audits) != 0 {
		t.Fatalf("a rejected request left rows behind: %+v", tx.moves)
	}
	if _, err := s.Record(context.Background(), a, id, MovementInput{EffectiveDate: "2026-06-01", Remarks: "start", ProjectID: &done}); err != nil {
		t.Fatalf("an active project must be accepted: %v", err)
	}
	// exited employees cannot move
	tx.rec.Status = StatusExited
	if _, err := s.Record(context.Background(), a, id, MovementInput{EffectiveDate: "2026-06-01", Remarks: "x", DepartmentID: &newDept}); err == nil {
		t.Fatal("exited employee accepted")
	}
}

func ptr[T any](v T) *T { return &v }

func TestProfileUpdateRecordsMovementOnlyWhenPlacementChanges(t *testing.T) {
	s, tx, id, a := moveFixture()
	before := tx.views[id]
	after := before
	after.LocationID = ptr(uuid.New())
	if typ, moved := classify(placementOf(before), placementOf(after), true); !moved || typ != MoveTransfer {
		t.Fatalf("location change must be a transfer: %q %v", typ, moved)
	}
	if err := s.recordMovement(context.Background(), tx, a, before, after, MoveTransfer, SourceProfileUpdate, "", s.today()); err != nil {
		t.Fatal(err)
	}
	if len(tx.moves) != 1 || tx.moves[0].Source != SourceProfileUpdate || tx.moves[0].EffectiveDate.Format(dateLayout) != "2026-06-15" {
		t.Fatalf("%+v", tx.moves)
	}
	// a name or shift edit changes none of the placement fields
	same := before
	same.FirstName = "Renamed"
	if _, moved := classify(placementOf(before), placementOf(same), true); moved {
		t.Fatal("a profile edit without a placement change must not be recorded")
	}
}

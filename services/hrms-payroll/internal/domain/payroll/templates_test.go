package payroll

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
)

// tplTx extends the in-memory fake with template storage, employee matching and structure writes.
type tplTx struct {
	*fakeTx
	tpl      TemplateView
	matched  []MatchedEmployee
	fixed    []uuid.UUID // employees whose structure was written
	tplOf    map[uuid.UUID]uuid.UUID
	closed   int
	apps     []TemplateApplication
	filter   MatchFilter
	structOf map[uuid.UUID]*StructureView
}

func (t *tplTx) Template(context.Context, uuid.UUID) (TemplateView, error) { return t.tpl, nil }
func (t *tplTx) MatchEmployees(_ context.Context, f MatchFilter, _ string, _ int) ([]MatchedEmployee, error) {
	t.filter = f
	return t.matched, nil
}
func (t *tplTx) Employee(_ context.Context, id uuid.UUID) (EmpFacts, error) {
	for _, m := range t.matched {
		if m.ID == id {
			return m.EmpFacts, nil
		}
	}
	return EmpFacts{}, domain.ErrNoRows
}
func (t *tplTx) OpenStructureForUpdate(_ context.Context, id uuid.UUID) (*StructureView, error) {
	return t.structOf[id], nil
}
func (t *tplTx) CloseStructure(context.Context, uuid.UUID, time.Time) error { t.closed++; return nil }

func (t *tplTx) InsertStructure(_ context.Context, emp uuid.UUID, _ time.Time, _, _, _ int64, _ string, _ uuid.UUID) (uuid.UUID, error) {
	t.fixed = append(t.fixed, emp)
	sid := uuid.New()
	if t.tplOf == nil {
		t.tplOf = map[uuid.UUID]uuid.UUID{}
	}
	t.tplOf[sid] = emp
	return sid, nil
}
func (t *tplTx) InsertComponent(context.Context, uuid.UUID, uuid.UUID, int64, *string) error {
	return nil
}
func (t *tplTx) SetStructureTemplate(context.Context, uuid.UUID, uuid.UUID) error { return nil }
func (t *tplTx) ProcessedPeriods(context.Context, uuid.UUID, time.Time) ([]ProcessedPeriod, error) {
	return nil, nil
}
func (t *tplTx) InsertRevisionArrears(context.Context, uuid.UUID, int, int, string, int64, uuid.UUID) error {
	return nil
}
func (t *tplTx) InsertTemplateApplication(_ context.Context, tmpl uuid.UUID, from time.Time, applied, skipped int, ow bool, note string, _ uuid.UUID) (uuid.UUID, error) {
	t.apps = append(t.apps, TemplateApplication{TemplateID: tmpl, EffectiveFrom: from.Format("2006-01-02"), Applied: applied, Skipped: skipped, Overwrite: ow, Note: note})
	return uuid.New(), nil
}

func ptrS(s string) *string { return &s }
func ptrI(i int64) *int64   { return &i }

func tplFixture() (*Service, *tplTx, domain.Actor, uuid.UUID) {
	fx := newFake()
	basic := HeadView{ID: uuid.New(), Code: "BASIC", Name: "Basic", HeadType: "EARNING", CalcType: "FIXED", IsActive: true, IsTaxable: true}
	fx.heads = []HeadView{basic}
	tx := &tplTx{fakeTx: fx, structOf: map[uuid.UUID]*StructureView{}}
	tx.tpl = TemplateView{ID: uuid.New(), Code: "OPR-A", Name: "Operator A", IsActive: true,
		Components: []ComponentView{{HeadID: basic.ID, HeadCode: "BASIC", AmountPaise: 2_000_000}}}
	doj := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	mk := func(code string) MatchedEmployee {
		return MatchedEmployee{EmpFacts: EmpFacts{ID: uuid.New(), Code: code, Name: code, State: "29", DOJ: doj}, Designation: "Operator"}
	}
	fresh, has, draft := mk("E1"), mk("E2"), mk("E3")
	has.CurrentFrom, has.CurrentCTCPaise, has.CurrentGrossPaise = ptrS("2025-06-01"), ptrI(24_000_000), ptrI(2_000_000)
	tx.structOf[has.ID] = &StructureView{ID: uuid.New(), EffectiveFrom: "2025-06-01", MonthlyGrossPaise: 2_000_000}
	draft.InDraftRun = true
	tx.matched = []MatchedEmployee{fresh, has, draft}
	co := uuid.New()
	s := &Service{UoW: fakeUoW{tx}, Clock: func() time.Time { return time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC) }}
	return s, tx, domain.Actor{UserID: uuid.New(), CompanyID: &co, Role: "COMPANY_ADMIN"}, tx.tpl.ID
}

func TestCombineScope(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	tpl := TemplateView{ProjectID: &a, AreaCode: "29"}
	if f, ok := combineScope(tpl, ApplyInput{}); !ok || *f.ProjectID != a || f.AreaCode != "29" || f.LocationID != nil {
		t.Fatalf("template scope alone: %+v %v", f, ok)
	}
	if f, ok := combineScope(TemplateView{}, ApplyInput{ProjectID: &b, AreaCode: "27"}); !ok || *f.ProjectID != b || f.AreaCode != "27" {
		t.Fatalf("filters narrow a global template: %+v %v", f, ok)
	}
	if _, ok := combineScope(tpl, ApplyInput{ProjectID: &b}); ok {
		t.Fatal("a different project than the template's must match nobody")
	}
	if _, ok := combineScope(tpl, ApplyInput{AreaCode: "27"}); ok {
		t.Fatal("a different area than the template's must match nobody")
	}
}

func TestSkipReason(t *testing.T) {
	doj := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	e := MatchedEmployee{EmpFacts: EmpFacts{DOJ: doj}}
	d := func(s string) time.Time { x, _ := time.Parse("2006-01-02", s); return x }
	if r := skipReason(e, d("2026-03-01"), false); r != SkipBeforeJoining {
		t.Fatalf("before joining: %q", r)
	}
	if r := skipReason(e, d("2026-04-01"), false); r != "" {
		t.Fatalf("a new hire is fine: %q", r)
	}
	e.CurrentFrom = ptrS("2026-03-10")
	if r := skipReason(e, d("2026-04-01"), false); r != SkipHasStructure {
		t.Fatalf("existing structure needs overwrite: %q", r)
	}
	if r := skipReason(e, d("2026-04-01"), true); r != "" {
		t.Fatalf("overwrite allows a later start: %q", r)
	}
	if r := skipReason(e, d("2026-03-10"), true); r != SkipNotAfterCurrent {
		t.Fatalf("must start after the current structure: %q", r)
	}
}

func TestPreviewTemplateFlagsAndNeverWrites(t *testing.T) {
	s, tx, a, id := tplFixture()
	pv, err := s.PreviewTemplate(context.Background(), a, id, ApplyInput{EffectiveFrom: "2026-07-01"})
	if err != nil {
		t.Fatal(err)
	}
	if pv.Total != 3 || pv.WillApply != 2 || pv.Skipped != 1 || pv.InDraftRun != 1 {
		t.Fatalf("summary: %+v", pv)
	}
	by := map[string]BulkRow{}
	for _, r := range pv.Rows {
		by[r.EmpCode] = r
	}
	if r := by["E1"]; r.Action != "APPLY" || r.ProposedGrossPaise != 2_000_000 || len(r.Lines) == 0 || r.CurrentCTCPaise != nil {
		t.Fatalf("new hire row: %+v", r)
	}
	if r := by["E2"]; r.Action != "SKIP" || r.SkipReason != SkipHasStructure || !r.HasStructure || *r.CurrentCTCPaise != 24_000_000 || r.ProposedCTCPaise == 0 {
		t.Fatalf("existing-structure row shows current and proposed: %+v", r)
	}
	if r := by["E3"]; !r.InDraftRun || len(r.Warnings) == 0 {
		t.Fatalf("draft-run row must be highlighted: %+v", r)
	}
	if len(tx.fixed) != 0 || len(tx.audits) != 0 || len(tx.apps) != 0 {
		t.Fatal("a preview must not write anything")
	}
	if _, err := s.PreviewTemplate(context.Background(), a, id, ApplyInput{EffectiveFrom: "01-07-2026"}); err == nil {
		t.Fatal("bad date accepted")
	}
}

func TestApplyTemplateCreatesIndividualStructuresAndAudits(t *testing.T) {
	s, tx, a, id := tplFixture()
	res, err := s.ApplyTemplate(context.Background(), a, id, ApplyInput{EffectiveFrom: "2026-07-01", Note: "FY27 fixation"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied != 2 || res.Skipped != 1 || len(tx.fixed) != 2 || tx.closed != 0 {
		t.Fatalf("result %+v fixed=%d closed=%d", res, len(tx.fixed), tx.closed)
	}
	if len(tx.apps) != 1 || tx.apps[0].Applied != 2 || tx.apps[0].EffectiveFrom != "2026-07-01" {
		t.Fatalf("application log: %+v", tx.apps)
	}
	var bulk, fixed int
	for _, x := range tx.audits {
		switch x {
		case "SALARY_TEMPLATE_APPLIED":
			bulk++
		case "SALARY_FIXED":
			fixed++
		}
	}
	if bulk != 1 || fixed != 2 {
		t.Fatalf("audit trail: %v", tx.audits)
	}

	// with overwrite the employee who already has a structure is revised: the open one is closed first
	tx2s, tx2, a2, id2 := tplFixture()
	res, err = tx2s.ApplyTemplate(context.Background(), a2, id2, ApplyInput{EffectiveFrom: "2026-07-01", OverwriteExisting: true})
	if err != nil || res.Applied != 3 || tx2.closed != 1 {
		t.Fatalf("overwrite: %+v err=%v closed=%d", res, err, tx2.closed)
	}

	// an excluded employee is left alone
	s3, tx3, a3, id3 := tplFixture()
	res, err = s3.ApplyTemplate(context.Background(), a3, id3, ApplyInput{EffectiveFrom: "2026-07-01", ExcludeIDs: []uuid.UUID{tx3.matched[0].ID}})
	if err != nil || res.Applied != 1 || res.Rows[0].SkipReason != SkipExcluded {
		t.Fatalf("exclude: %+v err=%v", res, err)
	}
}

func TestApplyTemplateRefusals(t *testing.T) {
	s, tx, a, id := tplFixture()
	tx.tpl.IsActive = false
	if _, err := s.ApplyTemplate(context.Background(), a, id, ApplyInput{EffectiveFrom: "2026-07-01"}); err == nil {
		t.Fatal("an inactive template was applied")
	}
	tx.tpl.IsActive = true
	tx.matched = nil
	if _, err := s.ApplyTemplate(context.Background(), a, id, ApplyInput{EffectiveFrom: "2026-07-01"}); err == nil {
		t.Fatal("applying to nobody must be refused")
	}
	if len(tx.apps) != 0 {
		t.Fatal("nothing applied, nothing logged")
	}
}

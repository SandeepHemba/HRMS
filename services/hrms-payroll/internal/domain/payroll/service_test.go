package payroll

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

var (
	cid   = uuid.New()
	actor = domain.Actor{UserID: uuid.New(), CompanyID: &cid, Role: "COMPANY_ADMIN"}
	now   = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
)

func svc(tx *fakeTx) *Service {
	return &Service{UoW: fakeUoW{tx}, Clock: func() time.Time { return now }}
}

func kindOf(err error) domerr.Kind {
	if e, ok := domerr.As(err); ok {
		return e.Kind
	}
	return 0
}

func TestCompanyContextIsRequired(t *testing.T) {
	_, err := svc(newFake()).ListHeads(context.Background(), domain.Actor{UserID: uuid.New()})
	if kindOf(err) != domerr.KindForbidden {
		t.Fatalf("want forbidden, got %v", err)
	}
}

// ---- payroll rules cannot change while a run is open ------------------------------------

func TestRuleChangesAreBlockedWhileARunIsOpen(t *testing.T) {
	tx := newFake()
	tx.openRuns = 1
	s := svc(tx)
	ctx := context.Background()
	if _, err := s.PutSettings(ctx, actor, SettingsInput{DaysBasis: "FIXED_30", RoundingMode: "NEAREST_RUPEE", AttendanceCutoffDay: 25, DefaultTaxRegime: "NEW"}); kindOf(err) != domerr.KindConflict {
		t.Errorf("settings: %v", err)
	}
	if _, err := s.CreateSlab(ctx, actor, SlabInput{FinancialYear: "2026-27", Regime: "NEW", RateBP: 500}); kindOf(err) != domerr.KindConflict {
		t.Errorf("slab: %v", err)
	}
	if _, err := s.PutParams(ctx, actor, ParamsView{FinancialYear: "2026-27", Regime: "NEW", CessBP: 400}); kindOf(err) != domerr.KindConflict {
		t.Errorf("params: %v", err)
	}
	tx.openRuns = 0
	if _, err := s.PutParams(ctx, actor, ParamsView{FinancialYear: "2026-27", Regime: "NEW", CessBP: 400}); err != nil {
		t.Errorf("no open run should allow the change: %v", err)
	}
}

func TestPutSettingsDefaultsOvertimeMultiplier(t *testing.T) {
	tx := newFake()
	got := make(chan int, 1)
	s := &Service{UoW: fakeUoW{&settingsFake{fakeTx: tx, got: got}}}
	if _, err := s.PutSettings(context.Background(), actor, SettingsInput{DaysBasis: "FIXED_30", RoundingMode: "NEAREST_RUPEE", AttendanceCutoffDay: 25, DefaultTaxRegime: "NEW"}); err != nil {
		t.Fatal(err)
	}
	if v := <-got; v != 20000 {
		t.Fatalf("overtime multiplier defaults to 2x (20000bp), got %d", v)
	}
}

// settingsFake records the overtime multiplier PutSettings persists.
type settingsFake struct {
	*fakeTx
	got chan int
}

func (f *settingsFake) SettingsAt(context.Context, *uuid.UUID) (*SettingsView, error) {
	return nil, nil
}
func (f *settingsFake) UpsertSettings(_ context.Context, in SettingsInput) (SettingsView, error) {
	f.got <- in.OTMultiplierBP
	return SettingsView{ID: uuid.New(), OTMultiplierBP: in.OTMultiplierBP}, nil
}

// ---- salary heads -------------------------------------------------------------------------

func TestHeadDeletionRules(t *testing.T) {
	basic := HeadView{ID: uuid.New(), Code: "BASIC", HeadType: "EARNING", CalcType: "FIXED", IsActive: true}
	sys := HeadView{ID: uuid.New(), Code: "PF_EE", HeadType: "DEDUCTION", CalcType: "STATUTORY", IsSystem: true, IsActive: true}
	f := "40 / 100 * BASIC"
	hra := HeadView{ID: uuid.New(), Code: "HRA", HeadType: "EARNING", CalcType: "PERCENTAGE_OF_HEAD", Formula: &f, IsActive: true}
	tx := newFake()
	tx.heads = []HeadView{basic, sys, hra}
	s := svc(tx)
	ctx := context.Background()

	if _, err := s.DeleteHead(ctx, actor, sys.ID); kindOf(err) != domerr.KindConflict {
		t.Errorf("a system head cannot be deleted: %v", err)
	}
	if _, err := s.DeleteHead(ctx, actor, basic.ID); kindOf(err) != domerr.KindConflict {
		t.Errorf("a head referenced by another head's formula cannot be deleted: %v", err)
	}
	deact, err := s.DeleteHead(ctx, actor, hra.ID)
	if err != nil || deact || len(tx.inserted) != 1 || tx.inserted[0] != "delete" {
		t.Errorf("an unused head is deleted: deact=%v err=%v ops=%v", deact, err, tx.inserted)
	}
}

func TestHeadCodeAndCalcTypeAreValidated(t *testing.T) {
	s := svc(newFake())
	ctx := context.Background()
	for _, code := range []string{"", "1BAD", "has space", "lower_ok_after_upper_but_bad_char!"} {
		if _, err := s.CreateHead(ctx, actor, HeadInput{Code: code, Name: "x", HeadType: "EARNING", CalcType: "FIXED"}); kindOf(err) != domerr.KindValidation {
			t.Errorf("code %q must be rejected: %v", code, err)
		}
	}
	if _, err := s.CreateHead(ctx, actor, HeadInput{Code: "STAT", Name: "x", HeadType: "EARNING", CalcType: "STATUTORY"}); kindOf(err) != domerr.KindValidation {
		t.Errorf("statutory heads are system managed: %v", err)
	}
}

func TestValidateFormula(t *testing.T) {
	tx := newFake()
	tx.heads = []HeadView{{ID: uuid.New(), Code: "BASIC", IsActive: true}}
	s := svc(tx)
	ctx := context.Background()

	ok, err := s.ValidateFormula(ctx, actor, FormulaCheck{Expression: "40 / 100 * BASIC", Sample: map[string]int64{"BASIC": 3000000}})
	if err != nil || !ok.Valid || ok.ResultPaise == nil || *ok.ResultPaise != 1200000 {
		t.Fatalf("valid formula: %+v %v", ok, err)
	}
	unk, _ := s.ValidateFormula(ctx, actor, FormulaCheck{Expression: "BASIC + NOPE"})
	if unk.Valid || len(unk.UnknownHeads) != 1 || unk.UnknownHeads[0] != "NOPE" {
		t.Errorf("unknown head: %+v", unk)
	}
	bad, _ := s.ValidateFormula(ctx, actor, FormulaCheck{Expression: "BASIC +* 2"})
	if bad.Valid || bad.Error == "" {
		t.Errorf("syntax error: %+v", bad)
	}
}

// ---- statutory rules and slab continuity ------------------------------------------------------

func TestCheckSlabsContinuity(t *testing.T) {
	to := func(v int64) *int64 { return &v }
	cases := map[string]struct {
		in   []SlabRange
		fail bool
	}{
		"contiguous with open top": {[]SlabRange{{0, to(300000)}, {300000, to(700000)}, {700000, nil}}, false},
		"empty is fine":            {nil, false},
		"gap":                      {[]SlabRange{{0, to(300000)}, {400000, nil}}, true},
		"overlap":                  {[]SlabRange{{0, to(300000)}, {200000, nil}}, true},
		"starts above zero":        {[]SlabRange{{100000, nil}}, true},
		"no open top":              {[]SlabRange{{0, to(300000)}}, true},
		"slab after open top":      {[]SlabRange{{0, nil}, {300000, nil}}, true},
	}
	for name, c := range cases {
		if err := checkSlabs(c.in); (err != nil) != c.fail {
			t.Errorf("%s: fail=%v err=%v", name, c.fail, err)
		}
	}
}

func TestStatutoryCreateValidation(t *testing.T) {
	s := svc(newFake())
	ctx := context.Background()
	good := `{"ee_bp":1200,"er_bp":1200,"eps_bp":833,"admin_bp":50,"edli_bp":50,"wage_ceiling_paise":1500000,"cap_on_ceiling":true}`
	for name, in := range map[string]StatInput{
		"missing type":   {EffectiveFrom: "2026-04-01", Rules: []byte(good)},
		"bad state":      {ConfigType: "EPF", StateCode: "KA", EffectiveFrom: "2026-04-01", Rules: []byte(good)},
		"bad date":       {ConfigType: "EPF", EffectiveFrom: "01/04/2026", Rules: []byte(good)},
		"EPS above ER":   {ConfigType: "EPF", EffectiveFrom: "2026-04-01", Rules: []byte(`{"ee_bp":1200,"er_bp":500,"eps_bp":833,"admin_bp":50,"edli_bp":50,"wage_ceiling_paise":1500000}`)},
		"unknown fields": {ConfigType: "ESIC", EffectiveFrom: "2026-04-01", Rules: []byte(`{"ee_bp":75,"er_bp":325,"ceiling_paise":2100000,"x":1}`)},
	} {
		if _, err := s.CreateStatutory(ctx, actor, in); kindOf(err) != domerr.KindValidation {
			t.Errorf("%s should be a validation error: %v", name, err)
		}
	}
}

func TestStatutoryResolutionPrefersStateOverAll(t *testing.T) {
	st, err := loadStatutory(context.Background(), statRows{rows: []StatRow{
		{Type: "ESIC", Raw: []byte(`{"ee_bp":50,"er_bp":200,"ceiling_paise":2500000}`)}, // state-specific comes first
		{Type: "ESIC", Raw: []byte(`{"ee_bp":75,"er_bp":325,"ceiling_paise":2100000}`)}, // ALL, ignored
		{Type: "LWF", Raw: []byte(`{"ee_paise":2000,"er_paise":4000,"months":[12]}`)},
	}}, "29", now)
	if err != nil {
		t.Fatal(err)
	}
	if st.ESIC.EEBP != 50 || st.ESIC.Ceiling != 2500000 {
		t.Errorf("first row per type wins: %+v", st.ESIC)
	}
	if st.LWF.EE != 2000 || len(st.LWF.Months) != 1 {
		t.Errorf("lwf: %+v", st.LWF)
	}
	if st.EPF.WageCeiling == 0 {
		t.Error("EPF falls back to the engine defaults")
	}
	if _, err := loadStatutory(context.Background(), statRows{rows: []StatRow{{Type: "EPF", Raw: []byte(`{`)}}}, "29", now); err == nil {
		t.Error("corrupt rules must surface as an error")
	}
}

type statRows struct{ rows []StatRow }

func (s statRows) StatutoryRows(context.Context, string, time.Time) ([]StatRow, error) {
	return s.rows, nil
}

// ---- run state machine -------------------------------------------------------------------------------

func runIn(status string, m, y int) (*fakeTx, uuid.UUID) {
	tx := newFake()
	id := uuid.New()
	tx.runs[id] = &RunView{ID: id, PayMonth: m, PayYear: y, Status: status}
	return tx, id
}

func TestPayrollCannotBeRunForAFutureMonth(t *testing.T) {
	s := svc(newFake())
	ctx := context.Background()
	if _, err := s.CreateRun(ctx, actor, RunInput{Month: 1, Year: 2027}); kindOf(err) != domerr.KindValidation {
		t.Errorf("future month: %v", err)
	}
	if _, err := s.PreviewRun(ctx, actor, RunInput{Month: 1, Year: 2027}, false); kindOf(err) != domerr.KindValidation {
		t.Errorf("preview of a future month: %v", err)
	}
}

func TestOnlyOneRunMayBeOpen(t *testing.T) {
	tx := newFake()
	tx.otherOpen = 1
	if _, err := svc(tx).CreateRun(context.Background(), actor, RunInput{Month: 11, Year: 2026}); kindOf(err) != domerr.KindConflict {
		t.Fatalf("a second open run must be refused: %v", err)
	}
}

func TestOnlyADraftRunCanBeRegenerated(t *testing.T) {
	for _, st := range []string{"PROCESSED", "LOCKED", "PAID"} {
		tx, _ := runIn(st, 11, 2026)
		if _, err := svc(tx).CreateRun(context.Background(), actor, RunInput{Month: 11, Year: 2026}); kindOf(err) != domerr.KindConflict {
			t.Errorf("a %s run must not be regenerated: %v", st, err)
		}
	}
}

func TestProcessRunRequiresADraft(t *testing.T) {
	for _, st := range []string{"PROCESSED", "LOCKED", "PAID"} {
		tx, id := runIn(st, 11, 2026)
		if _, err := svc(tx).ProcessRun(context.Background(), actor, id); kindOf(err) != domerr.KindConflict {
			t.Errorf("processing a %s run: %v", st, err)
		}
	}
	if _, err := svc(newFake()).ProcessRun(context.Background(), actor, uuid.New()); err == nil {
		t.Error("an unknown run must fail")
	}
}

func TestLockRunRequiresAProcessedRunAndStorage(t *testing.T) {
	tx, id := runIn("PROCESSED", 11, 2026)
	if _, err := svc(tx).LockRun(context.Background(), actor, id); kindOf(err) != domerr.KindUnavailable {
		t.Errorf("without object storage the run cannot be locked: %v", err)
	}
	for _, st := range []string{"DRAFT", "LOCKED", "PAID"} {
		tx, id := runIn(st, 11, 2026)
		s := svc(tx)
		s.Store = noStore{}
		if _, err := s.LockRun(context.Background(), actor, id); kindOf(err) != domerr.KindConflict {
			t.Errorf("locking a %s run: %v", st, err)
		}
	}
}

type noStore struct{}

func (noStore) Put(context.Context, string, io.Reader, int64, string) error { return nil }
func (noStore) PresignGet(context.Context, string, string) (string, time.Time, error) {
	return "", time.Time{}, nil
}

func TestMarkPaidRequiresALockedRun(t *testing.T) {
	for _, st := range []string{"DRAFT", "PROCESSED", "PAID"} {
		tx, id := runIn(st, 11, 2026)
		if _, err := svc(tx).MarkPaid(context.Background(), actor, id); kindOf(err) != domerr.KindConflict {
			t.Errorf("paying a %s run: %v", st, err)
		}
	}
	tx, id := runIn("LOCKED", 11, 2026)
	out, err := svc(tx).MarkPaid(context.Background(), actor, id)
	if err != nil || out.Status != "PAID" {
		t.Fatalf("a locked run can be paid: %+v %v", out, err)
	}
	if len(tx.audits) != 1 || tx.audits[0] != "PAYROLL_RUN_PAID" {
		t.Errorf("payment is audited: %v", tx.audits)
	}
}

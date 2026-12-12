package payroll

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// retroFake is a fakeTx with one adjustment, a source run and dated salary structures.
type retroFake struct {
	*fakeTx
	rec      RetroRecord
	saved    *RetroPricing
	saves    int
	src      RetroSource
	history  []datedStructure
	restored bool
}

type datedStructure struct {
	from time.Time
	row  StructRow
}

func (f *retroFake) RetroForUpdate(context.Context, uuid.UUID) (RetroRecord, error) {
	r := f.rec
	if f.saved != nil {
		r.Gross, r.Statutory, r.TDS, r.Net = f.saved.Gross, f.saved.Statutory, f.saved.TDS, f.saved.Net
	}
	return r, nil
}
func (f *retroFake) RetroSource(context.Context, uuid.UUID, uuid.UUID) (RetroSource, error) {
	return f.src, nil
}
func (f *retroFake) RetroEmployee(context.Context, uuid.UUID) (EmpRow, error) {
	return EmpRow{ID: f.rec.EmployeeID, Gender: "M"}, nil
}
func (f *retroFake) StructuresInForce(_ context.Context, on time.Time) ([]StructRow, error) {
	var in *StructRow
	var at time.Time
	for i := range f.history {
		if !f.history[i].from.After(on) && f.history[i].from.After(at) {
			at, in = f.history[i].from, &f.history[i].row
		}
	}
	if in == nil {
		return nil, nil
	}
	r := *in
	r.EmployeeID = f.rec.EmployeeID
	return []StructRow{r}, nil
}
func (f *retroFake) SaveRetroPricing(_ context.Context, _ uuid.UUID, p RetroPricing) (bool, error) {
	if f.rec.Status != RetroPending && f.rec.Status != RetroVoid {
		return false, nil
	}
	f.saves++
	f.saved = &p
	f.rec.Status = p.Status
	return true, nil
}

func newRetroFake() *retroFake {
	fx := newFake() // current settings: CALENDAR_DAYS, which the source run did not use
	basic, spl := uuid.New(), uuid.New()
	fx.heads = []HeadView{
		{ID: basic, Code: "BASIC", HeadType: "EARNING", CalcType: "FIXED", IsTaxable: true, IsPFWage: true, IsESIWage: true, IsPTWage: true, IsActive: true},
		{ID: spl, Code: "SPL_ALLOW", HeadType: "EARNING", CalcType: "FIXED", IsTaxable: true, IsESIWage: true, IsPTWage: true, IsActive: true},
	}
	sid := uuid.New()
	row := func(b, s int64) StructRow {
		return StructRow{ID: sid, Gross: b + s, Comps: []StructComp{{Code: "BASIC", Amount: b * 100}, {Code: "SPL_ALLOW", Amount: s * 100}}}
	}
	emp, run := uuid.New(), uuid.New()
	return &retroFake{
		fakeTx: fx,
		rec:    RetroRecord{ID: uuid.New(), EmployeeID: emp, RunID: run, Status: RetroPending, SourceMonth: 7, SourceYear: 2026},
		history: []datedStructure{
			{time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), row(30000, 20000)}, // ₹50,000 in the source month
			{time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), row(48000, 32000)}, // a later hike to ₹80,000
		},
		src: RetroSource{Status: "PAID", Month: 7, Year: 2026,
			CutoffStart: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), CutoffEnd: time.Date(2026, 7, 31, 0, 0, 0, 0, time.UTC),
			Settings: []SettingsView{{ID: uuid.New(), DaysBasis: "FIXED_30", RoundingMode: "NEAREST_RUPEE", AttendanceCutoffDay: 31, DefaultTaxRegime: "NEW", OTMultiplierBP: 20000}},
			Item: &PaidItem{ID: uuid.New(), LOPDays: 3, BasisDays: 30, Gross: 4500000, Net: 4300000, LineAmounts: map[string]int64{},
				Snapshot: map[string]any{"regime": "NEW", "ytd_gross_paise": float64(0), "ytd_tds_paise": float64(0)}}},
	}
}

func price(t *testing.T, f *retroFake, delta float64) RetroPricing {
	t.Helper()
	f.rec.DaysDelta = delta
	s := &Service{UoW: fakeUoW{f}}
	if _, err := s.priceRetro(context.Background(), f, uuid.New(), f.rec.ID, true); err != nil {
		t.Fatal(err)
	}
	return *f.saved
}

func rup(v int64) int64 { return v * 100 }

func TestRetroPricingUsesFrozenSettingsAndHistoricalStructure(t *testing.T) {
	f := newRetroFake()
	p := price(t, f, 1)
	// FIXED_30 from the run (the live settings say CALENDAR_DAYS, which would give 968+645 = 1613), on ₹50,000, not ₹80,000
	if p.Status != RetroPending || *p.Gross != rup(1667) {
		t.Fatalf("one missed day on 50,000/30: %+v gross=%d", p.Status, *p.Gross)
	}
	if *p.Net != rup(1667) || *p.Statutory != 0 || *p.TDS != 0 {
		t.Errorf("net=%d statutory=%d tds=%d", *p.Net, *p.Statutory, *p.TDS)
	}
	if *p.OriginalNet != 4300000 {
		t.Errorf("original net must come from the source payslip: %d", *p.OriginalNet)
	}
	if *p.Taxable != *p.Gross {
		t.Errorf("taxable amount is kept for next-run inclusion: %d", *p.Taxable)
	}
}

func TestRetroPricingRepeatEditsNeverDoublePay(t *testing.T) {
	f := newRetroFake()
	if g := *price(t, f, 1).Gross; g != rup(1667) {
		t.Fatalf("add day: %d", g)
	}
	if g := *price(t, f, 2).Gross; g != rup(3333) { // 2000 + 1333, not 1667 + 1667
		t.Fatalf("add a second day: %d", g)
	}
	if g := *price(t, f, 1).Gross; g != rup(1667) {
		t.Fatalf("revert one: %d", g)
	}
	again := price(t, f, 1)
	if *again.Gross != rup(1667) || again.Status != RetroPending {
		t.Fatalf("re-pricing the same state must give the same price: %+v", again)
	}
	v := price(t, f, 0)
	if v.Status != RetroVoid || *v.Gross != 0 || *v.Net != 0 || *v.Statutory != 0 || *v.TDS != 0 || *v.Taxable != 0 {
		t.Fatalf("reverting to zero must void with zero amounts: %+v", v)
	}
	if r := price(t, f, 1); r.Status != RetroPending || *r.Gross != rup(1667) {
		t.Fatalf("a voided adjustment re-opens when a day is added again: %+v", r)
	}
}

func TestRetroPricingRefusesSettledAdjustments(t *testing.T) {
	for _, st := range []string{RetroQueued, RetroPaid, RetroCancel} {
		f := newRetroFake()
		f.rec.Status, f.rec.DaysDelta = st, 1
		s := &Service{UoW: fakeUoW{f}}
		_, err := s.priceRetro(context.Background(), f, uuid.New(), f.rec.ID, true)
		if kindOf(err) != domerr.KindConflict || f.saves != 0 {
			t.Errorf("%s: err=%v saves=%d (a settled adjustment must not be re-priced)", st, err, f.saves)
		}
	}
	// the guard also holds at the write: an adjustment settled between read and save is not overwritten
	f := newRetroFake()
	f.rec.DaysDelta = 1
	f.rec.Status = RetroPending
	g := &settleOnSave{retroFake: f}
	s := &Service{UoW: fakeUoW{g}}
	if _, err := s.priceRetro(context.Background(), g, uuid.New(), f.rec.ID, true); kindOf(err) != domerr.KindConflict {
		t.Errorf("lost race must be a conflict: %v", err)
	}
}

type settleOnSave struct{ *retroFake }

func (s *settleOnSave) SaveRetroPricing(context.Context, uuid.UUID, RetroPricing) (bool, error) {
	return false, nil
}

func TestRetroPricingEdgeCases(t *testing.T) {
	// more days than were deducted: capped at the whole deduction (3 days lost, 5 claimed)
	f := newRetroFake()
	p := price(t, f, 5)
	if *p.Gross != rup(5000) {
		t.Errorf("capped at the 3 deducted days (₹5,000): %d", *p.Gross)
	}
	d := p.Detail.(map[string]any)
	if d["clamped"] != true {
		t.Errorf("clamping must be recorded: %v", d["clamped"])
	}
	// no payslip in the source run: stays pending, unpriced, explained
	f = newRetroFake()
	f.src.Item = nil
	p = price(t, f, 1)
	if p.Status != RetroPending || p.Gross != nil || p.Detail.(map[string]any)["error"] == nil {
		t.Errorf("unpriceable: %+v", p)
	}
	// no structure in force that month
	f = newRetroFake()
	f.history = nil
	if p = price(t, f, 1); p.Gross != nil || p.Detail.(map[string]any)["error"] == nil {
		t.Errorf("no structure: %+v", p)
	}
}

func TestRetroOfAMonthNeverAtWorkRestoresItsRestDaysOnce(t *testing.T) {
	// July paid nothing: 31 days lost, 4 of them weekly offs forfeited because no day was worked
	f := newRetroFake()
	f.src.Item.LOPDays, f.src.Item.Gross, f.src.Item.Net = 30, 0, 0
	f.src.Item.Snapshot["unworked_rest_half"] = float64(8)
	one := price(t, f, 1)
	if *one.Gross != rup(8333) { // 1 recovered day + 4 rest days on 50,000 / 30
		t.Fatalf("first recovery brings the rest days back: %d", *one.Gross)
	}
	f.restored = true // that adjustment has been queued or paid
	f.rec.Status, f.saved = RetroPending, nil
	if g := *price(t, f, 1).Gross; g != rup(1667) {
		t.Fatalf("a later adjustment must not pay them again: %d", g)
	}
}

func (f *retroFake) RetroRecovered(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (bool, error) {
	return f.restored, nil
}

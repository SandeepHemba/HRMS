package engine

import (
	"math"
	"math/big"
	"testing"
	"time"
)

func eq(t *testing.T, name string, got, want Paise) {
	t.Helper()
	if got != want {
		t.Errorf("%s: got %d want %d", name, got, want)
	}
}

func TestRounding(t *testing.T) {
	x := big.NewRat(2806451611, 1000) // 2806451.611 paise = ₹28064.51611
	eq(t, "nearest", RoundRat(x, RoundNearestRupee), 2806500)
	eq(t, "up", RoundRat(x, RoundUp), 2806500)
	eq(t, "down", RoundRat(x, RoundDown), 2806400)
	eq(t, "exact2", RoundRat(x, RoundExact2), 2806452)
	eq(t, "half-up", RoundRat(big.NewRat(5000, 1), RoundNearestRupee), 5000)
	eq(t, "half-up .5", RoundRat(big.NewRat(150, 1), RoundNearestRupee), 200)
	eq(t, "exact rupee up", RoundRat(big.NewRat(300, 1), RoundUp), 300)
}

func TestProrationCalendarVsFixed(t *testing.T) {
	basic := Rupees(30000)
	lop := 4 // 2 days in half-days; December 2026 has 31 days
	cal := BasisDays(CalendarDays, 2026, time.December)
	eq(t, "calendar basis", int64(cal), 31)
	eq(t, "calendar", Prorate(basic, cal, PayableHalfDays(cal, lop), RoundNearestRupee), Rupees(28065))
	eq(t, "fixed30", Prorate(basic, 30, PayableHalfDays(30, lop), RoundNearestRupee), Rupees(28000))
	eq(t, "fixed26", Prorate(basic, 26, PayableHalfDays(26, lop), RoundNearestRupee), Rupees(27692))
	eq(t, "feb leap-less", int64(BasisDays(CalendarDays, 2027, time.February)), 28)
	eq(t, "half-day lop", Prorate(Rupees(31000), 31, PayableHalfDays(31, 1), RoundExact2), 3100000-50000) // 0.5 day = ₹500
	eq(t, "lop beyond basis clamps", int64(PayableHalfDays(30, 100)), 0)
	eq(t, "no lop full", Prorate(basic, 30, PayableHalfDays(30, 0), RoundNearestRupee), basic)
}

func TestEPFCeiling(t *testing.T) {
	c := ComputeEPF(Rupees(40000), DefaultEPF)
	eq(t, "ee capped", c.EE, Rupees(1800))
	eq(t, "er capped", c.ER, Rupees(1800))
	eq(t, "eps", c.EPS, Rupees(1250))
	eq(t, "epf er", c.EPFER, Rupees(550))
	eq(t, "er = eps+epf", c.EPS+c.EPFER, c.ER)
	u := DefaultEPF
	u.CapOnCeiling = false
	c = ComputeEPF(Rupees(40000), u)
	eq(t, "ee uncapped", c.EE, Rupees(4800))
	eq(t, "eps still capped", c.EPS, Rupees(1250))
	c = ComputeEPF(Rupees(10000), DefaultEPF)
	eq(t, "below ceiling ee", c.EE, Rupees(1200))
	eq(t, "below ceiling eps", c.EPS, Rupees(833))
}

func TestESICThreshold(t *testing.T) {
	ee, er := ComputeESIC(Rupees(21000), DefaultESIC)
	eq(t, "ee at ceiling", ee, Rupees(158))
	eq(t, "er at ceiling", er, Rupees(683))
	ee, er = ComputeESIC(Rupees(21001), DefaultESIC)
	eq(t, "ee over", ee, 0)
	eq(t, "er over", er, 0)
	ee, _ = ComputeESIC(Rupees(15000), DefaultESIC)
	eq(t, "ee 15000", ee, Rupees(113)) // 112.5 rounded up
}

func TestPTSlabs(t *testing.T) {
	kar := PTConfig{Slabs: []PTSlab{{Min: 0, Max: Rupees(24999), Amount: 0}, {Min: Rupees(25000), Amount: Rupees(200)}, {Min: Rupees(25000), Amount: Rupees(300), Month: 2}}}
	eq(t, "below", ComputePT(Rupees(20000), "M", 5, kar), 0)
	eq(t, "slab", ComputePT(Rupees(30000), "M", 5, kar), Rupees(200))
	eq(t, "feb override", ComputePT(Rupees(30000), "M", 2, kar), Rupees(300))
	mh := PTConfig{Slabs: []PTSlab{{Min: 0, Max: Rupees(7500), Amount: 0, Gender: "M"}, {Min: Rupees(7501), Max: Rupees(10000), Amount: Rupees(175), Gender: "M"},
		{Min: 0, Max: Rupees(25000), Amount: 0, Gender: "F"}, {Min: Rupees(10001), Amount: Rupees(200)}}}
	eq(t, "female exempt", ComputePT(Rupees(20000), "F", 6, mh), 0)
	eq(t, "male slab", ComputePT(Rupees(9000), "M", 6, mh), Rupees(175))
	half := PTConfig{Slabs: []PTSlab{{Min: 0, Amount: Rupees(1250)}}, Months: []int{9, 3}}
	eq(t, "half-yearly off", ComputePT(Rupees(30000), "M", 5, half), 0)
	eq(t, "half-yearly on", ComputePT(Rupees(30000), "M", 9, half), Rupees(1250))
}

func TestLWFAndBonus(t *testing.T) {
	ee, er := ComputeLWF(6, LWFConfig{EE: Rupees(20), ER: Rupees(40), Months: []int{6, 12}})
	eq(t, "lwf ee", ee, Rupees(20))
	eq(t, "lwf er", er, Rupees(40))
	ee, _ = ComputeLWF(7, LWFConfig{EE: Rupees(20), Months: []int{6, 12}})
	eq(t, "lwf off", ee, 0)
	b := BonusConfig{PctBP: 833, CalcCeiling: Rupees(7000), Eligible: Rupees(21000)}
	eq(t, "bonus", ComputeBonus(Rupees(15000), b), Rupees(583))
	eq(t, "bonus ineligible", ComputeBonus(Rupees(25000), b), 0)
}

func TestTDSOldVsNew(t *testing.T) {
	gross := Rupees(1500000)
	nt := TaxableIncome(gross, NewRegime, DefaultNewRegime, Declaration{})
	eq(t, "new taxable", nt, Rupees(1425000))
	eq(t, "new tax", AnnualTax(nt, DefaultNewRegime), Rupees(97500))
	d := Declaration{Sec80C: Rupees(200000), Sec80D: Rupees(25000), NPS80CCD1B: Rupees(50000), HRAExemption: Rupees(100000)}
	ot := TaxableIncome(gross, OldRegime, DefaultOldRegime, d)
	eq(t, "old taxable (80C capped)", ot, Rupees(1125000))
	eq(t, "old tax", AnnualTax(ot, DefaultOldRegime), Rupees(156000))
	eq(t, "new regime ignores declarations", TaxableIncome(gross, NewRegime, DefaultNewRegime, d), nt)
	eq(t, "87A new full rebate", AnnualTax(Rupees(1200000), DefaultNewRegime), 0)
	eq(t, "marginal relief", AnnualTax(Rupees(1205000), DefaultNewRegime), Rupees(5200))
	eq(t, "87A old", AnnualTax(Rupees(500000), DefaultOldRegime), 0)
}

func TestMonthlyTDSProjection(t *testing.T) {
	// ₹1.5L/month from April, new regime: annual 18L -> taxable 17.25L.
	r := MonthlyTDS(TDSInput{Regime: NewRegime, Config: DefaultNewRegime, CurrentGross: Rupees(150000), MonthIdx: 0})
	eq(t, "projected", r.ProjectedGross, Rupees(1800000))
	eq(t, "annual tax", r.AnnualTax, Rupees(150800)) // (20000+40000+60000+25000)*1.04
	eq(t, "april tds", r.MonthlyTDS, Rupees(12567))  // 150800/12 = 12566.67
	// Last month absorbs the remainder.
	r = MonthlyTDS(TDSInput{Regime: NewRegime, Config: DefaultNewRegime, CurrentGross: Rupees(150000), MonthIdx: 11, YTDGross: Rupees(1650000), YTDTDS: Rupees(138237)})
	eq(t, "march tds", r.MonthlyTDS, Rupees(12563))
	// Over-deducted so far -> no negative TDS.
	r = MonthlyTDS(TDSInput{Regime: NewRegime, Config: DefaultNewRegime, CurrentGross: Rupees(150000), MonthIdx: 5, YTDGross: Rupees(900000), YTDTDS: Rupees(900000)})
	eq(t, "no negative", r.MonthlyTDS, 0)
}

func TestFormula(t *testing.T) {
	look := func(c string) (Paise, bool) {
		v, ok := map[string]Paise{"BASIC": Rupees(30000), "DA": Rupees(2000)}[c]
		return v, ok
	}
	f, err := ParseFormula("0.40 * BASIC")
	if err != nil {
		t.Fatal(err)
	}
	v, _ := f.Eval(look)
	eq(t, "0.40*BASIC", RoundRat(v, RoundExact2), Rupees(12000))
	f, _ = ParseFormula("(BASIC + DA) * 12 / 100")
	v, _ = f.Eval(look)
	eq(t, "paren", RoundRat(v, RoundExact2), Rupees(3840))
	f, _ = ParseFormula("MAX(BASIC, 50000) - MIN(DA, 1)")
	v, _ = f.Eval(look)
	eq(t, "minmax", RoundRat(v, RoundExact2), Rupees(50000)-100)
	f, _ = ParseFormula("BASIC / 3")
	v, _ = f.Eval(look)
	eq(t, "exact third", RoundRat(v, RoundExact2), 1000000)
	for _, bad := range []string{"", "BASIC +", "os.Exit(1)", "BASIC; DROP", "1 +* 2", "FOO(1,2)", "((1)", "BASIC $ 2"} {
		if _, err := ParseFormula(bad); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
	f, _ = ParseFormula("BASIC / 0")
	if _, err := f.Eval(look); err == nil {
		t.Error("expected division by zero")
	}
	f, _ = ParseFormula("NOPE * 2")
	if _, err := f.Eval(look); err == nil {
		t.Error("expected unknown head")
	}
}

func testHeads() []HeadDef {
	return []HeadDef{
		{Code: "BASIC", Type: Earning, Calc: CalcFixed, Taxable: true, PFWage: true, ESIWage: true, PTWage: true},
		{Code: "HRA", Type: Earning, Calc: CalcPctOfHead, Formula: PercentFormula("40", "BASIC"), Taxable: true, ESIWage: true, PTWage: true},
		{Code: "SPL_ALLOW", Type: Earning, Calc: CalcFixed, Taxable: true, ESIWage: true, PTWage: true},
	}
}

func TestStructureCycleAndUnknown(t *testing.T) {
	_, err := ResolveStructure([]HeadDef{{Code: "A", Calc: CalcFormula, Formula: "B"}, {Code: "B", Calc: CalcFormula, Formula: "A"}}, nil)
	if err == nil {
		t.Error("expected cycle error")
	}
	_, err = ResolveStructure([]HeadDef{{Code: "A", Calc: CalcFormula, Formula: "ZZZ"}}, nil)
	if err == nil {
		t.Error("expected unknown head error")
	}
	out, err := ResolveStructure(testHeads(), map[string]Paise{"BASIC": Rupees(30000), "SPL_ALLOW": Rupees(8000)})
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "hra", out["HRA"], Rupees(12000))
}

func baseInput() EmployeeInput {
	return EmployeeInput{
		Year: 2026, Month: time.December, Gender: "M", Heads: testHeads(),
		Fixed:    map[string]Paise{"BASIC": Rupees(30000), "SPL_ALLOW": Rupees(8000)},
		Settings: Settings{DaysBasis: CalendarDays, Rounding: RoundNearestRupee, OTMultiBP: 20000},
		Statutory: Statutory{EPF: DefaultEPF, ESIC: DefaultESIC,
			PT: PTConfig{Slabs: []PTSlab{{Min: Rupees(25000), Amount: Rupees(200)}}}},
		Regime: NewRegime, RegimeCfg: DefaultNewRegime,
	}
}

func TestComputeFullMonth(t *testing.T) {
	r, err := Compute(baseInput())
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "gross", r.Gross, Rupees(50000))
	var pf, pt Paise
	for _, l := range r.Lines {
		switch l.Code {
		case "PF_EE":
			pf = l.Amount
		case "PT":
			pt = l.Amount
		case "ESI_EE":
			t.Error("ESIC must not apply above ceiling")
		}
	}
	eq(t, "pf ee capped", pf, Rupees(1800))
	eq(t, "pt", pt, Rupees(200))
	eq(t, "net identity", r.Net, r.Gross-r.Deductions)
	eq(t, "no tds (projected 6L < rebate)", r.TDS.MonthlyTDS, 0)
}

func TestComputeLOPArrearsOT(t *testing.T) {
	in := baseInput()
	in.Settings.DaysBasis = Fixed30
	in.LOPHalfDays = 4
	in.ArrearsPaise = Rupees(5000)
	in.OTMinutes = 120
	r, err := Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Paise{}
	for _, l := range r.Lines {
		got[l.Code] = l.Amount
	}
	eq(t, "basic prorated 28/30", got["BASIC"], Rupees(28000))
	eq(t, "hra prorated", got["HRA"], Rupees(11200))
	eq(t, "spl prorated", got["SPL_ALLOW"], Rupees(7467)) // 7466.67
	eq(t, "arrears line", got["ARREARS"], Rupees(5000))
	// OT: 50000/(30*8h) per hour = 208.33; 2h at 2x = 833.33 -> ₹833
	eq(t, "ot", got["OT_PAY"], Rupees(833))
	eq(t, "gross", r.Gross, Rupees(28000+11200+7467+5000+833))
}

func TestComputeESICApplies(t *testing.T) {
	in := baseInput()
	in.Fixed = map[string]Paise{"BASIC": Rupees(10000), "SPL_ALLOW": Rupees(4000)}
	r, err := Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Paise{}
	for _, l := range r.Lines {
		got[l.Code] = l.Amount
	}
	eq(t, "gross 18000", r.Gross, Rupees(18000))
	eq(t, "esi ee 135", got["ESI_EE"], Rupees(135))
	eq(t, "pf ee 1200", got["PF_EE"], Rupees(1200))
	eq(t, "no pt below slab", got["PT"], 0)
}

func TestRecoveriesNeverNegativeNet(t *testing.T) {
	in := baseInput()
	in.Loan = Rupees(900000)
	r, err := Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	if r.Net < 0 {
		t.Fatalf("net negative: %d", r.Net)
	}
}

func TestAdvanceIsDeductedApartFromLoans(t *testing.T) {
	in := baseInput()
	in.Loan, in.Advance = Rupees(3000), Rupees(2000)
	r, err := Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Paise{}
	for _, l := range r.Lines {
		got[l.Code] = l.Amount
	}
	eq(t, "loan", got["LOAN_DED"], Rupees(3000))
	eq(t, "advance", got["ADVANCE_DED"], Rupees(2000))
	eq(t, "net identity", r.Net, r.Gross-r.Deductions)
}

func TestFormulaOverflowRejected(t *testing.T) {
	f, err := ParseFormula("99999999999999999999 * BASIC")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Eval(func(string) (Paise, bool) { return 1000000, true }); err == nil {
		t.Fatal("expected out-of-range error, got a wrapped value")
	}
	if got := RoundRat(new(big.Rat).SetInt(new(big.Int).Lsh(big.NewInt(1), 70)), RoundExact2); got != math.MaxInt64 {
		t.Fatalf("RoundRat must saturate, got %d", got)
	}
}

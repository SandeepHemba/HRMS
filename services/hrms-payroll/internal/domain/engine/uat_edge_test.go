package engine

import (
	"testing"
	"time"
)

func uatInput(basic, hra, spl int64) EmployeeInput {
	return EmployeeInput{
		Year: 2026, Month: time.November,
		Heads: []HeadDef{
			{Code: "BASIC", Type: Earning, Calc: CalcFixed, PFWage: true, ESIWage: true, PTWage: true, Taxable: true},
			{Code: "HRA", Type: Earning, Calc: CalcFixed, ESIWage: true, PTWage: true, Taxable: true},
			{Code: "SPL_ALLOW", Type: Earning, Calc: CalcFixed, ESIWage: true, PTWage: true, Taxable: true},
		},
		Fixed:    map[string]Paise{"BASIC": Rupees(basic), "HRA": Rupees(hra), "SPL_ALLOW": Rupees(spl)},
		Settings: Settings{DaysBasis: CalendarDays, Rounding: RoundNearestRupee, OTMultiBP: 20000},
		Statutory: Statutory{EPF: DefaultEPF, ESIC: DefaultESIC,
			PT:  PTConfig{Slabs: []PTSlab{{Min: 0, Max: Rupees(24999), Amount: 0}, {Min: Rupees(25000), Amount: Rupees(200)}, {Min: Rupees(25000), Amount: Rupees(300), Month: 2}}},
			LWF: LWFConfig{EE: Rupees(20), ER: Rupees(40), Months: []int{12}}},
		Regime: NewRegime, RegimeCfg: DefaultNewRegime,
	}
}

func amountOf(r Result, code string) (t Paise) {
	for _, l := range r.Lines {
		if l.Code == code {
			t += l.Amount
		}
	}
	return t
}

func mustCompute(t *testing.T, in EmployeeInput) Result {
	t.Helper()
	r, err := Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	if r.Net < 0 || r.Net != r.Gross-r.Deductions {
		t.Fatalf("broken totals: gross %d deductions %d net %d", r.Gross, r.Deductions, r.Net)
	}
	return r
}

func TestEPFBoundaries(t *testing.T) {
	for _, c := range []struct{ basic, ee int64 }{{14999, 1800}, {14000, 1680}, {15000, 1800}, {40000, 1800}, {10000, 1200}} {
		eq(t, "PF", amountOf(mustCompute(t, uatInput(c.basic, 0, 0)), "PF_EE"), Rupees(c.ee))
	}
	in := uatInput(40000, 0, 0)
	in.Statutory.EPF.CapOnCeiling = false
	eq(t, "uncapped PF", amountOf(mustCompute(t, in), "PF_EE"), Rupees(4800))
	// loss of pay takes basic below the ceiling: 15000 * 28/30 = 14000
	in = uatInput(15000, 0, 0)
	in.LOPHalfDays = 4
	eq(t, "LOP-reduced PF", amountOf(mustCompute(t, in), "PF_EE"), Rupees(1680))
}

func TestESICBoundariesAndOvertime(t *testing.T) {
	r := mustCompute(t, uatInput(12000, 4800, 4200)) // 21,000
	eq(t, "ee at ceiling", amountOf(r, "ESI_EE"), Rupees(158))
	eq(t, "er at ceiling", amountOf(r, "ESI_ER"), Rupees(683))
	eq(t, "one rupee over", amountOf(mustCompute(t, uatInput(12000, 4800, 4201)), "ESI_EE"), 0)
	in := uatInput(10000, 4000, 6000) // 20,000 plus overtime that lifts the month past the ceiling
	in.OTMinutes = 20 * 60
	r = mustCompute(t, in)
	if r.Gross <= Rupees(21000) {
		t.Fatalf("setup: overtime must cross the ceiling, gross %d", r.Gross)
	}
	eq(t, "overtime does not end coverage; it is charged", amountOf(r, "ESI_EE"), Pct(r.Gross, 75, 10000, RoundUp))
}

func TestPTThresholdAndFebruary(t *testing.T) {
	eq(t, "below", amountOf(mustCompute(t, uatInput(14999, 5000, 5000)), "PT"), 0)
	eq(t, "at", amountOf(mustCompute(t, uatInput(15000, 5000, 5000)), "PT"), Rupees(200))
	in := uatInput(15000, 5000, 5000)
	in.Month = time.February
	eq(t, "february", amountOf(mustCompute(t, in), "PT"), Rupees(300))
}

func TestFullMonthLossOfPayIsZero(t *testing.T) {
	in := uatInput(30000, 12000, 8000)
	in.Month, in.LOPHalfDays = time.December, 62 // December is an LWF month
	in.Loan, in.Advance = Rupees(4000), Rupees(3000)
	r := mustCompute(t, in)
	for _, v := range []Paise{r.Gross, r.Deductions, r.Net, r.EmployerCost, r.TDS.MonthlyTDS} {
		eq(t, "everything zero", v, 0)
	}
	if len(r.Shortfall) != 2 {
		t.Fatalf("both recoveries stay owed: %+v", r.Shortfall)
	}
}

func TestDeductionsNeverMakeNetNegative(t *testing.T) {
	in := uatInput(10000, 0, 0)
	in.ArrearsRecovery = Rupees(9500)
	in.Retro = []RetroPay{{Label: "Oct 2026", Gross: -Rupees(2000)}}
	in.Manual = []ManualLine{{Code: "MANUAL_1", Name: "Damage", Type: Deduct, Amount: Rupees(5000)}}
	in.Loan, in.Advance = Rupees(4000), Rupees(3000)
	r := mustCompute(t, in)
	eq(t, "net", r.Net, 0)
	eq(t, "PF is still remitted in full", amountOf(r, "PF_EE"), Rupees(1200))
	var short Paise
	for _, l := range r.Shortfall {
		short += l.Amount
	}
	eq(t, "what was not taken is reported", short, Rupees(9500+2000+5000+4000+3000-(10000-1200-75)))
}

func TestManualLines(t *testing.T) {
	base := mustCompute(t, uatInput(10000, 4000, 6000))
	in := uatInput(10000, 4000, 6000)
	in.Manual = []ManualLine{
		{Code: "MANUAL_1", Name: "Festival award", Type: Earning, Amount: Rupees(5000), Taxable: true},
		{Code: "MANUAL_2", Name: "Canteen", Type: Deduct, Amount: Rupees(500)},
	}
	r := mustCompute(t, in)
	eq(t, "gross", r.Gross, base.Gross+Rupees(5000))
	eq(t, "net", r.Net, base.Net+Rupees(4500))
	eq(t, "a free one-off is outside PF", amountOf(r, "PF_EE"), amountOf(base, "PF_EE"))
	eq(t, "and does not end ESIC coverage", amountOf(r, "ESI_EE"), amountOf(base, "ESI_EE"))
}

func TestTDSLevels(t *testing.T) {
	eq(t, "low earner", mustCompute(t, uatInput(10000, 4000, 6000)).TDS.MonthlyTDS, 0)
	high := uatInput(100000, 40000, 60000)
	high.Month = time.April
	r := mustCompute(t, high)
	if r.TDS.MonthlyTDS <= 0 || r.TDS.MonthlyTDS%100 != 0 {
		t.Fatalf("expected whole-rupee TDS: %+v", r.TDS)
	}
	// 4% cess: 24,00,000 gross - 75,000 = 23,25,000 -> slab tax 2,81,250 -> with cess 2,92,500
	eq(t, "cess", AnnualTax(Rupees(2325000), DefaultNewRegime), Rupees(292500))
}

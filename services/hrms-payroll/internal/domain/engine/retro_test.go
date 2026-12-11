package engine

import "testing"

func retroPrice(t *testing.T, in EmployeeInput, deltaHalf int) RetroResult {
	t.Helper()
	r, err := PriceRetro(RetroInput{Paid: in, DeltaHalfDays: deltaHalf})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// December 2026 (31 calendar days), ₹50,000 gross, two days of loss of pay as paid.
func paidTwoDaysLOP(basis DaysBasis, mode Rounding) EmployeeInput {
	in := baseInput()
	in.Settings.DaysBasis, in.Settings.Rounding = basis, mode
	in.LOPHalfDays = 4
	return in
}

func TestRetroPricesEachDayBasis(t *testing.T) {
	// one recovered day (2 half-days); each head is prorated and rounded exactly as the run did
	cases := []struct {
		basis     DaysBasis
		gross     Paise
		basisDays int
	}{
		{Fixed30, Rupees(1666), 30},      // 1000 + 400 + 266 (7466.67 -> 7467, 7733.33 -> 7733)
		{CalendarDays, Rupees(1612), 31}, // 967 + 387 + 258
		{Fixed26, Rupees(1922), 26},      // 1154 + 461 + 307
	}
	for _, c := range cases {
		r := retroPrice(t, paidTwoDaysLOP(c.basis, RoundNearestRupee), 2)
		if r.BasisDays != c.basisDays || r.AppliedDeltaHalf != 2 || r.Clamped {
			t.Errorf("%s: basis=%d applied=%d clamped=%v", c.basis, r.BasisDays, r.AppliedDeltaHalf, r.Clamped)
		}
		eq(t, string(c.basis)+" gross", r.Gross, c.gross)
		eq(t, string(c.basis)+" net (no statutory change above the PF ceiling and PT slab)", r.Net, c.gross)
		eq(t, string(c.basis)+" taxable", r.Taxable, c.gross)
	}
}

func TestRetroFollowsTheRunsRoundingMode(t *testing.T) {
	eq(t, "nearest", retroPrice(t, paidTwoDaysLOP(Fixed30, RoundNearestRupee), 2).Gross, Rupees(1666))
	eq(t, "round up", retroPrice(t, paidTwoDaysLOP(Fixed30, RoundUp), 2).Gross, Rupees(1667))
	eq(t, "round down", retroPrice(t, paidTwoDaysLOP(Fixed30, RoundDown), 2).Gross, Rupees(1667))
	eq(t, "exact 2 decimals", retroPrice(t, paidTwoDaysLOP(Fixed30, RoundExact2), 2).Gross, 166666)
}

func TestRetroReconstructsThePaidMonth(t *testing.T) {
	in := paidTwoDaysLOP(Fixed30, RoundNearestRupee)
	full, _ := Compute(in)
	r := retroPrice(t, in, 2)
	eq(t, "paid gross", r.PaidGross, full.Gross)
	eq(t, "paid net", r.PaidNet, full.Net)
	eq(t, "paid lop", Paise(r.PaidLOPHalfDays), 4)
}

func TestRetroZeroAndClamping(t *testing.T) {
	r := retroPrice(t, paidTwoDaysLOP(Fixed30, RoundNearestRupee), 0)
	eq(t, "zero gross", r.Gross, 0)
	eq(t, "zero net", r.Net, 0)
	eq(t, "zero applied", Paise(r.AppliedDeltaHalf), 0)
	// only two days were deducted: recovering five cannot pay more than the missing two
	r = retroPrice(t, paidTwoDaysLOP(Fixed30, RoundNearestRupee), 10)
	if !r.Clamped || r.AppliedDeltaHalf != 4 {
		t.Fatalf("clamp: %+v", r)
	}
	eq(t, "clamped gross = the whole deducted pay", r.Gross, Rupees(3333)) // 50000 - 46667... = 2000+800+533
	// taking away more days than the month has
	full := baseInput()
	full.Settings.DaysBasis = Fixed30
	r = retroPrice(t, full, -100)
	if !r.Clamped || r.AppliedDeltaHalf != -60 {
		t.Fatalf("clamp to the whole month: %+v", r)
	}
}

func TestRetroEPFCeilingCapsTheEffect(t *testing.T) {
	// PF wage far above the ceiling: contributions are capped both ways, so no PF delta at all
	in := paidTwoDaysLOP(Fixed30, RoundNearestRupee)
	eq(t, "no pf delta above ceiling", retroPrice(t, in, 2).PFEE, 0)
	// PF wage crossing the ceiling: BASIC 17000, six days lost -> wage 13600 (EE 1632); recover three days -> 15300, capped at 15000 (EE 1800)
	low := baseInput()
	low.Settings.DaysBasis = Fixed30
	low.Fixed = map[string]Paise{"BASIC": Rupees(17000), "SPL_ALLOW": Rupees(6000)} // wide enough that ESIC never applies
	low.LOPHalfDays = 12
	r := retroPrice(t, low, 6)
	eq(t, "ee delta is capped, not 12% of the whole wage rise", r.PFEE, Rupees(168)) // 1800-1632, not 204
	if r.EmployerCost <= 0 {
		t.Errorf("employer cost must rise too: %d", r.EmployerCost)
	}
	// wholly below the ceiling the delta is the plain 12%
	small := baseInput()
	small.Settings.DaysBasis = Fixed30
	small.Fixed = map[string]Paise{"BASIC": Rupees(10000), "SPL_ALLOW": Rupees(1000)}
	small.LOPHalfDays = 6
	eq(t, "12% of the 1000 recovered basic", retroPrice(t, small, 6).PFEE, Rupees(120))
}

func TestRetroESICThresholdCrossing(t *testing.T) {
	// ₹25,000 month; with six days lost the ESI wage is ₹20,000 (under the ₹21,000 threshold, ESI 150 deducted).
	in := baseInput()
	in.Settings.DaysBasis = Fixed30
	in.Fixed = map[string]Paise{"BASIC": Rupees(15000), "SPL_ALLOW": Rupees(4000)} // + HRA 6000
	in.LOPHalfDays = 12
	paid, _ := Compute(in)
	var esi Paise
	for _, l := range paid.Lines {
		if l.Code == "ESI_EE" {
			esi = l.Amount
		}
	}
	if esi == 0 {
		t.Fatal("setup: ESIC should apply to the paid month")
	}
	// recovering all six days lifts the month over the threshold: ESIC stops, so the employee-side deduction is refunded
	r := retroPrice(t, in, 12)
	eq(t, "esi refunded", r.ESIEE, -esi)
	eq(t, "net = gross + refund", r.Net, r.Gross-r.Statutory-r.TDS)
	if r.Net <= r.Gross-r.PFEE-r.PT || r.ESIEE >= 0 {
		t.Errorf("crossing the threshold must reduce statutory deductions: %+v", r)
	}
	// recovering a day that keeps the month under the threshold only adds ESI on the extra pay
	small := retroPrice(t, in, 2)
	if small.ESIEE <= 0 {
		t.Errorf("still eligible: ESI rises with pay: %+v", small)
	}
}

func TestRetroPTSlabBoundary(t *testing.T) {
	in := baseInput()
	in.Settings.DaysBasis = Fixed30
	in.Fixed = map[string]Paise{"BASIC": Rupees(15000), "SPL_ALLOW": Rupees(4000)} // gross 25,000 with HRA
	in.Statutory.PT = PTConfig{Slabs: []PTSlab{{Min: Rupees(15000), Max: Rupees(24999), Amount: Rupees(150)}, {Min: Rupees(25000), Amount: Rupees(200)}}}
	in.LOPHalfDays = 12 // six days lost: 20,000 -> slab 150
	r := retroPrice(t, in, 12)
	eq(t, "slab crossed: 150 -> 200", r.PT, Rupees(50))
	r = retroPrice(t, in, 2) // one day back stays inside the lower slab
	eq(t, "same slab: no pt change", r.PT, 0)
}

func TestRetroTDSIsMarginalAndNeverDoubleTaxed(t *testing.T) {
	// a ₹3,00,000/month earner in the new regime: the recovered day is taxed at the top marginal rate
	in := baseInput()
	in.Settings.DaysBasis = Fixed30
	in.Fixed = map[string]Paise{"BASIC": Rupees(150000), "SPL_ALLOW": Rupees(50000)}
	in.LOPHalfDays = 4
	in.YTDGross = Rupees(2000000) // eight months already paid
	paid, _ := Compute(in)
	r := retroPrice(t, in, 2)
	if r.TDS <= 0 {
		t.Fatalf("expected marginal TDS: %+v", r)
	}
	if max := r.Taxable * 3120 / 10000; r.TDS > max+Rupees(1) { // 30% slab + 4% cess
		t.Errorf("marginal TDS %d exceeds the top marginal rate on %d", r.TDS, r.Taxable)
	}
	with := AnnualTax(TaxableIncome(paid.TDS.ProjectedGross+r.Taxable, in.Regime, in.RegimeCfg, in.Declaration), in.RegimeCfg)
	without := AnnualTax(TaxableIncome(paid.TDS.ProjectedGross, in.Regime, in.RegimeCfg, in.Declaration), in.RegimeCfg)
	eq(t, "tds = tax(projected+retro) - tax(projected)", r.TDS, with-without)
	eq(t, "net after statutory and tds", r.Net, r.Gross-r.Statutory-r.TDS)
	eq(t, "taxable ready for a regular run", r.Taxable, r.Gross) // every head here is taxable

	// under the rebate nothing is withheld
	low := paidTwoDaysLOP(Fixed30, RoundNearestRupee)
	eq(t, "no tds below the rebate", retroPrice(t, low, 2).TDS, 0)
}

func TestRetroRecoveryHasNoTDSAndNegativeNet(t *testing.T) {
	in := baseInput()
	in.Settings.DaysBasis = Fixed30
	r := retroPrice(t, in, -4) // two days that were paid are now absent
	if r.Gross >= 0 || r.Net >= 0 || r.TDS != 0 {
		t.Fatalf("recovery: %+v", r)
	}
	eq(t, "recovery gross", r.Gross, -Rupees(3333)) // 2000 + 800 + 533 (7466.67 -> 7467 vs full 8000)
}

func TestRetroIsPathIndependent(t *testing.T) {
	in := paidTwoDaysLOP(Fixed30, RoundNearestRupee)
	// add a day, add a second day, give one back, give the other back: the price depends only on the net delta
	steps := []int{2, 4, 2, 0}
	var last RetroResult
	for _, d := range steps {
		last = retroPrice(t, in, d)
	}
	eq(t, "back to zero: nothing to pay", last.Net, 0)
	eq(t, "back to zero: nothing taxable", last.Taxable, 0)
	a, b := retroPrice(t, in, 4), retroPrice(t, in, 4)
	eq(t, "same net delta, same price", a.Net, b.Net)
	// two single days priced together are what the month would have paid, never the sum of separately rounded days
	together := retroPrice(t, in, 4).Gross
	apart := retroPrice(t, in, 2).Gross * 2
	if together < apart-Rupees(2) || together > apart+Rupees(2) {
		t.Errorf("combined %d vs separate %d differ by more than rounding", together, apart)
	}
}

func TestComputeCarriesMissedPayOnceAndOutsideTheStatutoryWages(t *testing.T) {
	base := baseInput()
	base.Settings.DaysBasis = Fixed30
	without, _ := Compute(base)
	with := base
	with.Retro = []RetroPay{{Label: "Oct 2026", Gross: Rupees(1667), Statutory: Rupees(20)}, {Label: "Nov 2026", Gross: Rupees(1000)}}
	r, err := Compute(with)
	if err != nil {
		t.Fatal(err)
	}
	var pay []Line
	var stat Paise
	for _, l := range r.Lines {
		switch l.Code {
		case "MISSED_ATT_PAY":
			pay = append(pay, l)
		case "MISSED_ATT_STAT":
			stat = l.Amount
		}
	}
	if len(pay) != 2 || pay[0].Name != "Missed Attendance Pay (Oct 2026)" || pay[1].Name != "Missed Attendance Pay (Nov 2026)" || pay[0].Amount != Rupees(1667) {
		t.Fatalf("itemised lines: %+v", pay)
	}
	eq(t, "statutory line", stat, Rupees(20))
	eq(t, "gross grows by the missed pay", r.Gross, without.Gross+Rupees(2667))
	eq(t, "taxable grows by the missed pay", r.TaxableGross, without.TaxableGross+Rupees(2667))
	eq(t, "pf wage untouched: its statutory effect was priced with the adjustment", r.PFWage, without.PFWage)
	eq(t, "esi wage untouched", r.ESIWage, without.ESIWage)
	eq(t, "net = gross - deductions", r.Net, r.Gross-r.Deductions)
	eq(t, "net grows by pay less statutory", r.Net, without.Net+Rupees(2667)-Rupees(20))
}

func TestMissedPayIsTaxedOnceNotProjectedOverTheYear(t *testing.T) {
	in := baseInput()
	in.Settings.DaysBasis = Fixed30
	in.Fixed = map[string]Paise{"BASIC": Rupees(150000), "SPL_ALLOW": Rupees(50000)}
	in.YTDGross = Rupees(2000000)
	in.Retro = []RetroPay{{Label: "Nov 2026", Gross: Rupees(10000)}}
	r, _ := Compute(in)
	plain := in
	plain.Retro = nil
	p, _ := Compute(plain)
	eq(t, "projection grows by the amount once (not x remaining months)", r.TDS.ProjectedGross, p.TDS.ProjectedGross+Rupees(10000))
	// and the month's own taxable income, which feeds next month's year-to-date, includes it
	eq(t, "taxable gross includes it for the year-to-date", r.TaxableGross, p.TaxableGross+Rupees(10000))
}

func TestMissedAttendanceRecoveryAndRefund(t *testing.T) {
	in := baseInput()
	in.Settings.DaysBasis = Fixed30
	in.Retro = []RetroPay{{Label: "Sep 2026", Gross: -Rupees(1667), Statutory: -Rupees(50)}}
	r, _ := Compute(in)
	var rec, ref Paise
	for _, l := range r.Lines {
		switch l.Code {
		case "MISSED_ATT_REC":
			rec = l.Amount
		case "MISSED_ATT_STAT_REF":
			ref = l.Amount
		}
	}
	eq(t, "recovery is a deduction", rec, Rupees(1667))
	eq(t, "statutory refund is an earning", ref, Rupees(50))
	base, _ := Compute(func() EmployeeInput { b := in; b.Retro = nil; return b }())
	eq(t, "net moves by recovery less refund", r.Net, base.Net-Rupees(1667)+Rupees(50))
}

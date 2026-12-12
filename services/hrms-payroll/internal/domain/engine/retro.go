package engine

import "sort"

// RetroInput prices attendance that was corrected after a payroll month was settled. Paid is the
// source month exactly as it was paid (its frozen settings, the salary structure in force then,
// the statutory configs effective then, LOPHalfDays as paid); DeltaHalfDays is the net change in
// payable half-days (+ more pay, - recovery).
type RetroInput struct {
	Paid          EmployeeInput
	DeltaHalfDays int
	// EarlierDelta is how many of those half-days fall in each Paid.Earlier segment (same sign); the rest
	// belong to the salary in force at the end of the month.
	EarlierDelta []int
}

// RetroResult is the exact difference between the month as paid and the month as it should have been.
// All amounts are paise; negative amounts are recoveries.
type RetroResult struct {
	PaidLOPHalfDays  int
	AppliedDeltaHalf int  // the delta actually applied after clamping loss of pay to [0, basis]
	Clamped          bool // the requested delta would have taken loss of pay below zero or above the month
	BasisDays        int

	PaidGross, PaidNet Paise // the month as reconstructed from the paid inputs (a check against the payslip)

	Gross        Paise // difference in earnings, each head prorated and rounded as the run does
	PFEE, ESIEE  Paise // difference in employee EPF / ESIC (ceiling and threshold effects included)
	PT           Paise // difference in professional tax (slab crossing included)
	Statutory    Paise // PFEE + ESIEE + PT
	EmployerCost Paise // difference in employer EPF/EPS/admin/EDLI/ESIC
	Taxable      Paise // difference in taxable earnings; this is what a regular run would tax
	TDS          Paise // marginal tax if paid as a one-time off-cycle amount (0 for recoveries)
	Net          Paise // Gross - Statutory - TDS: what an off-cycle payout pays (or recovers)

	Lines []Line // per-line differences: earning heads, PF_EE, ESI_EE, PT, TDS
}

func lineAmounts(res Result) map[string]Paise {
	m := map[string]Paise{}
	for _, l := range res.Lines {
		m[l.Code] += l.Amount
	}
	return m
}

// PriceRetro computes the month twice with the same inputs, once as paid and once with the corrected
// payable days, and prices the difference. Because the same engine, rounding mode, days basis,
// statutory ceilings (EPF wage ceiling, ESIC threshold) and PT slabs are used for both, every
// marginal effect is exactly what the original run would have produced had the attendance been right.
//
// TDS is priced as a one-time income on top of the year projected when the month was paid:
// tax(projected + retro) - tax(projected). A regular run that includes the retro amount taxes it
// instead as part of that month's own projection, so the amount is never taxed twice.
func PriceRetro(in RetroInput) (RetroResult, error) {
	a, err := Compute(in.Paid)
	if err != nil {
		return RetroResult{}, err
	}
	basis := BasisDays(in.Paid.Settings.DaysBasis, in.Paid.Year, in.Paid.Month)
	out := RetroResult{PaidLOPHalfDays: in.Paid.LOPHalfDays, BasisDays: basis, PaidGross: a.Gross, PaidNet: a.Net}

	lop := in.Paid.LOPHalfDays - in.DeltaHalfDays
	switch {
	case lop < 0:
		lop, out.Clamped = 0, true
	case lop > basis*2:
		lop, out.Clamped = basis*2, true
	}
	out.AppliedDeltaHalf = in.Paid.LOPHalfDays - lop
	if out.AppliedDeltaHalf == 0 {
		return out, nil
	}
	next := in.Paid
	next.LOPHalfDays = lop
	next.Earlier = append([]Segment(nil), in.Paid.Earlier...)
	for i := range next.Earlier {
		if i < len(in.EarlierDelta) {
			next.Earlier[i].LOPHalf = max(next.Earlier[i].LOPHalf-in.EarlierDelta[i], 0)
		}
	}
	b, err := Compute(next)
	if err != nil {
		return RetroResult{}, err
	}

	am, bm := lineAmounts(a), lineAmounts(b)
	codes := map[string]struct{}{}
	typeOf := map[string]HeadType{}
	for _, r := range []Result{a, b} {
		for _, l := range r.Lines {
			codes[l.Code] = struct{}{}
			typeOf[l.Code] = l.Type
		}
	}
	order := make([]string, 0, len(codes))
	for c := range codes {
		order = append(order, c)
	}
	sort.Strings(order)
	for _, c := range order {
		d := bm[c] - am[c]
		if d == 0 || c == "TDS" { // TDS is re-priced below as a one-time amount
			continue
		}
		if t := typeOf[c]; t == Earning || c == "PF_EE" || c == "ESI_EE" || c == "PT" {
			out.Lines = append(out.Lines, Line{Code: c, Type: t, Amount: d})
		}
	}
	out.Gross = b.Gross - a.Gross
	out.PFEE, out.ESIEE, out.PT = bm["PF_EE"]-am["PF_EE"], bm["ESI_EE"]-am["ESI_EE"], bm["PT"]-am["PT"]
	out.Statutory = out.PFEE + out.ESIEE + out.PT
	out.EmployerCost = b.EmployerCost - a.EmployerCost
	out.Taxable = b.TaxableGross - a.TaxableGross

	if out.Taxable > 0 {
		proj := a.TDS.ProjectedGross
		with := AnnualTax(TaxableIncome(proj+out.Taxable, in.Paid.Regime, in.Paid.RegimeCfg, in.Paid.Declaration), in.Paid.RegimeCfg)
		without := AnnualTax(TaxableIncome(proj, in.Paid.Regime, in.Paid.RegimeCfg, in.Paid.Declaration), in.Paid.RegimeCfg)
		out.TDS = min64(max64(with-without, 0), max64(out.Gross-out.Statutory, 0))
		if out.TDS > 0 {
			out.Lines = append(out.Lines, Line{Code: "TDS", Type: Deduct, Amount: out.TDS, Note: "marginal tax on a one-time payout"})
		}
	}
	out.Net = out.Gross - out.Statutory - out.TDS
	return out, nil
}

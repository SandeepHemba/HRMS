package engine

import (
	"sort"
	"time"
)

// Line is one payslip row.
type Line struct {
	Code   string
	Type   HeadType
	Amount Paise
	Note   string
	Name   string // display name for lines that are not salary heads (e.g. a dated missed-pay line)
}

// RetroPay is a missed-attendance adjustment, already priced for its source month (see PriceRetro), that a
// regular run pays together with the month's salary. Gross is signed (negative recovers); Statutory is the
// employee-side PF/ESIC/PT that was priced with it (negative refunds). Its statutory effect is fixed by that
// pricing, so it never enters the month's PF, ESIC or PT wage; only its tax is worked out by the run, once,
// as extra income of the year.
type RetroPay struct {
	Label            string // e.g. "Nov 2026"
	Gross, Statutory Paise
}

type Settings struct {
	DaysBasis DaysBasis
	Rounding  Rounding
	OTMultiBP int64 // 20000 = 2x
}

// ManualLine is a one-off earning or deduction an administrator added to one employee's draft payslip.
// It is not prorated. The wage flags decide whether an earning enters the PF, ESIC and PT wage and the
// taxable income; a manual earning never changes ESIC coverage, which follows the salary structure.
type ManualLine struct {
	Code, Name, Note                 string
	Type                             HeadType
	Amount                           Paise
	Taxable, PFWage, ESIWage, PTWage bool
}

// Statutory bundles the effective-dated configs that apply to the employee's state.
type Statutory struct {
	EPF   EPFConfig
	ESIC  ESICConfig
	PT    PTConfig
	LWF   LWFConfig
	Bonus *BonusConfig
}

// EmployeeInput is everything the pipeline needs for one employee-month.
type EmployeeInput struct {
	Year             int
	Month            time.Month
	Gender           string
	Heads            []HeadDef
	Fixed            map[string]Paise // FIXED head amounts, full month
	LOPHalfDays      int              // loss-of-pay in half-days
	OTMinutes        int
	ArrearsPaise     Paise // queued arrears released this month (taxable earning)
	Loan, Uniform    Paise // recovery deductions
	Advance          Paise // salary and programme advances, shown apart from loans
	Insurance        Paise // group-insurance employee premiums for the month
	ArrearsRecovery  Paise // net negative arrears (extra LOP found after cut-off)
	Retro            []RetroPay
	Manual           []ManualLine
	Settings         Settings
	Statutory        Statutory
	Regime           Regime
	RegimeCfg        RegimeConfig
	Declaration      Declaration
	YTDGross, YTDTDS Paise
	// Final marks the last salary of an employee who is leaving; OtherTaxable is taxable income of the year
	// that is paid outside the salary (e.g. gratuity above the exempt limit).
	Final        bool
	OtherTaxable Paise
	// Earlier holds the parts of the month before a mid-month salary revision, oldest first; Heads and Fixed
	// are then the salary in force at the end.
	Earlier []Segment
}

type Result struct {
	Lines                         []Line
	Gross, Deductions, Net        Paise
	EmployerCost                  Paise
	PayableHalfDays, BasisDays    int
	TaxableGross, PFWage, ESIWage Paise
	EPF                           EPFResult
	TDS                           TDSResult
	// Shortfall lists the deductions the pay could not cover: Amount is what was NOT taken.
	Shortfall []Line
	// SegmentHalfDays are the payable half-days of each Earlier segment and then of the final salary; set only
	// when the month is split.
	SegmentHalfDays []int
}

// Compute runs: resolve structure → prorate by days basis → OT/arrears → statutory
// (EPF, ESIC, PT, LWF, TDS) → recoveries → totals. Each head is rounded once.
func Compute(in EmployeeInput) (Result, error) {
	full, err := ResolveStructure(in.Heads, in.Fixed)
	if err != nil {
		return Result{}, err
	}
	basis := BasisDays(in.Settings.DaysBasis, in.Year, in.Month)
	pay := PayableHalfDays(basis, in.LOPHalfDays)
	res := Result{BasisDays: basis, PayableHalfDays: pay}

	parts, earlierDefs, err := splitMonth(in.Earlier, full, basis, pay)
	if err != nil {
		return Result{}, err
	}
	byCode := map[string]HeadDef{}
	for _, h := range append(earlierDefs, in.Heads...) { // the current definition of a head wins
		byCode[h.Code] = h
	}
	codes := make([]string, 0, len(byCode))
	for c := range byCode {
		for _, p := range parts {
			if _, ok := p.full[c]; ok {
				codes = append(codes, c)
				break
			}
		}
	}
	sort.Strings(codes)
	if len(in.Earlier) > 0 {
		for _, p := range parts {
			res.SegmentHalfDays = append(res.SegmentHalfDays, p.pay)
		}
	}

	var pfWage, esiWage, ptWage, taxable, fullGross, esiCoverage Paise
	add := func(l Line) { res.Lines = append(res.Lines, l) }
	earn := func(l Line) { add(l); res.Gross += l.Amount }
	// take deducts as much of l as the pay still covers, so net pay can never go below zero;
	// whatever is left over is reported in Shortfall.
	take := func(l Line) Paise {
		want := l.Amount
		if want <= 0 {
			return 0
		}
		l.Amount = min64(want, max64(res.Gross-res.Deductions, 0))
		if l.Amount > 0 {
			add(l)
			res.Deductions += l.Amount
		}
		if l.Amount < want {
			short := l
			short.Amount = want - l.Amount
			res.Shortfall = append(res.Shortfall, short)
		}
		return l.Amount
	}
	var fixedDeductions []Line
	for _, c := range codes {
		h := byCode[c]
		mode := rounding(h.Rounding, in.Settings.Rounding)
		amt := blend(parts, c, basis, mode, func(p part) int { return p.pay })
		switch h.Type {
		case Earning:
			earn(Line{Code: c, Type: Earning, Amount: amt})
			// the month's full rate, for overtime: each salary for the share of the month it covers
			fullGross += blend(parts, c, basis, mode, func(p part) int { return p.base })
			if h.PFWage {
				pfWage += amt
			}
			if h.ESIWage {
				esiWage += amt
				esiCoverage += amt
			}
			if h.PTWage {
				ptWage += amt
			}
			if h.Taxable {
				taxable += amt
			}
		case Deduct:
			fixedDeductions = append(fixedDeductions, Line{Code: c, Type: Deduct, Amount: amt})
		}
	}
	if ot := OvertimePay(fullGross, basis, in.OTMinutes, in.Settings.OTMultiBP, in.Settings.Rounding); ot > 0 {
		earn(Line{Code: "OT_PAY", Type: Earning, Amount: ot})
		taxable += ot
		esiWage += ot
		ptWage += ot
	}
	if in.ArrearsPaise > 0 {
		earn(Line{Code: "ARREARS", Type: Earning, Amount: in.ArrearsPaise, Note: "released from arrears queue"})
		taxable += in.ArrearsPaise
		ptWage += in.ArrearsPaise
	}
	for _, ml := range in.Manual {
		if ml.Type != Earning || ml.Amount <= 0 {
			continue
		}
		earn(Line{Code: ml.Code, Type: Earning, Amount: ml.Amount, Name: ml.Name, Note: ml.Note})
		if ml.PFWage {
			pfWage += ml.Amount
		}
		if ml.ESIWage {
			esiWage += ml.Amount
		}
		if ml.PTWage {
			ptWage += ml.Amount
		}
		if ml.Taxable {
			taxable += ml.Amount
		}
	}
	var retroTaxable Paise // one-time income of the year: taxed once, never projected over the remaining months
	for _, r := range in.Retro {
		if r.Gross > 0 {
			earn(Line{Code: "MISSED_ATT_PAY", Type: Earning, Amount: r.Gross, Name: "Missed Attendance Pay (" + r.Label + ")", Note: "attendance recovered after payroll"})
			retroTaxable += r.Gross
		}
		if r.Statutory < 0 {
			earn(Line{Code: "MISSED_ATT_STAT_REF", Type: Earning, Amount: -r.Statutory, Name: "PF/ESI/PT refund on Missed Attendance (" + r.Label + ")"})
		}
	}
	res.PFWage, res.ESIWage = pfWage, esiWage

	// ---- statutory deductions, worked out on wages before any recovery ----
	st := in.Statutory
	m := int(in.Month)
	if pfWage > 0 {
		e := ComputeEPF(pfWage, st.EPF)
		res.EPF = e
		add(Line{Code: "PF_EE", Type: Deduct, Amount: e.EE})
		add(Line{Code: "PF_ER", Type: Employer, Amount: e.ER, Note: "EPS " + rs(e.EPS) + " + EPF " + rs(e.EPFER)})
		res.Deductions += e.EE
		res.EmployerCost += e.ER + e.Admin + e.EDLI
	}
	if ee, er := ComputeESICCovered(esiCoverage, esiWage, st.ESIC); ee+er > 0 {
		add(Line{Code: "ESI_EE", Type: Deduct, Amount: ee})
		add(Line{Code: "ESI_ER", Type: Employer, Amount: er})
		res.Deductions += ee
		res.EmployerCost += er
	}
	if pt := ComputePT(ptWage, in.Gender, m, st.PT); pt > 0 && res.Gross > 0 {
		take(Line{Code: "PT", Type: Deduct, Amount: pt})
	}
	// no welfare-fund contribution for a month without pay
	if ee, er := ComputeLWF(m, st.LWF); ee+er > 0 && res.Gross > 0 {
		add(Line{Code: "LWF_ER", Type: Employer, Amount: er})
		res.EmployerCost += er
		take(Line{Code: "LWF_EE", Type: Deduct, Amount: ee})
	}
	for _, r := range in.Retro {
		if r.Statutory > 0 {
			take(Line{Code: "MISSED_ATT_STAT", Type: Deduct, Amount: r.Statutory, Name: "PF/ESI/PT on Missed Attendance Pay (" + r.Label + ")"})
		}
	}

	// ---- structure deductions and recoveries of earlier over-payment ----
	for _, l := range fixedDeductions {
		take(l)
	}
	taxable -= take(Line{Code: "ARREARS_REC", Type: Deduct, Amount: in.ArrearsRecovery, Note: "recovery of earlier over-payment"})
	taxable = max64(taxable, 0)
	for _, r := range in.Retro {
		if r.Gross < 0 {
			retroTaxable -= take(Line{Code: "MISSED_ATT_REC", Type: Deduct, Amount: -r.Gross, Name: "Missed Attendance Recovery (" + r.Label + ")", Note: "attendance reversed after payroll"})
		}
	}
	for _, ml := range in.Manual {
		if ml.Type == Deduct {
			take(Line{Code: ml.Code, Type: Deduct, Amount: ml.Amount, Name: ml.Name, Note: ml.Note})
		}
	}
	res.TaxableGross = max64(taxable+retroTaxable, 0)

	if st.Bonus != nil {
		if b := ComputeBonus(pfWage, *st.Bonus); b > 0 {
			add(Line{Code: "BONUS_ACCRUAL", Type: Employer, Amount: b, Note: "statutory bonus accrual"})
			res.EmployerCost += b
		}
	}
	idx := (m - 4 + 12) % 12 // April = 0
	res.TDS = MonthlyTDS(TDSInput{Regime: in.Regime, Config: in.RegimeCfg, Declaration: in.Declaration,
		YTDGross: in.YTDGross, CurrentGross: taxable, MonthIdx: idx, YTDTDS: in.YTDTDS, FutureAdjusted: retroTaxable + in.OtherTaxable, Final: in.Final})
	if tds := res.TDS.MonthlyTDS; tds > 0 {
		// TDS can never exceed what is left after other deductions.
		tds = min64(tds, max64(res.Gross-res.Deductions, 0))
		if tds > 0 {
			add(Line{Code: "TDS", Type: Deduct, Amount: tds})
			res.Deductions += tds
		}
	}
	take(Line{Code: "INSURANCE_DED", Type: Deduct, Amount: in.Insurance})
	take(Line{Code: "LOAN_DED", Type: Deduct, Amount: in.Loan})
	take(Line{Code: "ADVANCE_DED", Type: Deduct, Amount: in.Advance})
	take(Line{Code: "UNIFORM_DED", Type: Deduct, Amount: in.Uniform})
	res.Net = res.Gross - res.Deductions
	return res, nil
}

func rounding(head, def Rounding) Rounding {
	if head != "" {
		return head
	}
	return def
}

func rs(p Paise) string {
	return itoa(p/100) + "." + pad2(p%100)
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

func pad2(n int64) string {
	if n < 10 {
		return "0" + itoa(n)
	}
	return itoa(n)
}

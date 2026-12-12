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
	Settings         Settings
	Statutory        Statutory
	Regime           Regime
	RegimeCfg        RegimeConfig
	Declaration      Declaration
	YTDGross, YTDTDS Paise
}

type Result struct {
	Lines                         []Line
	Gross, Deductions, Net        Paise
	EmployerCost                  Paise
	PayableHalfDays, BasisDays    int
	TaxableGross, PFWage, ESIWage Paise
	EPF                           EPFResult
	TDS                           TDSResult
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

	byCode := map[string]HeadDef{}
	for _, h := range in.Heads {
		byCode[h.Code] = h
	}
	codes := make([]string, 0, len(full))
	for c := range full {
		codes = append(codes, c)
	}
	sort.Strings(codes)

	var pfWage, esiWage, ptWage, taxable, fullGross Paise
	add := func(l Line) { res.Lines = append(res.Lines, l) }
	for _, c := range codes {
		h := byCode[c]
		amt := Prorate(full[c], basis, pay, rounding(h.Rounding, in.Settings.Rounding))
		switch h.Type {
		case Earning:
			add(Line{Code: c, Type: Earning, Amount: amt})
			res.Gross += amt
			fullGross += full[c]
			if h.PFWage {
				pfWage += amt
			}
			if h.ESIWage {
				esiWage += amt
			}
			if h.PTWage {
				ptWage += amt
			}
			if h.Taxable {
				taxable += amt
			}
		case Deduct:
			add(Line{Code: c, Type: Deduct, Amount: amt})
			res.Deductions += amt
		}
	}
	if ot := OvertimePay(fullGross, basis, in.OTMinutes, in.Settings.OTMultiBP, in.Settings.Rounding); ot > 0 {
		add(Line{Code: "OT_PAY", Type: Earning, Amount: ot})
		res.Gross += ot
		taxable += ot
		esiWage += ot
		ptWage += ot
	}
	if in.ArrearsPaise > 0 {
		add(Line{Code: "ARREARS", Type: Earning, Amount: in.ArrearsPaise, Note: "released from arrears queue"})
		res.Gross += in.ArrearsPaise
		taxable += in.ArrearsPaise
		ptWage += in.ArrearsPaise
	}

	if in.ArrearsRecovery > 0 {
		rec := min64(in.ArrearsRecovery, res.Gross)
		if rec > 0 {
			add(Line{Code: "ARREARS_REC", Type: Deduct, Amount: rec, Note: "recovery of earlier over-payment"})
			res.Deductions += rec
			taxable = max64(taxable-rec, 0)
		}
	}
	var retroTaxable Paise // one-time income of the year: taxed once, never projected over the remaining months
	for _, r := range in.Retro {
		switch {
		case r.Gross > 0:
			add(Line{Code: "MISSED_ATT_PAY", Type: Earning, Amount: r.Gross, Name: "Missed Attendance Pay (" + r.Label + ")", Note: "attendance recovered after payroll"})
			res.Gross += r.Gross
			retroTaxable += r.Gross
		case r.Gross < 0:
			rec := min64(-r.Gross, res.Gross)
			if rec > 0 {
				add(Line{Code: "MISSED_ATT_REC", Type: Deduct, Amount: rec, Name: "Missed Attendance Recovery (" + r.Label + ")", Note: "attendance reversed after payroll"})
				res.Deductions += rec
				retroTaxable -= rec
			}
		}
		switch {
		case r.Statutory > 0:
			add(Line{Code: "MISSED_ATT_STAT", Type: Deduct, Amount: r.Statutory, Name: "PF/ESI/PT on Missed Attendance Pay (" + r.Label + ")"})
			res.Deductions += r.Statutory
		case r.Statutory < 0:
			add(Line{Code: "MISSED_ATT_STAT_REF", Type: Earning, Amount: -r.Statutory, Name: "PF/ESI/PT refund on Missed Attendance (" + r.Label + ")"})
			res.Gross += -r.Statutory
		}
	}
	res.TaxableGross, res.PFWage, res.ESIWage = max64(taxable+retroTaxable, 0), pfWage, esiWage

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
	if ee, er := ComputeESIC(esiWage, st.ESIC); ee+er > 0 {
		add(Line{Code: "ESI_EE", Type: Deduct, Amount: ee})
		add(Line{Code: "ESI_ER", Type: Employer, Amount: er})
		res.Deductions += ee
		res.EmployerCost += er
	}
	if pt := ComputePT(ptWage, in.Gender, m, st.PT); pt > 0 {
		add(Line{Code: "PT", Type: Deduct, Amount: pt})
		res.Deductions += pt
	}
	if ee, er := ComputeLWF(m, st.LWF); ee+er > 0 {
		add(Line{Code: "LWF_EE", Type: Deduct, Amount: ee})
		add(Line{Code: "LWF_ER", Type: Employer, Amount: er})
		res.Deductions += ee
		res.EmployerCost += er
	}
	if st.Bonus != nil {
		if b := ComputeBonus(pfWage, *st.Bonus); b > 0 {
			add(Line{Code: "BONUS_ACCRUAL", Type: Employer, Amount: b, Note: "statutory bonus accrual"})
			res.EmployerCost += b
		}
	}
	idx := (m - 4 + 12) % 12 // April = 0
	res.TDS = MonthlyTDS(TDSInput{Regime: in.Regime, Config: in.RegimeCfg, Declaration: in.Declaration,
		YTDGross: in.YTDGross, CurrentGross: taxable, MonthIdx: idx, YTDTDS: in.YTDTDS, FutureAdjusted: retroTaxable})
	if tds := res.TDS.MonthlyTDS; tds > 0 {
		// TDS can never exceed what is left after other deductions.
		tds = min64(tds, max64(res.Gross-res.Deductions, 0))
		add(Line{Code: "TDS", Type: Deduct, Amount: tds})
		res.Deductions += tds
	}
	for _, r := range []struct {
		code string
		amt  Paise
	}{{"INSURANCE_DED", in.Insurance}, {"LOAN_DED", in.Loan}, {"ADVANCE_DED", in.Advance}, {"UNIFORM_DED", in.Uniform}} {
		if r.amt > 0 {
			a := min64(r.amt, max64(res.Gross-res.Deductions, 0)) // never push net below zero
			if a > 0 {
				add(Line{Code: r.code, Type: Deduct, Amount: a})
				res.Deductions += a
			}
		}
	}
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

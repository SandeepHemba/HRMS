package engine

type Regime string

const (
	NewRegime Regime = "NEW"
	OldRegime Regime = "OLD"
)

type TaxSlab struct {
	From   Paise
	To     Paise // 0 = open ended
	RateBP int64
}

type RegimeConfig struct {
	Slabs          []TaxSlab
	StdDeduction   Paise
	RebateLimit    Paise // 87A: no tax when taxable income <= limit
	RebateMax      Paise // old regime caps the rebate at this tax amount (0 = full tax)
	MarginalRelief bool  // new regime: tax above the limit is capped at the excess income
	CessBP         int64
}

// FY 2026-27 defaults (same slab structure as FY 2025-26); the slabs are data in the
// tax_slabs table and can be replaced per financial year.
var (
	DefaultNewRegime = RegimeConfig{
		Slabs: []TaxSlab{
			{Rupees(0), Rupees(400000), 0}, {Rupees(400000), Rupees(800000), 500}, {Rupees(800000), Rupees(1200000), 1000},
			{Rupees(1200000), Rupees(1600000), 1500}, {Rupees(1600000), Rupees(2000000), 2000},
			{Rupees(2000000), Rupees(2400000), 2500}, {Rupees(2400000), 0, 3000},
		},
		StdDeduction: Rupees(75000), RebateLimit: Rupees(1200000), MarginalRelief: true, CessBP: 400,
	}
	DefaultOldRegime = RegimeConfig{
		Slabs: []TaxSlab{
			{Rupees(0), Rupees(250000), 0}, {Rupees(250000), Rupees(500000), 500},
			{Rupees(500000), Rupees(1000000), 2000}, {Rupees(1000000), 0, 3000},
		},
		StdDeduction: Rupees(50000), RebateLimit: Rupees(500000), RebateMax: Rupees(12500), CessBP: 400,
	}
)

// Declaration holds VERIFIED amounts (old regime only; new regime ignores them).
type Declaration struct {
	Sec80C, Sec80D, HRAExemption, NPS80CCD1B, Other Paise
}

const (
	cap80C   = 15000000 // ₹1,50,000
	cap80D   = 10000000 // ₹1,00,000 (self+family and parents combined upper bound)
	capNPS1B = 5000000  // ₹50,000
)

// TaxableIncome = annual gross − standard deduction − (old regime) verified deductions.
func TaxableIncome(annualGross Paise, r Regime, cfg RegimeConfig, d Declaration) Paise {
	t := annualGross - cfg.StdDeduction
	if r == OldRegime {
		t -= min64(d.Sec80C, cap80C) + min64(d.Sec80D, cap80D) + d.HRAExemption + min64(d.NPS80CCD1B, capNPS1B) + d.Other
	}
	return max64(t, 0)
}

// AnnualTax applies slabs, 87A rebate / marginal relief and cess; result in whole rupees.
func AnnualTax(taxable Paise, cfg RegimeConfig) Paise {
	var tax Paise
	for _, s := range cfg.Slabs {
		if taxable <= s.From {
			break
		}
		upper := taxable
		if s.To != 0 && s.To < upper {
			upper = s.To
		}
		tax += Pct(upper-s.From, s.RateBP, 10000, RoundExact2)
	}
	if cfg.RebateLimit > 0 {
		if taxable <= cfg.RebateLimit {
			if cfg.RebateMax > 0 {
				tax = max64(tax-cfg.RebateMax, 0)
			} else {
				tax = 0
			}
		} else if cfg.MarginalRelief {
			tax = min64(tax, taxable-cfg.RebateLimit)
		}
	}
	return Pct(tax, 10000+cfg.CessBP, 10000, RoundNearestRupee)
}

// TDSInput drives the monthly projection. MonthIdx is 0 for April … 11 for March.
type TDSInput struct {
	Regime         Regime
	Config         RegimeConfig
	Declaration    Declaration
	YTDGross       Paise // taxable gross paid in earlier months of this FY (incl. arrears)
	CurrentGross   Paise // this month's taxable gross
	MonthIdx       int
	YTDTDS         Paise // TDS already deducted this FY
	FutureAdjusted Paise // extra known future income (e.g. bonus), optional
	Final          bool  // the last salary: nothing more is earned this year
}

type TDSResult struct {
	ProjectedGross, Taxable, AnnualTax, MonthlyTDS Paise
}

// MonthlyTDS projects the year as YTD + current month × remaining months (current included),
// computes annual tax, subtracts TDS already deducted and spreads the balance evenly over the
// remaining months (rounded to the rupee; the final month absorbs the remainder).
func MonthlyTDS(in TDSInput) TDSResult {
	remaining := int64(12 - in.MonthIdx)
	if remaining < 1 || in.Final {
		remaining = 1
	}
	projected := in.YTDGross + in.CurrentGross*remaining + in.FutureAdjusted
	taxable := TaxableIncome(projected, in.Regime, in.Config, in.Declaration)
	annual := AnnualTax(taxable, in.Config)
	balance := max64(annual-in.YTDTDS, 0)
	m := balance
	if remaining > 1 {
		m = Pct(balance, 1, remaining, RoundNearestRupee)
	}
	return TDSResult{ProjectedGross: projected, Taxable: taxable, AnnualTax: annual, MonthlyTDS: m}
}

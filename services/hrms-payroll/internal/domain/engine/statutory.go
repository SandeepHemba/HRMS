package engine

// ---- EPF ----

// EPFConfig rates are in basis points (1200 = 12%); WageCeiling in paise.
type EPFConfig struct {
	EEBP, ERBP, EPSBP, AdminBP, EDLIBP int64
	WageCeiling                        Paise
	CapOnCeiling                       bool // true: contributions on min(wage, ceiling); false: on actual wage
}

type EPFResult struct{ EE, ER, EPS, EPFER, Admin, EDLI, Wage Paise }

// DefaultEPF is 12% / 12% with 8.33% EPS capped at ₹15,000, 0.5% admin and 0.5% EDLI.
var DefaultEPF = EPFConfig{EEBP: 1200, ERBP: 1200, EPSBP: 833, AdminBP: 50, EDLIBP: 50, WageCeiling: Rupees(15000), CapOnCeiling: true}

// ComputeEPF returns whole-rupee contributions. ER = EPS + EPF-ER; EPS is always on the
// ceiling-capped wage.
func ComputeEPF(pfWage Paise, c EPFConfig) EPFResult {
	wage := pfWage
	if c.CapOnCeiling {
		wage = min64(wage, c.WageCeiling)
	}
	capped := min64(pfWage, c.WageCeiling)
	r := EPFResult{Wage: wage}
	r.EE = Pct(wage, c.EEBP, 10000, RoundNearestRupee)
	r.ER = Pct(wage, c.ERBP, 10000, RoundNearestRupee)
	r.EPS = min64(Pct(capped, c.EPSBP, 10000, RoundNearestRupee), r.ER)
	r.EPFER = r.ER - r.EPS
	r.Admin = max64(Pct(wage, c.AdminBP, 10000, RoundNearestRupee), 0)
	r.EDLI = Pct(capped, c.EDLIBP, 10000, RoundNearestRupee)
	return r
}

// ---- ESIC ----

type ESICConfig struct {
	EEBP, ERBP int64
	Ceiling    Paise // gross wage ceiling, inclusive
}

var DefaultESIC = ESICConfig{EEBP: 75, ERBP: 325, Ceiling: Rupees(21000)}

// ComputeESIC is ComputeESICCovered for a month whose wage is also the wage that decides coverage.
func ComputeESIC(esiWage Paise, c ESICConfig) (ee, er Paise) {
	return ComputeESICCovered(esiWage, esiWage, c)
}

// ComputeESICCovered: coverage is decided on the month's regular wage (coverage), which leaves out
// overtime and one-off payments; while it is <= ceiling, contributions are charged on everything
// earned (wage), overtime included. Each side is rounded up to the next rupee, as the ESIC portal does.
func ComputeESICCovered(coverage, esiWage Paise, c ESICConfig) (ee, er Paise) {
	if esiWage <= 0 || coverage > c.Ceiling {
		return 0, 0
	}
	return Pct(esiWage, c.EEBP, 10000, RoundUp), Pct(esiWage, c.ERBP, 10000, RoundUp)
}

// ---- Professional tax ----

// PTSlab: gross in [Min, Max] (Max 0 = open ended). Gender "" matches all; Month 0 matches
// every month, otherwise only that calendar month (e.g. February's larger instalment).
type PTSlab struct {
	Min, Max Paise
	Amount   Paise
	Gender   string
	Month    int
}

type PTConfig struct {
	Slabs []PTSlab
	// Months restricts deduction to these calendar months (half-yearly/annual states). Empty = monthly.
	Months []int
}

func ComputePT(gross Paise, gender string, month int, c PTConfig) Paise {
	if len(c.Months) > 0 {
		ok := false
		for _, m := range c.Months {
			ok = ok || m == month
		}
		if !ok {
			return 0
		}
	}
	best, bestScore := Paise(0), -1
	for _, s := range c.Slabs {
		if gross < s.Min || (s.Max != 0 && gross > s.Max) {
			continue
		}
		if s.Gender != "" && s.Gender != gender {
			continue
		}
		if s.Month != 0 && s.Month != month {
			continue
		}
		score := 0
		if s.Month != 0 {
			score += 2
		}
		if s.Gender != "" {
			score++
		}
		if score > bestScore {
			best, bestScore = s.Amount, score
		}
	}
	return best
}

// ---- Labour welfare fund ----

type LWFConfig struct {
	EE, ER Paise
	Months []int
}

func ComputeLWF(month int, c LWFConfig) (ee, er Paise) {
	for _, m := range c.Months {
		if m == month {
			return c.EE, c.ER
		}
	}
	return 0, 0
}

// ---- Statutory bonus ----

type BonusConfig struct {
	PctBP       int64 // 833 .. 2000
	CalcCeiling Paise // monthly wage ceiling for calculation (e.g. ₹7,000 or minimum wage)
	Eligible    Paise // eligibility ceiling (₹21,000); wages above are not eligible
}

func ComputeBonus(wage Paise, c BonusConfig) Paise {
	if wage <= 0 || (c.Eligible > 0 && wage > c.Eligible) {
		return 0
	}
	base := wage
	if c.CalcCeiling > 0 {
		base = min64(base, c.CalcCeiling)
	}
	return Pct(base, c.PctBP, 10000, RoundNearestRupee)
}

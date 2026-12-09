package engine

import (
	"fmt"
	"sort"
	"strings"
)

type HeadType string
type CalcType string

const (
	Earning  HeadType = "EARNING"
	Deduct   HeadType = "DEDUCTION"
	Employer HeadType = "EMPLOYER_CONTRIBUTION"

	CalcFixed     CalcType = "FIXED"
	CalcPctOfHead CalcType = "PERCENTAGE_OF_HEAD"
	CalcFormula   CalcType = "FORMULA"
	CalcStatutory CalcType = "STATUTORY"
)

// HeadDef is a salary head as configured in the master.
type HeadDef struct {
	Code                             string
	Type                             HeadType
	Calc                             CalcType
	Formula                          string // FORMULA; for PERCENTAGE_OF_HEAD the caller builds "PCT/100 * BASE" via PercentFormula
	Rounding                         Rounding
	Taxable, PFWage, ESIWage, PTWage bool
}

// PercentFormula expresses "pct % of base" as a formula (pct may be decimal, e.g. "12.5").
func PercentFormula(pct, base string) string {
	return fmt.Sprintf("%s / 100 * %s", pct, strings.ToUpper(base))
}

// ResolveStructure computes every non-statutory head of a monthly structure in dependency
// order. fixed holds the amounts of FIXED heads (paise). Cycles and unknown references are errors.
func ResolveStructure(heads []HeadDef, fixed map[string]Paise) (map[string]Paise, error) {
	byCode := map[string]*HeadDef{}
	for i := range heads {
		byCode[strings.ToUpper(heads[i].Code)] = &heads[i]
	}
	parsed := map[string]*Formula{}
	deps := map[string][]string{}
	for code, h := range byCode {
		switch h.Calc {
		case CalcFormula, CalcPctOfHead:
			f, err := ParseFormula(h.Formula)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", code, err)
			}
			parsed[code] = f
			for _, r := range f.Refs() {
				if _, ok := byCode[r]; !ok {
					return nil, fmt.Errorf("%s references unknown head %s", code, r)
				}
				deps[code] = append(deps[code], r)
			}
		}
	}
	out := map[string]Paise{}
	state := map[string]int{} // 0 new, 1 visiting, 2 done
	var visit func(c string, path []string) error
	visit = func(c string, path []string) error {
		switch state[c] {
		case 2:
			return nil
		case 1:
			return fmt.Errorf("circular reference: %s", strings.Join(append(path, c), " -> "))
		}
		state[c] = 1
		ds := deps[c]
		sort.Strings(ds)
		for _, d := range ds {
			if err := visit(d, append(path, c)); err != nil {
				return err
			}
		}
		h := byCode[c]
		switch h.Calc {
		case CalcFixed:
			out[c] = fixed[c]
		case CalcFormula, CalcPctOfHead:
			v, err := parsed[c].Eval(func(code string) (Paise, bool) { x, ok := out[code]; return x, ok })
			if err != nil {
				return fmt.Errorf("%s: %w", c, err)
			}
			out[c] = RoundRat(v, h.Rounding)
		}
		state[c] = 2
		return nil
	}
	codes := make([]string, 0, len(byCode))
	for c, h := range byCode {
		if h.Calc != CalcStatutory {
			codes = append(codes, c)
		}
	}
	sort.Strings(codes)
	for _, c := range codes {
		if err := visit(c, nil); err != nil {
			return nil, err
		}
	}
	return out, nil
}

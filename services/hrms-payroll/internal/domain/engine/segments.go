package engine

import "math/big"

// Segment is the part of a pay month before a salary revision took effect, paid at the structure that was
// then in force. The days of a month with segments are still one month: PF, ESIC, PT and TDS are worked out
// once on what all parts earned together.
type Segment struct {
	Heads []HeadDef
	Fixed map[string]Paise // FIXED head amounts, full month
	// BaseHalf is the segment's share of the month's basis days and LOPHalf its loss of pay, both in half-days.
	BaseHalf, LOPHalf int
}

// part is one resolved structure and the basis and payable half-days it covers.
type part struct {
	full      map[string]Paise
	base, pay int
}

// splitMonth resolves the earlier structures and shares the month's payable half-days between them and the
// structure in force at the end (the last part), which gets whatever the earlier ones did not use.
func splitMonth(earlier []Segment, latest map[string]Paise, basis, pay int) ([]part, []HeadDef, error) {
	var parts []part
	var defs []HeadDef
	left, base := pay, basis*2
	for _, s := range earlier {
		full, err := ResolveStructure(s.Heads, s.Fixed)
		if err != nil {
			return nil, nil, err
		}
		h := min(max(s.BaseHalf-s.LOPHalf, 0), left)
		left -= h
		base -= s.BaseHalf
		parts = append(parts, part{full: full, base: s.BaseHalf, pay: h})
		defs = append(defs, s.Heads...)
	}
	return append(parts, part{full: latest, base: max(base, 0), pay: left}), defs, nil
}

// blend is Σ full amount × half-days / (basis × 2), rounded once.
func blend(parts []part, code string, basis int, mode Rounding, halves func(part) int) Paise {
	sum := new(big.Int)
	for _, p := range parts {
		sum.Add(sum, new(big.Int).Mul(big.NewInt(p.full[code]), big.NewInt(int64(halves(p)))))
	}
	return RoundRat(new(big.Rat).SetFrac(sum, big.NewInt(int64(basis*2))), mode)
}

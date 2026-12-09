package finance

import "math/big"

// ---- EMI maths (integer paise; rational arithmetic only inside the reducing-balance formula) ----

func roundRat(r *big.Rat) int64 { // half-up to the nearest integer
	n, d := new(big.Int).Set(r.Num()), r.Denom()
	n.Mul(n, big.NewInt(2))
	n.Add(n, d)
	d2 := new(big.Int).Mul(d, big.NewInt(2))
	return n.Div(n, d2).Int64()
}

// buildSchedule returns one entry per month. FLAT charges interest on the full principal for
// the whole tenure; REDUCING charges it on the outstanding balance. The last instalment absorbs
// rounding so the principal components always sum to the principal.
func buildSchedule(principal int64, bps, months int, method string) []Installment {
	out := make([]Installment, 0, months)
	if months < 1 || principal < 1 {
		return out
	}
	switch {
	case bps == 0:
		per := principal / int64(months)
		for i := 0; i < months; i++ {
			p := per
			if i == months-1 {
				p = principal - per*int64(months-1)
			}
			out = append(out, Installment{p, 0, p})
		}
	case method == "FLAT":
		totalInt := roundRat(new(big.Rat).SetFrac(big.NewInt(principal*int64(bps)*int64(months)), big.NewInt(10000*12)))
		pp, ip := principal/int64(months), totalInt/int64(months)
		for i := 0; i < months; i++ {
			p, in := pp, ip
			if i == months-1 {
				p, in = principal-pp*int64(months-1), totalInt-ip*int64(months-1)
			}
			out = append(out, Installment{p, in, p + in})
		}
	default:
		r := new(big.Rat).SetFrac(big.NewInt(int64(bps)), big.NewInt(10000*12))
		pow := big.NewRat(1, 1)
		onePlus := new(big.Rat).Add(big.NewRat(1, 1), r)
		for i := 0; i < months; i++ {
			pow.Mul(pow, onePlus)
		}
		// emi = P*r*pow / (pow-1)
		num := new(big.Rat).Mul(new(big.Rat).Mul(big.NewRat(principal, 1), r), pow)
		emi := roundRat(num.Quo(num, new(big.Rat).Sub(pow, big.NewRat(1, 1))))
		bal := principal
		for i := 0; i < months; i++ {
			in := roundRat(new(big.Rat).Mul(big.NewRat(bal, 1), r))
			p := emi - in
			if i == months-1 || p > bal {
				p = bal
			}
			if p < 0 {
				p = 0
			}
			out = append(out, Installment{p, in, p + in})
			bal -= p
		}
	}
	return out
}

func totalOf(s []Installment) (t int64) {
	for _, i := range s {
		t += i.EMI
	}
	return
}

// Package engine is the pure payroll calculation core: no I/O, no floats. All money is
// integer paise (int64); percentages and formulas use exact rationals and are rounded
// once, per head, using the configured rounding mode.
package engine

import (
	"math"
	"math/big"
)

// Paise is an amount in 1/100 rupee.
type Paise = int64

// Rounding modes for payroll_settings.rounding_mode / salary_heads.rounding_mode.
type Rounding string

const (
	RoundNearestRupee Rounding = "NEAREST_RUPEE" // half-up to whole rupee
	RoundUp           Rounding = "ROUND_UP"      // ceil to whole rupee
	RoundDown         Rounding = "ROUND_DOWN"    // floor to whole rupee
	RoundExact2       Rounding = "EXACT_2_DECIMALS"
)

func (r Rounding) Valid() bool {
	switch r {
	case RoundNearestRupee, RoundUp, RoundDown, RoundExact2:
		return true
	}
	return false
}

// RoundRat converts an exact rational number of paise to integer paise per the mode.
func RoundRat(x *big.Rat, mode Rounding) Paise {
	if mode == "" {
		mode = RoundNearestRupee
	}
	step := big.NewInt(1) // paise granularity of the result
	if mode != RoundExact2 {
		step = big.NewInt(100)
	}
	// q = x / step as a rational; pick an integer per mode; result = integer * step.
	q := new(big.Rat).Quo(x, new(big.Rat).SetInt(step))
	num, den := q.Num(), q.Denom()
	fl := new(big.Int)
	rem := new(big.Int)
	fl.DivMod(num, den, rem) // Euclidean: floor for positive den
	switch mode {
	case RoundDown:
	case RoundUp:
		if rem.Sign() != 0 {
			fl.Add(fl, big.NewInt(1))
		}
	default: // half-up (away from zero for exact halves on positives)
		twice := new(big.Int).Mul(rem, big.NewInt(2))
		if twice.Cmp(den) >= 0 {
			fl.Add(fl, big.NewInt(1))
		}
	}
	fl.Mul(fl, step)
	if !fl.IsInt64() { // saturate rather than wrap
		if fl.Sign() < 0 {
			return math.MinInt64
		}
		return math.MaxInt64
	}
	return fl.Int64()
}

// Pct returns amount * num/den rounded per mode (e.g. Pct(basic, 12, 100, mode)).
func Pct(amount Paise, num, den int64, mode Rounding) Paise {
	r := new(big.Rat).SetFrac(new(big.Int).Mul(big.NewInt(amount), big.NewInt(num)), big.NewInt(den))
	return RoundRat(r, mode)
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}
func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// Rupees converts whole rupees to paise.
func Rupees(r int64) Paise { return r * 100 }

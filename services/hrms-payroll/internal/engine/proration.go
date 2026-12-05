package engine

import (
	"math/big"
	"time"
)

type DaysBasis string

const (
	CalendarDays DaysBasis = "CALENDAR_DAYS"
	Fixed30      DaysBasis = "FIXED_30"
	Fixed26      DaysBasis = "FIXED_26"
)

func (d DaysBasis) Valid() bool { return d == CalendarDays || d == Fixed30 || d == Fixed26 }

// BasisDays is the divisor for the month under the configured basis.
func BasisDays(b DaysBasis, year int, month time.Month) int {
	switch b {
	case Fixed30:
		return 30
	case Fixed26:
		return 26
	}
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// PayableDays is basis days minus loss-of-pay days, clamped to [0, basis]. LOP is in
// days and may be fractional in half-days, so it is expressed in half-days (2 = one day).
func PayableHalfDays(basis int, lopHalfDays int) int {
	p := basis*2 - lopHalfDays
	if p < 0 {
		return 0
	}
	if p > basis*2 {
		return basis * 2
	}
	return p
}

// Prorate scales a full-month amount by payable/basis (both in half-days) and rounds once.
func Prorate(full Paise, basis, payableHalf int, mode Rounding) Paise {
	if payableHalf >= basis*2 {
		return full
	}
	r := new(big.Rat).SetFrac(new(big.Int).Mul(big.NewInt(full), big.NewInt(int64(payableHalf))), big.NewInt(int64(basis*2)))
	return RoundRat(r, mode)
}

// OvertimePay is otMinutes at (monthly gross / (basis*8h)) x multiplierBP/10000.
func OvertimePay(monthlyGross Paise, basis int, otMinutes int, multiplierBP int64, mode Rounding) Paise {
	if otMinutes <= 0 || basis <= 0 {
		return 0
	}
	n := new(big.Int).Mul(big.NewInt(monthlyGross), big.NewInt(multiplierBP))
	n.Mul(n, big.NewInt(int64(otMinutes)))
	d := new(big.Int).Mul(big.NewInt(10000), big.NewInt(int64(basis)*8*60))
	return RoundRat(new(big.Rat).SetFrac(n, d), mode)
}

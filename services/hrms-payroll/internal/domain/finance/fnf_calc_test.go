package finance

import (
	"testing"
	"time"
)

func TestCompletedYears(t *testing.T) {
	d := func(s string) time.Time { v, _ := time.Parse("2006-01-02", s); return v }
	for _, c := range []struct {
		doj, lwd string
		want     int
	}{
		{"2019-01-05", "2026-12-31", 7},
		{"2019-01-05", "2024-01-04", 4}, // one day short of five years
		{"2019-01-05", "2024-01-05", 5},
		{"2026-06-01", "2026-12-31", 0},
		{"2024-02-29", "2025-02-28", 0}, // leap-day joiner has not yet completed a year
	} {
		if got := completedYears(d(c.doj), d(c.lwd)); got != c.want {
			t.Errorf("%s -> %s: %d, want %d", c.doj, c.lwd, got, c.want)
		}
	}
}

func TestGratuityFormulaAndRounding(t *testing.T) {
	// (Basic + DA) x 15/26 x years, round half up
	if got := ratio(3000000, 15*7, 26); got != 12115385 {
		t.Fatalf("gratuity = %d", got)
	}
	if got := ratio(1, 1, 2); got != 1 {
		t.Fatalf("half rounds up, got %d", got)
	}
	// the statutory ceiling applies to very high wages
	if g := ratio(100_000_000, 15*30, 26); g <= gratuityCapPaise {
		t.Fatalf("test wage must exceed the ceiling, got %d", g)
	}
}

func TestGratuityYearsRoundsAPartYearOverSixMonths(t *testing.T) {
	d := func(s string) time.Time { v, _ := time.Parse("2006-01-02", s); return v }
	for _, c := range []struct {
		doj, lwd string
		want     int
	}{
		{"2019-04-01", "2026-12-11", 8}, // 7 years 8 months
		{"2019-04-01", "2026-09-30", 7}, // exactly six months is not more than six
		{"2019-04-01", "2026-10-01", 8},
		{"2019-01-05", "2024-01-04", 4}, // eligibility still needs five completed years
		{"2019-01-05", "2023-10-04", 4},
		{"2019-01-05", "2024-07-05", 6},
	} {
		if got := gratuityYears(d(c.doj), d(c.lwd)); got != c.want {
			t.Errorf("%s -> %s: %d, want %d", c.doj, c.lwd, got, c.want)
		}
	}
}

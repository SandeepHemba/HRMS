package payroll

import (
	"slices"
	"testing"
	"time"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/engine"
)

func day(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }

func TestRevisionSplitsOnlyAfterTheFirstDay(t *testing.T) {
	start, end := day(9, 1), day(9, 30)
	rows := func(from ...time.Time) (out []StructRow) {
		for _, f := range from {
			out = append(out, StructRow{From: f})
		}
		return
	}
	for name, c := range map[string]struct {
		from []time.Time
		want int
	}{
		"one salary":             {[]time.Time{day(1, 5)}, 0},
		"revised on the 1st":     {[]time.Time{day(1, 5), day(9, 1)}, 0},
		"revised on the 2nd":     {[]time.Time{day(1, 5), day(9, 2)}, 2},
		"revised on the last":    {[]time.Time{day(1, 5), day(9, 30)}, 2},
		"revised next month":     {[]time.Time{day(1, 5), day(10, 1)}, 0},
		"revised twice":          {[]time.Time{day(1, 5), day(9, 10), day(9, 20)}, 3},
		"first salary mid-month": {[]time.Time{day(9, 16)}, 0},
	} {
		if got := len(revisedStructures(rows(c.from...), start, end)); got != c.want {
			t.Errorf("%s: %d segments, want %d", name, got, c.want)
		}
	}
}

func TestSegmentBaseSharesTheBasisDays(t *testing.T) {
	for name, c := range map[string]struct {
		kind  engine.DaysBasis
		basis int
		month time.Month
		from  int
		want  []int // half-days
	}{
		"calendar 31 days":     {engine.CalendarDays, 31, 10, 16, []int{30, 32}},
		"30-day month, Oct":    {engine.Fixed30, 30, 10, 16, []int{30, 30}},
		"30-day month, Feb":    {engine.Fixed30, 30, 2, 15, []int{28, 32}},
		"30-day month, 31st":   {engine.Fixed30, 30, 10, 31, []int{58, 2}},
		"26 working days":      {engine.Fixed26, 26, 9, 16, []int{26, 26}},
		"26 working days, 2nd": {engine.Fixed26, 26, 9, 2, []int{2, 50}},
	} {
		start := day(c.month, 1)
		end := start.AddDate(0, 1, -1)
		got := segmentBase(c.kind, c.basis, []time.Time{start, day(c.month, c.from)}, start, end)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

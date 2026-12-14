package payroll

import (
	"encoding/json"
	"math"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/engine"
)

// PaySegment describes one part of a month whose salary was revised part-way. It is frozen with the payslip
// so the breakdown can show which salary was paid for which days.
type PaySegment struct {
	StructureID   uuid.UUID `json:"structure_id"`
	EffectiveFrom string    `json:"effective_from"` // of the salary that applied
	From          string    `json:"from"`
	To            string    `json:"to"`
	PaidDays      float64   `json:"paid_days"`
	LOPDays       float64   `json:"lop_days"`
	MonthlyGross  int64     `json:"monthly_gross_paise"`
}

// revisedStructures returns the structures that split the window, oldest first, or nil when one salary
// covers it. A revision splits the window when it takes effect after the window's first day.
func revisedStructures(rows []StructRow, start, end time.Time) []StructRow {
	var out []StructRow
	for _, r := range rows { // already ordered by effective_from
		if r.From.After(end) {
			continue
		}
		if !r.From.After(start) {
			out = out[:0] // an older salary that had ended before the window does not count
		}
		out = append(out, r)
	}
	if len(out) < 2 {
		return nil
	}
	return out
}

// segmentStarts is the first day of each segment inside the window.
func segmentStarts(structs []StructRow, start time.Time) []time.Time {
	out := make([]time.Time, len(structs))
	for i, s := range structs {
		out[i] = s.From
		if s.From.Before(start) {
			out[i] = start
		}
	}
	return out
}

// segmentOf is the index of the segment a date belongs to.
func segmentOf(starts []time.Time, d time.Time) int {
	i := 0
	for i+1 < len(starts) && !d.Before(starts[i+1]) {
		i++
	}
	return i
}

// segmentBase shares the month's basis days (in half-days) between the segments. With calendar days or a
// 30-day month the days before a revision count as they fall on the calendar; a 26 working-day month is
// shared in proportion to the calendar days. Every segment keeps at least one day.
func segmentBase(kind engine.DaysBasis, basis int, starts []time.Time, start, end time.Time) []int {
	days := func(a, b time.Time) int { return int(b.Sub(a).Hours() / 24) }
	total := days(start, end) + 1
	out := make([]int, len(starts))
	used := 0
	for i := 0; i+1 < len(starts); i++ {
		upTo := days(start, starts[i+1])
		if kind == engine.Fixed26 {
			upTo = int(math.Round(float64(upTo) * float64(basis) / float64(total)))
		}
		upTo = min(upTo, basis-(len(starts)-1-i))
		upTo = max(upTo, used)
		out[i] = (upTo - used) * 2
		used = upTo
	}
	out[len(out)-1] = (basis - used) * 2
	return out
}

// snapSegments reads the split frozen with a payslip.
func snapSegments(snap map[string]any) (out []PaySegment) {
	b, err := json.Marshal(snap["segments"])
	if err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

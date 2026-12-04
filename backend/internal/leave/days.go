package leave

import (
	"errors"
	"time"

	"github.com/SandeepHemba/HRMS/backend/internal/db"
)

// DayPlan is the outcome of counting a leave range.
type DayPlan struct {
	Days  float64     // total leave days charged
	Dates []time.Time // calendar dates that carry leave (full days, or the single half day)
}

var (
	errNoWorkingDays  = errors.New("the selected dates contain no working days (weekly offs and public holidays are not leave)")
	errHalfNotWorking = errors.New("a half day can only be taken on a working day")
)

func isOff(d time.Time, weeklyOff []int16) bool {
	wd := int16(d.Weekday())
	for _, o := range weeklyOff {
		if o == wd {
			return true
		}
	}
	return false
}

// CountDays charges leave for [from, to] (dates are UTC midnights). Public holidays
// are never charged. Weekly offs are charged only for types with the sandwich rule
// (countOffs) and only when they fall between two working days of the range.
func CountDays(from, to time.Time, half db.LeaveHalf, weeklyOff []int16, holidays map[time.Time]bool, countOffs bool) (DayPlan, error) {
	if half != db.LeaveHalfNONE {
		if holidays[from] || isOff(from, weeklyOff) {
			return DayPlan{}, errHalfNotWorking
		}
		return DayPlan{Days: 0.5, Dates: []time.Time{from}}, nil
	}
	var all []time.Time
	first, last := -1, -1
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		all = append(all, d)
		if !holidays[d] && !isOff(d, weeklyOff) {
			if first < 0 {
				first = len(all) - 1
			}
			last = len(all) - 1
		}
	}
	if first < 0 {
		return DayPlan{}, errNoWorkingDays
	}
	var plan DayPlan
	for i, d := range all {
		switch {
		case holidays[d]:
		case !isOff(d, weeklyOff):
			plan.Dates = append(plan.Dates, d)
		case countOffs && i > first && i < last:
			plan.Dates = append(plan.Dates, d)
		}
	}
	plan.Days = float64(len(plan.Dates))
	return plan, nil
}

package payroll

// dayInput is what payroll knows about one day of an employee's service.
type dayInput struct {
	Status       string // attendance status, "" when the day has no record
	Paid, Unpaid int    // approved leave on the day, in half-days
	Rest         bool   // weekly off or public holiday
	Future       bool   // after today: assumed to be worked
}

// dayLOP returns the day's loss of pay in half-days, and whether the day shows the employee at work or
// on paid leave. The SQL function payroll_day_lop applies the same rules to attendance changed after
// the cut-off; keep the two in step.
func dayLOP(d dayInput) (lop int, present bool) {
	paid, unpaid := min(d.Paid, 2), min(d.Unpaid, 2)
	present = paid > 0
	// A day off never costs pay: a short punch there (approved extra work) is not an absence.
	if d.Rest && (d.Status == "ABSENT" || d.Status == "AUTO_ABSENT" || d.Status == "HALF_DAY") {
		return unpaid, present || d.Status == "HALF_DAY"
	}
	switch d.Status {
	case "ABSENT", "AUTO_ABSENT":
		return 2 - paid, present
	case "HALF_DAY": // one half worked; the other is paid only when paid leave covers it
		if paid > 0 {
			return 0, true
		}
		return 1, true
	case "LEAVE":
		return unpaid, present
	case "WEEK_OFF":
		return 0, present
	case "":
		switch {
		case d.Future:
			return unpaid, true
		case d.Rest:
			return unpaid, present
		}
		return 2 - paid, present // a working day: only paid leave covers what was not recorded
	}
	return 0, true // PRESENT
}

// monthLOP applies the whole-month rule: someone who was never at work and never on paid leave earns
// nothing, weekly offs and holidays included.
func monthLOP(lopHalf, basis int, present, lostWorkingDay bool) int {
	if !present && lostWorkingDay {
		return basis * 2
	}
	return min(lopHalf, basis*2)
}

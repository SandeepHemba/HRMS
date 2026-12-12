package payroll

import "testing"

func TestDayLOP(t *testing.T) {
	for _, c := range []struct {
		name    string
		in      dayInput
		lop     int
		present bool
	}{
		{"present", dayInput{Status: "PRESENT"}, 0, true},
		{"absent", dayInput{Status: "ABSENT"}, 2, false},
		{"absent with half-day paid leave", dayInput{Status: "AUTO_ABSENT", Paid: 1}, 1, true},
		{"half day", dayInput{Status: "HALF_DAY"}, 1, true},
		{"half day, other half paid leave", dayInput{Status: "HALF_DAY", Paid: 1}, 0, true},
		{"half day, other half without pay", dayInput{Status: "HALF_DAY", Unpaid: 1}, 1, true},
		{"paid leave", dayInput{Status: "LEAVE", Paid: 2}, 0, true},
		{"leave without pay", dayInput{Status: "LEAVE", Unpaid: 2}, 2, false},
		{"holiday", dayInput{Rest: true}, 0, false},
		{"leave without pay across a weekly off", dayInput{Rest: true, Unpaid: 2}, 2, false},
		{"working day with no record", dayInput{}, 2, false},
		{"half-day paid leave, nothing else recorded", dayInput{Paid: 1}, 1, true},
		{"future", dayInput{Future: true}, 0, true},
	} {
		lop, present := dayLOP(c.in)
		if lop != c.lop || present != c.present {
			t.Errorf("%s: got (%d, %v), want (%d, %v)", c.name, lop, present, c.lop, c.present)
		}
	}
}

func TestMonthLOPForSomeoneNeverAtWork(t *testing.T) {
	// 26 absent working days in a 30-day month: the four Sundays are not paid either
	if got := monthLOP(52, 30, false, true); got != 60 {
		t.Errorf("full month absent: %d half-days", got)
	}
	// February on a 30-day basis: 24 working days missed must still leave nothing to pay
	if got := monthLOP(48, 30, false, true); got != 60 {
		t.Errorf("february: %d half-days", got)
	}
	if got := monthLOP(50, 30, true, true); got != 50 {
		t.Errorf("one day worked keeps the weekly offs: %d", got)
	}
}

package payroll

import "testing"

func sums(s []installment) (p, i, e int64) {
	for _, x := range s {
		p, i, e = p+x.Principal, i+x.Interest, e+x.EMI
	}
	return
}

func TestBuildScheduleInterestFree(t *testing.T) {
	s := buildSchedule(100000, 0, 3, "REDUCING")
	if len(s) != 3 || s[0].EMI != 33333 || s[1].EMI != 33333 || s[2].EMI != 33334 {
		t.Fatalf("got %+v", s)
	}
}

func TestBuildScheduleFlat(t *testing.T) {
	s := buildSchedule(120000, 1200, 12, "FLAT") // 12% flat for a year = 14400
	p, i, e := sums(s)
	if p != 120000 || i != 14400 || e != 134400 || s[0].EMI != 11200 {
		t.Fatalf("p=%d i=%d e=%d first=%+v", p, i, e, s[0])
	}
}

func TestBuildScheduleReducing(t *testing.T) {
	s := buildSchedule(1000000, 1200, 12, "REDUCING") // Rs 10,000 at 12% for 12 months: EMI 888.49
	if s[0].EMI != 88849 || s[0].Interest != 10000 {
		t.Fatalf("first instalment %+v", s[0])
	}
	p, _, _ := sums(s)
	if p != 1000000 || len(s) != 12 {
		t.Fatalf("principal must clear exactly: %d over %d months", p, len(s))
	}
	for i, x := range s {
		if x.EMI <= 0 || x.EMI != x.Principal+x.Interest {
			t.Fatalf("instalment %d inconsistent: %+v", i+1, x)
		}
	}
	if one := buildSchedule(5000, 900, 1, "REDUCING"); len(one) != 1 || one[0].Principal != 5000 {
		t.Fatalf("single instalment: %+v", one)
	}
}

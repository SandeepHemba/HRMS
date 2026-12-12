package finance

import (
	"testing"
	"time"
)

func sums(s []Installment) (p, i, e int64) {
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

func TestPayoffChargesOnlyInterestAccrued(t *testing.T) {
	on := func(s string) time.Time { v, _ := time.Parse("2006-01-02", s); return v }
	row := func(no, month int, paid int64, status string) InstallmentView {
		return InstallmentView{No: no, Month: month, Year: 2026, Principal: 100_000, Interest: 3_100, EMI: 103_100, Paid: paid, Status: status}
	}
	rows := []InstallmentView{row(1, 11, 0, "PENDING"), row(2, 12, 0, "PENDING"), {No: 3, Month: 1, Year: 2027, Principal: 100_000, Interest: 3_100, EMI: 103_100, Status: "PENDING"}}

	// before the first interest period: principal only
	if got, _ := payoffOn(rows, on("2026-10-20")); got != 300_000 {
		t.Errorf("nothing accrued: %d", got)
	}
	// November in full, ten of December's 31 days, nothing for January
	got, take := payoffOn(rows, on("2026-12-10"))
	if got != 300_000+3_100+1_000 || take[1] != 103_100 || take[2] != 101_000 || take[3] != 100_000 {
		t.Errorf("accrued: %d %v", got, take)
	}
	// after the schedule ends everything is due
	if got, _ := payoffOn(rows, on("2027-03-01")); got != 309_300 {
		t.Errorf("all due: %d", got)
	}
	// money paid ahead counts against the payoff
	rows[2].Paid = 103_100
	if got, _ := payoffOn(rows, on("2026-10-20")); got != 196_900 {
		t.Errorf("paid ahead: %d", got)
	}
	// a skipped month's interest is still owed, once
	skipped := []InstallmentView{row(1, 11, 0, "SKIPPED"), row(2, 12, 0, "PENDING"), {No: 3, Month: 1, Year: 2027, Principal: 100_000, Interest: 3_100, EMI: 103_100, Status: "PENDING"}}
	if got, _ := payoffOn(skipped, on("2026-12-31")); got != 200_000+6_200 {
		t.Errorf("skipped: %d", got)
	}
	if got, _ := payoffOn(skipped, on("2027-03-01")); got != 206_200 {
		t.Errorf("skipped, all due: %d", got)
	}
}

package engine

import (
	"testing"
	"time"
)

// revised is September 2026 (30 days) with a revision on the 16th: 15 days on the old salary, 15 on the new.
func revised(oldBasic, newBasic int64, oldLOPHalf, newLOPHalf int) EmployeeInput {
	in := uatInput(newBasic, newBasic*2/5, 10000)
	in.Month = time.September
	old := uatInput(oldBasic, oldBasic*2/5, 8000)
	in.Earlier = []Segment{{Heads: old.Heads, Fixed: old.Fixed, BaseHalf: 30, LOPHalf: oldLOPHalf}}
	in.LOPHalfDays = oldLOPHalf + newLOPHalf
	return in
}

func TestRevisionFullAttendanceWorksOutStatutoryOnce(t *testing.T) {
	r := mustCompute(t, revised(30000, 40000, 0, 0))
	eq(t, "basic, half each", amountOf(r, "BASIC"), Rupees(35000))
	eq(t, "HRA", amountOf(r, "HRA"), Rupees(14000))
	eq(t, "special", amountOf(r, "SPL_ALLOW"), Rupees(9000))
	eq(t, "gross", r.Gross, Rupees(58000))
	eq(t, "EPF ceiling once, not per part", amountOf(r, "PF_EE"), Rupees(1800))
	eq(t, "one month of PT", amountOf(r, "PT"), Rupees(200))
	if len(r.SegmentHalfDays) != 2 || r.SegmentHalfDays[0] != 30 || r.SegmentHalfDays[1] != 30 {
		t.Fatalf("paid half-days %v", r.SegmentHalfDays)
	}
}

func TestRevisionThresholdsUseTheCombinedMonth(t *testing.T) {
	// old 20,000 gross and new 30,000: each half alone is under the PT slab, the month (25,000) is not
	in := uatInput(30000, 0, 0)
	in.Month = time.September
	old := uatInput(20000, 0, 0)
	in.Earlier = []Segment{{Heads: old.Heads, Fixed: old.Fixed, BaseHalf: 30}}
	r := mustCompute(t, in)
	eq(t, "gross", r.Gross, Rupees(25000))
	eq(t, "PT on the combined amount", amountOf(r, "PT"), Rupees(200))
	eq(t, "above the ESIC ceiling", amountOf(r, "ESI_EE"), 0)
}

func TestRevisionWithLossOfPayInEitherHalf(t *testing.T) {
	first := mustCompute(t, revised(30000, 45000, 4, 0))                      // two days lost at the old salary
	eq(t, "LOP in the first half", amountOf(first, "BASIC"), Rupees(35500))   // 30000*13/30 + 45000*15/30
	second := mustCompute(t, revised(30000, 45000, 0, 4))                     // two days lost at the revised salary
	eq(t, "LOP in the second half", amountOf(second, "BASIC"), Rupees(34500)) // 30000*15/30 + 45000*13/30
	both := mustCompute(t, revised(30000, 45000, 2, 2))
	eq(t, "one day in each", amountOf(both, "BASIC"), Rupees(35000))
	eq(t, "paid days", Paise(both.PayableHalfDays), 56)
	none := mustCompute(t, revised(30000, 45000, 30, 30))
	eq(t, "nothing worked", none.Gross, 0)
}

func TestRevisionBackPayUsesTheSalaryOfTheDate(t *testing.T) {
	paid := revised(30000, 45000, 4, 2)
	early := retroPriceAt(t, paid, 2, []int{2}) // one day recovered before the revision
	late := retroPriceAt(t, paid, 2, []int{0})  // and one after it
	if early.Gross <= 0 || late.Gross <= early.Gross {
		t.Fatalf("a day after the revision is worth more: before %d after %d", early.Gross, late.Gross)
	}
}

func retroPriceAt(t *testing.T, in EmployeeInput, delta int, earlier []int) RetroResult {
	t.Helper()
	r, err := PriceRetro(RetroInput{Paid: in, DeltaHalfDays: delta, EarlierDelta: earlier})
	if err != nil {
		t.Fatal(err)
	}
	if in.Earlier[0].LOPHalf != 4 {
		t.Fatal("the paid input must not change")
	}
	return r
}

package payroll

import "testing"

func TestBankAdviceLeavesOutHeldAndReleasedSalaries(t *testing.T) {
	items := []exItem{
		{Code: "E1", Net: 1000_00, Payout: PayoutPayable},
		{Code: "E2", Net: 2000_00, Payout: PayoutOnHold},
		{Code: "E3", Net: 3000_00, Payout: PayoutReleased},
	}
	tbl := bankAdviceTable(items, RunView{PayMonth: 7, PayYear: 2025})
	if len(tbl.Rows) != 2 || tbl.Rows[0][0].S != "E1" {
		t.Fatalf("only the payable salary goes to the bank: %v", tbl.Rows)
	}
	if got := tbl.Rows[1][5].S; got != "1000.00" {
		t.Fatalf("total %s", got)
	}
}

func TestReleaseLabelNamesTheHeldMonth(t *testing.T) {
	if got := releaseLabel(ReleasedHold{SourceMonth: 7, SourceYear: 2025}); got != "Released Hold Salary (Jul 2025)" {
		t.Fatal(got)
	}
}

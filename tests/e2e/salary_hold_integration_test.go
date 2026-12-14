//go:build integration

package e2e

import (
	"context"
	"strings"
	"testing"
)

func TestHoldAndReleaseSalary(t *testing.T) {
	s := newHardSetup(t)
	p := s.p
	ctx := context.Background()
	const pb = "/api/v1/admin/payroll"

	count := func(q string, args ...any) (n int) {
		t.Helper()
		if err := p.env.Owner.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatalf("count: %v", err)
		}
		return
	}
	payments := func(run string) int {
		return count(`SELECT count(*) FROM payroll_payment_records WHERE run_id=$1 AND employee_id=$2`, run, s.empID)
	}
	var runID string
	get := func() (map[string]any, map[string]any) { // the run detail and the employee's line
		t.Helper()
		d := p.must("GET", pb+"/runs/"+runID+"?lines=true", p.admin, nil, 200)
		for _, it := range items(t, d, "items") {
			if str(it, "employee_id") == s.empID {
				return d, it
			}
		}
		t.Fatal("the employee has no payslip in the run")
		return nil, nil
	}
	create := func(month int) {
		t.Helper()
		run := p.must("POST", pb+"/runs", p.admin, map[string]any{"month": month, "year": 2026}, 201)
		runID = str(run["run"].(map[string]any), "id")
	}
	step := func(what string, want int) {
		t.Helper()
		p.must("POST", pb+"/runs/"+runID+"/"+what, p.admin, nil, want)
	}
	itemPath := func() string {
		_, it := get()
		return pb + "/runs/" + runID + "/items/" + str(it, "id")
	}
	advice := func() string {
		t.Helper()
		code, body, _ := p.raw("GET", pb+"/runs/"+runID+"/export/bank-advice?format=csv", p.admin)
		if code != 200 {
			t.Fatalf("bank advice -> %d %s", code, body)
		}
		return string(body)
	}

	s.present(2026, 8)
	s.present(2026, 9)
	s.present(2026, 10)

	// August: held while DRAFT, the hold survives recalculation, can be removed and set again
	create(8)
	p.must("POST", itemPath()+"/hold", p.admin, map[string]any{"reason": "  "}, 422)
	p.must("POST", itemPath()+"/hold", s.empTok, map[string]any{"reason": "not mine to do"}, 403)
	p.must("POST", itemPath()+"/hold", p.admin, map[string]any{"reason": "bank account under review"}, 200)
	create(8)
	d, it := get()
	if str(it, "payout_status") != "ON_HOLD" || str(it, "hold_reason") != "bank account under review" {
		t.Fatalf("the hold did not survive recalculation: %v", it)
	}
	held := num(it, "net_paise")
	if tot := d["totals"].(map[string]any); num(tot, "held_employees") != 1 || num(tot, "held_net_paise") != held || held <= 0 {
		t.Fatalf("held totals: %v", tot)
	}
	p.must("DELETE", itemPath()+"/hold", p.admin, nil, 200)
	if _, it = get(); str(it, "payout_status") != "PAYABLE" || str(it, "hold_reason") != "" {
		t.Fatalf("hold not removed: %v", it)
	}
	p.must("POST", itemPath()+"/hold", p.admin, map[string]any{"reason": "bank account under review"}, 200)
	step("process", 200)
	if strings.Contains(advice(), str(it, "emp_code")) {
		t.Fatalf("a held salary is in the bank advice:\n%s", advice())
	}
	// statutory reports still carry the held employee
	if code, body, _ := p.raw("GET", pb+"/runs/"+runID+"/export/epf-ecr?format=csv", p.admin); code != 200 || !strings.Contains(string(body), "Ravi") {
		t.Fatalf("ECR -> %d\n%s", code, body)
	}
	p.must("POST", itemPath()+"/release", p.admin, map[string]any{"method": "NEXT_RUN"}, 409) // not paid yet
	step("lock", 200)
	step("mark-paid", 200)
	if n := payments(runID); n != 0 {
		t.Fatalf("a held salary was recorded as paid (%d records)", n)
	}
	p.must("POST", itemPath()+"/hold", p.admin, map[string]any{"reason": "too late"}, 409)
	p.must("DELETE", itemPath()+"/hold", p.admin, nil, 409)

	// released directly, with the payment reference
	p.must("POST", itemPath()+"/release", p.admin, map[string]any{"method": "DIRECT"}, 422)
	p.must("POST", itemPath()+"/release", p.admin, map[string]any{"method": "DIRECT", "payment_reference": "UTR-HOLD-1", "paid_on": "2026-10-05", "payment_mode": "NEFT"}, 200)
	_, it = get()
	if str(it, "payout_status") != "RELEASED" || str(it, "release_method") != "DIRECT" || it["release_paid"] != true {
		t.Fatalf("direct release: %v", it)
	}
	if n := count(`SELECT count(*) FROM payroll_payment_records WHERE run_id=$1 AND employee_id=$2 AND payment_reference='UTR-HOLD-1' AND amount_paise=$3`, runID, s.empID, held); n != 1 {
		t.Fatalf("payment record of the release: %d", n)
	}
	p.must("POST", itemPath()+"/release", p.admin, map[string]any{"method": "NEXT_RUN"}, 409) // only once

	// September: held, paid with the run still holding it, then carried into October
	create(9)
	step("process", 200)
	step("lock", 200)
	p.must("POST", itemPath()+"/hold", p.admin, map[string]any{"reason": "clearance pending"}, 200) // LOCKED is still before PAID
	step("mark-paid", 200)
	sepRun, sepItem := runID, itemPath()
	_, sep := get()
	sepNet := num(sep, "net_paise")

	create(10)
	octRun := runID
	_, before := get()
	p.must("POST", sepItem+"/release", p.admin, map[string]any{"method": "NEXT_RUN"}, 200) // the open October draft picks it up
	_, oct := get()
	if lineAmt(oct, "HOLD_REL") != sepNet {
		t.Fatalf("released hold line %d, want %d: %v", lineAmt(oct, "HOLD_REL"), sepNet, oct["lines"])
	}
	for _, code := range []string{"PF_EE", "ESI_EE", "PT", "TDS"} {
		if lineAmt(oct, code) != lineAmt(before, code) {
			t.Fatalf("%s changed because of the released salary: %d -> %d", code, lineAmt(before, code), lineAmt(oct, code))
		}
	}
	if num(oct, "net_paise") != num(before, "net_paise")+sepNet {
		t.Fatalf("net %d, want %d", num(oct, "net_paise"), num(before, "net_paise")+sepNet)
	}
	create(10) // recalculating does not add it twice
	if _, again := get(); num(again, "net_paise") != num(oct, "net_paise") {
		t.Fatalf("recalculation changed the net to %d", num(again, "net_paise"))
	}
	step("process", 200)
	step("lock", 200)
	step("mark-paid", 200)
	if n := count(`SELECT count(*) FROM payroll_salary_holds WHERE run_id=$1 AND paid_at IS NOT NULL AND release_run_id=$2`, sepRun, octRun); n != 1 {
		t.Fatal("the carried release is not marked paid")
	}
	if n := payments(sepRun); n != 0 {
		t.Fatalf("September must have no payment record of its own, has %d", n)
	}
	for _, action := range []string{"PAYROLL_SALARY_HELD", "PAYROLL_SALARY_HOLD_REMOVED", "PAYROLL_SALARY_RELEASED"} {
		if p.auditCount(action) == 0 {
			t.Errorf("no audit entry %s", action)
		}
	}

	// the annual statement counts the September salary once, in September
	ann := p.must("GET", pb+"/employees/"+s.empID+"/annual-statement?fy=2026-27", p.admin, nil, 200)
	var gross, slips int64
	for _, m := range items(t, ann, "months") {
		gross += num(m, "gross_paise")
		slips++
	}
	stored := int64(count(`SELECT sum(gross_paise)::bigint FROM payroll_items WHERE employee_id=$1`, s.empID))
	if slips != 3 || gross != stored-sepNet {
		t.Errorf("annual gross %d over %d months, want %d", gross, slips, stored-sepNet)
	}
}

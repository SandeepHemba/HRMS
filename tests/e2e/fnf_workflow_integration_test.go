//go:build integration

package e2e

import (
	"context"
	"strings"
	"testing"
	"time"
)

// TestFullAndFinalOfALeavingEmployee covers a mid-month exit: pro-rated final salary, leave encashment of
// Earned Leave, gratuity below and above five years, notice shortfall and buyout, loan clawback, the held
// salary of an earlier month, and the payroll draft leaving the final month to the settlement.
func TestFullAndFinalOfALeavingEmployee(t *testing.T) {
	s := newHardSetup(t)
	p := s.p
	ctx := context.Background()
	const pb, fnf, fa = "/api/v1/admin/payroll", "/api/v1/admin/fnf", "/api/v1/admin/finance"

	// October is locked with the employee's salary on hold, then paid
	s.present(2026, 10)
	run := p.must("POST", pb+"/runs", p.admin, map[string]any{"month": 10, "year": 2026}, 201)
	oct := str(run["run"].(map[string]any), "id")
	itemOf := func(rid string) map[string]any {
		for _, it := range items(t, p.must("GET", pb+"/runs/"+rid+"?lines=true", p.admin, nil, 200), "items") {
			if str(it, "employee_id") == s.empID {
				return it
			}
		}
		return nil
	}
	held := itemOf(oct)
	hold := pb + "/runs/" + oct + "/items/" + str(held, "id")
	p.must("POST", hold+"/hold", p.admin, map[string]any{"reason": "exit under discussion"}, 200)
	p.must("POST", pb+"/runs/"+oct+"/process", p.admin, nil, 200)
	p.must("POST", pb+"/runs/"+oct+"/lock", p.admin, nil, 200)
	p.must("POST", pb+"/runs/"+oct+"/mark-paid", p.admin, nil, 200)
	heldNet := num(itemOf(oct), "net_paise")
	hold = pb + "/runs/" + oct + "/items/" + str(itemOf(oct), "id") // processing rebuilt the payslips

	// November: a draft run exists before the settlement is started
	p.clk.set(time.Date(2026, 11, 16, 10, 0, 0, 0, hardIST))
	s.present(2026, 11)
	nov := str(p.must("POST", pb+"/runs", p.admin, map[string]any{"month": 11, "year": 2026}, 201)["run"].(map[string]any), "id")
	if itemOf(nov) == nil {
		t.Fatal("setup: the employee is in the draft")
	}

	p.sql(`UPDATE employees SET status='EXITED', exit_date='2026-11-15', exit_reason='Resigned' WHERE id=$1`, s.empID)
	cands := items(t, p.must("GET", fnf+"/candidates", p.admin, nil, 200), "items")
	if len(cands) != 1 || str(cands[0], "employee_id") != s.empID || str(cands[0], "exit_date") != "2026-11-15" {
		t.Fatalf("candidates: %v", cands)
	}

	// 6 days of Earned Leave and a running loan of 5,000
	el := ""
	for _, lt := range items(t, p.must("GET", "/api/v1/leave/types", p.admin, nil, 200), "items") {
		if str(lt, "code") == "EL" {
			el = str(lt, "id")
		}
	}
	if el == "" {
		el = str(p.must("POST", "/api/v1/leave/types", p.admin, map[string]any{"code": "EL", "name": "Earned Leave", "paid": true, "tracked": true, "accrual": "YEARLY", "annual_days": 12}, 201), "id")
	}
	p.sql(`DELETE FROM leave_ledger WHERE company_id=$1 AND employee_id=$2 AND leave_type_id=$3`, p.co, s.empID, el)
	p.sql(`INSERT INTO leave_ledger (company_id, employee_id, leave_type_id, year, txn, qty, note) VALUES ($1,$2,$3,2026,'ADJUST'::leave_txn,6,'opening')`, p.co, s.empID, el)
	p.must("POST", fa+"/loan-heads", p.admin, map[string]any{"code": "PL", "name": "Personal loan", "category": "LOAN", "max_amount_paise": 10000000, "max_tenure_months": 12}, 201)
	head := items(t, p.must("GET", fa+"/loan-heads", p.admin, nil, 200), "items")[0]
	p.sql(`INSERT INTO employee_loans (company_id, employee_id, head_id, requested_paise, principal_paise, tenure_months, emi_amount_paise, total_payable_paise, outstanding_paise, status, disbursement_date)
		VALUES ($1,$2,$3,500000,500000,2,250000,500000,500000,'DISBURSED','2026-11-01')`, p.co, s.empID, str(head, "id"))
	p.sql(`INSERT INTO loan_repayment_schedule (company_id, loan_id, employee_id, installment_no, due_month, due_year, principal_component_paise, interest_component_paise, emi_paise)
		SELECT $1, id, $2, n, CASE n WHEN 1 THEN 11 ELSE 12 END, 2026, 250000, 0, 250000 FROM employee_loans, generate_series(1,2) n WHERE employee_id=$2`, p.co, s.empID)

	in := map[string]any{"employee_id": s.empID, "last_working_day": "2026-11-15", "exit_reason": "Resigned to relocate", "notice_served_days": 10}
	// a preview stores nothing
	if v := p.must("POST", fnf+"/preview", p.admin, in, 200); v["status"] != "PREVIEW" || num(v, "salary_gross_paise") != 2500000 {
		t.Fatalf("preview: %v", v)
	}
	if l := items(t, p.must("GET", fnf, p.admin, nil, 200), "items"); len(l) != 0 {
		t.Fatalf("preview must not save: %v", l)
	}

	f := p.must("POST", fnf, p.admin, in, 201)
	id := str(f, "id")
	// half a month of 50,000; 20 of 30 notice days short; 6 days x 30,000/26; under five years: no gratuity
	want := map[string]int64{"salary_gross_paise": 2500000, "salary_paid_days": 15, "notice_recovery_paise": 3333333, "gratuity_paise": 0,
		"leave_encashment_paise": 692308, "loan_recovery_paise": 500000, "held_salary_paise": heldNet, "salary_month": 11}
	for k, v := range want {
		if num(f, k) != v {
			t.Errorf("%s = %d, want %d", k, num(f, k), v)
		}
	}
	net := num(f, "salary_gross_paise") + 692308 + heldNet - num(f, "salary_deductions_paise") - 3333333 - 500000
	if num(f, "net_payable_paise") != net {
		t.Errorf("net %d, want %d", num(f, "net_payable_paise"), net)
	}
	// the draft run now leaves the employee out, and the held salary cannot be released on its own
	if itemOf(nov) != nil {
		t.Fatal("the draft run must leave the final month to the settlement")
	}
	p.must("POST", hold+"/release", p.admin, map[string]any{"method": "DIRECT", "payment_reference": "X1", "paid_on": "2026-11-16"}, 409)

	// divisor of 30 days, a buyout instead of a shortfall, and five and more years of service
	p.sql(`UPDATE employees SET doj='2020-01-05' WHERE id=$1`, s.empID)
	in["notice_served_days"], in["notice_buyout_days"], in["encashment_basis"] = 30, 6, "BASIC_30"
	f = p.must("PUT", fnf+"/"+id, p.admin, in, 200)
	// 6y 10m rounds up to 7 years: 30,000 x 15/26 x 7
	for k, v := range map[string]int64{"completed_years": 7, "gratuity_paise": 12115385, "gratuity_exempt_paise": 12115385, "gratuity_taxable_paise": 0,
		"notice_recovery_paise": 0, "notice_buyout_paise": 1000000, "leave_encashment_paise": 600000} {
		if num(f, k) != v {
			t.Errorf("%s = %d, want %d", k, num(f, k), v)
		}
	}
	// HR changes the gratuity, with a reason; the part above 20 lakh is taxable
	in["gratuity_override_paise"] = 350000000
	p.must("PUT", fnf+"/"+id, p.admin, in, 422)
	in["gratuity_override_reason"] = "agreed in the offer letter"
	f = p.must("PUT", fnf+"/"+id, p.admin, in, 200)
	if num(f, "gratuity_paise") != 350000000 || num(f, "gratuity_exempt_paise") != 200000000 || num(f, "gratuity_taxable_paise") != 150000000 || num(f, "salary_deductions_paise") <= 180000 {
		t.Fatalf("override and tax on the taxable part: %v", f)
	}
	delete(in, "gratuity_override_paise")
	delete(in, "gratuity_override_reason")
	f = p.must("PUT", fnf+"/"+id, p.admin, in, 200)

	p.must("POST", fnf+"/"+id+"/process", p.admin, nil, 200)
	p.must("POST", fnf+"/"+id+"/lock", p.admin, nil, 200)
	paid := p.must("POST", fnf+"/"+id+"/pay", p.admin, map[string]any{"payment_mode": "BANK_TRANSFER", "payment_reference": "UTR-77", "paid_on": "2026-11-16"}, 200)
	if paid["status"] != "PAID" || num(paid, "net_payable_paise") != num(f, "net_payable_paise") {
		t.Fatalf("paid: %v", paid)
	}
	var loan, holdSt, method, payout string
	var holdPaid bool
	if err := p.env.Owner.QueryRow(ctx, `SELECT status FROM employee_loans WHERE employee_id=$1`, s.empID).Scan(&loan); err != nil || loan != "CLOSED" {
		t.Fatalf("loan %s %v", loan, err)
	}
	if err := p.env.Owner.QueryRow(ctx, `SELECT h.status, h.release_method, h.paid_at IS NOT NULL, i.payout_status FROM payroll_salary_holds h
		JOIN payroll_items i ON i.run_id=h.run_id AND i.employee_id=h.employee_id WHERE h.employee_id=$1`, s.empID).Scan(&holdSt, &method, &holdPaid, &payout); err != nil {
		t.Fatal(err)
	}
	if holdSt != "RELEASED" || method != "FNF" || !holdPaid || payout != "RELEASED" {
		t.Fatalf("hold: %s %s %v %s", holdSt, method, holdPaid, payout)
	}
	// a salary held after the settlement was paid can still be paid directly, never through a later run
	p.must("POST", pb+"/runs/"+nov+"/process", p.admin, nil, 200)
	p.must("POST", pb+"/runs/"+nov+"/lock", p.admin, nil, 200)
	s.present(2026, 9)
	sep := str(p.must("POST", pb+"/runs", p.admin, map[string]any{"month": 9, "year": 2026}, 201)["run"].(map[string]any), "id")
	p.must("POST", pb+"/runs/"+sep+"/items/"+str(itemOf(sep), "id")+"/hold", p.admin, map[string]any{"reason": "found after the exit"}, 200)
	p.must("POST", pb+"/runs/"+sep+"/process", p.admin, nil, 200)
	p.must("POST", pb+"/runs/"+sep+"/lock", p.admin, nil, 200)
	p.must("POST", pb+"/runs/"+sep+"/mark-paid", p.admin, nil, 200)
	late := pb + "/runs/" + sep + "/items/" + str(itemOf(sep), "id") + "/release"
	p.must("POST", late, p.admin, map[string]any{"method": "NEXT_RUN"}, 409)
	p.must("POST", late, p.admin, map[string]any{"method": "DIRECT", "payment_mode": "NEFT", "payment_reference": "LATE-1", "paid_on": "2026-11-16"}, 200)

	code, body, _ := p.raw("GET", fnf+"/"+id+"/csv", p.admin)
	for _, wanted := range []string{"15-11-2026", "16-11-2026", "Held salary Oct 2026", "Loan Recovery - Personal loan", "Notice buyout", "Gratuity"} {
		if code != 200 || !strings.Contains(body, wanted) {
			t.Fatalf("csv lacks %q: %d %s", wanted, code, body)
		}
	}
}

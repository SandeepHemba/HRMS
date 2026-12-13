//go:build integration

package e2e

import (
	"context"
	"strings"
	"testing"
	"time"
)

// TestInsurancePayrollDeductionAndFnf covers the group-insurance premium on payroll and the
// full-and-final settlement end to end: notice, gratuity, leave encashment, loan/advance/uniform
// recoveries, the approval gate, the exit and the immutable record.
func TestInsurancePayrollDeductionAndFnf(t *testing.T) {
	p := newP2(t)
	ctx := context.Background()
	ist := time.FixedZone("IST", 5*3600+1800)
	p.clk.set(time.Date(2026, 12, 5, 10, 0, 0, 0, ist))
	empTok, othTok, supTok, _, bTok, ids := p.peopleSetup()
	const pb, ins, fnf, fa = "/api/v1/admin/payroll", "/api/v1/admin/people/insurance", "/api/v1/admin/fnf", "/api/v1/admin/finance"
	empID := ids["emp"]

	p.sql(`UPDATE employees SET doj='2019-01-05' WHERE id=$1`, empID)
	p.must("POST", pb+"/employees/"+empID+"/structure", p.admin, map[string]any{"effective_from": "2026-01-05", "components": []any{
		map[string]any{"head_code": "BASIC", "amount_paise": 3000000}, map[string]any{"head_code": "HRA"}, map[string]any{"head_code": "SPL_ALLOW", "amount_paise": 800000}}}, 201)
	if _, err := p.env.Owner.Exec(ctx, `INSERT INTO att_daily (company_id, employee_id, business_date, status, worked_min)
		SELECT $1, $2, d::date, 'PRESENT'::att_day_status, 480 FROM generate_series('2026-11-01'::date, '2026-11-30'::date, '1 day') d`, p.co, empID); err != nil {
		t.Fatal(err)
	}

	// ---- insurance premium on payroll ----
	pol := p.must("POST", ins+"/policies", p.admin, map[string]any{"policy_number": "GHI-9", "provider_name": "Star Health", "policy_type": "GROUP_HEALTH", "sum_insured_paise": 50000000,
		"employee_premium_paise": 25000, "employer_premium_paise": 75000, "valid_from": "2026-04-01", "valid_to": "2027-03-31"}, 201)
	free := p.must("POST", ins+"/policies", p.admin, map[string]any{"policy_number": "ACC-1", "provider_name": "Acme Re", "policy_type": "GROUP_ACCIDENT", "sum_insured_paise": 100000000,
		"employee_premium_paise": 0, "employer_premium_paise": 50000, "valid_from": "2026-04-01", "valid_to": "2027-03-31"}, 201)
	en := p.must("POST", ins+"/enrollments", p.admin, map[string]any{"policy_id": str(pol, "id"), "employee_id": empID}, 201)
	p.must("POST", ins+"/enrollments", p.admin, map[string]any{"policy_id": str(free, "id"), "employee_id": empID}, 201)
	deduction := func() int64 {
		p.must("POST", pb+"/runs", p.admin, map[string]any{"month": 11, "year": 2026}, 201)
		runs := items(t, p.must("GET", pb+"/runs", p.admin, nil, 200), "items")
		it := items(t, p.must("GET", pb+"/runs/"+str(runs[0], "id")+"?lines=true", p.admin, nil, 200), "items")
		if len(it) != 1 {
			t.Fatalf("one structured employee expected: %v", it)
		}
		if a := lineAmt(it[0], "INSURANCE_DED"); a > 0 {
			return a
		}
		return 0
	}
	if got := deduction(); got != 25000 {
		t.Fatalf("INSURANCE_DED must equal the employee premium of active enrollments, got %d", got)
	}
	p.must("POST", ins+"/enrollments/"+str(en, "id")+"/cancel", p.admin, nil, 200)
	if got := deduction(); got != 0 {
		t.Fatalf("a cancelled enrollment must stop the deduction, got %d", got)
	}
	p.must("POST", ins+"/enrollments", p.admin, map[string]any{"policy_id": str(pol, "id"), "employee_id": empID}, 201)
	p.sql(`UPDATE insurance_policies SET valid_to='2026-10-31' WHERE company_id=$1 AND policy_number='GHI-9'`, p.co)
	if got := deduction(); got != 0 {
		t.Fatalf("a policy that lapsed before the pay month must not deduct, got %d", got)
	}
	p.sql(`UPDATE insurance_policies SET valid_to='2027-03-31' WHERE company_id=$1 AND policy_number='GHI-9'`, p.co)
	if got := deduction(); got != 25000 {
		t.Fatalf("restored policy: %d", got)
	}
	// leave the cover in place but stop the draft run holding anything
	p.sql(`DELETE FROM payroll_runs WHERE company_id=$1`, p.co)

	// ---- masters ----
	np := items(t, p.must("GET", fnf+"/notice-policies", p.admin, nil, 200), "items")
	if len(np) != 1 || np[0]["required_notice_days"] != float64(30) || np[0]["is_default"] != true {
		t.Fatalf("notice policies default to 30 days: %v", np)
	}
	p.must("PUT", fnf+"/notice-policies/"+ids["desg"], p.admin, map[string]any{"required_notice_days": 400}, 422)
	p.must("PUT", fnf+"/notice-policies/"+ids["desg"], empTok, map[string]any{"required_notice_days": 0}, 403)
	p.must("PUT", fnf+"/notice-policies/"+ids["desg"], bTok, map[string]any{"required_notice_days": 10}, 404)
	p.must("PUT", fnf+"/notice-policies/"+ids["desg"], p.admin, map[string]any{"required_notice_days": 60}, 200)
	lt := p.must("POST", "/api/v1/leave/types", p.admin, map[string]any{"code": "PRIV", "name": "Privilege Leave", "paid": true, "tracked": true, "accrual": "YEARLY", "annual_days": 12}, 201)
	nt := p.must("POST", "/api/v1/leave/types", p.admin, map[string]any{"code": "LWP2", "name": "Unpaid", "paid": false, "tracked": false, "accrual": "NONE"}, 201)
	p.must("PUT", fnf+"/encashment-rules/"+str(nt, "id"), p.admin, map[string]any{"max_encashable_days": 5}, 409)
	p.must("PUT", fnf+"/encashment-rules/"+str(lt, "id"), p.admin, map[string]any{"max_encashable_days": 8}, 200)
	p.must("PUT", fnf+"/encashment-rules/"+str(lt, "id"), bTok, map[string]any{"max_encashable_days": 8}, 404)
	p.sql(`INSERT INTO leave_ledger (company_id, employee_id, leave_type_id, year, txn, qty, note) SELECT $1,$2,$3,2026,'ADJUST'::leave_txn,10,'opening' `, p.co, empID, str(lt, "id"))

	// ---- open balances owed to the company ----
	p.must("POST", fa+"/loan-heads", p.admin, map[string]any{"code": "PL", "name": "Personal loan", "category": "LOAN", "max_amount_paise": 10000000, "max_tenure_months": 12}, 201)
	head := items(t, p.must("GET", fa+"/loan-heads", p.admin, nil, 200), "items")[0]
	p.sql(`INSERT INTO employee_loans (company_id, employee_id, head_id, requested_paise, principal_paise, tenure_months, emi_amount_paise, total_payable_paise, outstanding_paise, status, disbursement_date)
		VALUES ($1,$2,$3,500000,500000,2,250000,500000,500000,'DISBURSED','2026-11-01')`, p.co, empID, str(head, "id"))
	p.sql(`INSERT INTO loan_repayment_schedule (company_id, loan_id, employee_id, installment_no, due_month, due_year, principal_component_paise, interest_component_paise, emi_paise)
		SELECT $1, id, $2, n, 11+n, 2026, 250000, 0, 250000 FROM employee_loans, generate_series(1,1) n WHERE employee_id=$2`, p.co, empID)
	p.sql(`INSERT INTO loan_repayment_schedule (company_id, loan_id, employee_id, installment_no, due_month, due_year, principal_component_paise, interest_component_paise, emi_paise)
		SELECT $1, id, $2, 2, 1, 2027, 250000, 0, 250000 FROM employee_loans WHERE employee_id=$2`, p.co, empID)
	p.sql(`INSERT INTO program_advances (company_id, employee_id, program_name, requested_paise, approved_paise, balance_paise, status, settlement_mode, disbursed_at)
		VALUES ($1,$2,'Workshop',100000,100000,100000,'DISBURSED',NULL,'2026-11-10')`, p.co, empID)
	p.sql(`INSERT INTO inv_salary_recoveries (company_id, employee_id, source_type, source_id, amount_paise, note) VALUES ($1,$2,'SCRAP_RETURN',gen_random_uuid(),30000,'Lost shirt')`, p.co, empID)

	// ---- calculate ----
	in := map[string]any{"employee_id": empID, "last_working_day": "2026-12-31", "exit_reason": "Resigned for a better role", "notice_served_days": 45,
		"manual_adjustment_paise": 50000, "manual_adjustment_reason": "Referral bonus owed"}
	for who, tok := range map[string]string{"employee": empTok, "supervisor": supTok, "other employee": othTok} {
		if c, _ := p.do("POST", fnf, tok, in); c != 403 {
			t.Fatalf("%s created an F&F: %d", who, c)
		}
	}
	p.must("POST", fnf, bTok, in, 404)
	bad := func(m map[string]any) map[string]any {
		o := map[string]any{}
		for k, v := range in {
			o[k] = v
		}
		for k, v := range m {
			o[k] = v
		}
		return o
	}
	p.must("POST", fnf, p.admin, bad(map[string]any{"manual_adjustment_reason": ""}), 422)   // reason is mandatory for an adjustment
	p.must("POST", fnf, p.admin, bad(map[string]any{"last_working_day": "2018-01-01"}), 422) // before joining
	p.must("POST", fnf, p.admin, bad(map[string]any{"last_working_day": "31/12/2026"}), 422) // format
	p.must("POST", fnf, p.admin, bad(map[string]any{"employee_id": "00000000-0000-4000-8000-000000000001"}), 404)
	p.must("POST", fnf, p.admin, bad(map[string]any{"is_settled": true}), 400) // unknown field
	p.must("POST", fnf, p.admin, bad(map[string]any{"encashment_basis": "WEEKLY"}), 422)
	f := p.must("POST", fnf, p.admin, in, 201)
	fid := str(f, "id")
	// gross 50,000.00: basic 30,000 + HRA 40% 12,000 + special 8,000. Notice 60d, served 45 -> 15d x gross/30.
	// Gratuity 30,000 x 15/26 x 8 yrs (7y 11m rounds up) = 138,461.54; leave 8 of 10 days x 30,000/26 = 9,230.77.
	want := map[string]int64{"required_notice_days": 60, "notice_shortfall_days": 15, "notice_recovery_paise": 2500000, "completed_years": 8, "gratuity_paise": 13846154,
		"leave_encashment_paise": 923077, "loan_recovery_paise": 500000, "advance_recovery_paise": 100000, "uniform_recovery_paise": 30000, "manual_adjustment_paise": 50000,
	}
	for k, v := range want {
		if num(f, k) != v {
			t.Errorf("%s = %d, want %d", k, num(f, k), v)
		}
	}
	if f["status"] != "DRAFT" || f["gratuity_eligible"] != true || f["leave_encashment_days"] != float64(8) {
		t.Fatalf("draft: %v", f)
	}
	// the final month's salary is part of the settlement, on top of the exit items
	salary := num(f, "salary_gross_paise") - num(f, "salary_deductions_paise")
	if f["salary_included"] != true || salary <= 0 || num(f, "total_earnings_paise")-num(f, "salary_gross_paise") != 14819231 ||
		num(f, "total_recoveries_paise")-num(f, "salary_deductions_paise") != 3130000 || num(f, "net_payable_paise") != 11689231+salary {
		t.Fatalf("salary and totals: %v", f)
	}
	p.must("POST", fnf, p.admin, in, 409) // one settlement per employee

	// ---- lifecycle gates ----
	pay := map[string]any{"payment_mode": "NEFT", "payment_reference": "UTR-FNF-1", "paid_on": "2026-12-05"}
	step := func(action string, want int) map[string]any {
		t.Helper()
		var body map[string]any
		if action == "pay" {
			body = pay
		}
		return p.must("POST", fnf+"/"+fid+"/"+action, p.admin, body, want)
	}
	step("pay", 409)
	step("lock", 409) // not processed yet
	p.must("GET", fnf+"/"+fid+"/pdf", p.admin, nil, 404) // no statement before locking
	step("process", 200)
	step("process", 409)
	p.hidden("company B pays", "POST", fnf+"/"+fid+"/pay", bTok, pay)
	p.hidden("company B reads", "GET", fnf+"/"+fid, bTok, nil)
	p.hidden("employee reads", "GET", fnf+"/"+fid, empTok, nil)
	step("lock", 200)
	p.must("PUT", fnf+"/"+fid, p.admin, in, 409) // locked figures do not change
	p.must("DELETE", fnf+"/"+fid, p.admin, nil, 409)
	// a balance that appears after locking must stop the payment
	p.sql(`INSERT INTO inv_salary_recoveries (company_id, employee_id, source_type, source_id, amount_paise, note) VALUES ($1,$2,'SCRAP_RETURN',gen_random_uuid(),10000,'Lost belt')`, p.co, empID)
	step("pay", 409)
	step("reopen", 200)
	r := p.must("PUT", fnf+"/"+fid, p.admin, in, 200)
	if r["status"] != "DRAFT" || num(r, "uniform_recovery_paise") != 40000 || num(r, "net_payable_paise") != 11679231+salary {
		t.Fatalf("recalculation must pick up the new recovery: %v", r)
	}
	step("process", 200)
	step("lock", 200)
	if l := items(t, p.must("GET", fnf+"?status=LOCKED", p.admin, nil, 200), "items"); len(l) != 1 {
		t.Fatalf("status filter: %v", l)
	}
	if u := p.must("GET", fnf+"/"+fid+"/pdf", p.admin, nil, 200); str(u, "url") == "" {
		t.Fatalf("pdf url: %v", u)
	}

	// ---- pay ----
	p.must("POST", fnf+"/"+fid+"/pay", p.admin, map[string]any{"payment_mode": "NEFT", "payment_reference": "X", "paid_on": "2027-01-01"}, 422)
	s := step("pay", 200)
	if s["status"] != "PAID" || s["has_pdf"] != true || s["paid_at"] == nil || s["payment_reference"] != "UTR-FNF-1" || s["paid_on"] != "2026-12-05" {
		t.Fatalf("pay: %v", s)
	}
	if code, body, ct := p.raw("GET", fnf+"/"+fid+"/csv", p.admin); code != 200 || !strings.HasPrefix(ct, "text/csv") || !strings.Contains(body, "05-12-2026") || !strings.Contains(body, "Gratuity") {
		t.Fatalf("csv: %d %s %s", code, ct, body)
	}
	step("pay", 409)
	step("reopen", 409)
	p.must("PUT", fnf+"/"+fid, p.admin, in, 409)
	if _, err := p.env.Owner.Exec(ctx, `UPDATE fnf_settlements SET net_payable_paise = 1 WHERE id=$1`, fid); err == nil {
		t.Fatal("a paid F&F must be immutable at the database level")
	}
	var st, userSt string
	var exit *time.Time
	if err := p.env.Owner.QueryRow(ctx, `SELECT e.status::text, e.exit_date, u.status::text FROM employees e JOIN users u ON u.id=e.user_id WHERE e.id=$1`, empID).Scan(&st, &exit, &userSt); err != nil {
		t.Fatal(err)
	}
	if st != "EXITED" || exit == nil || exit.Format("2006-01-02") != "2026-12-31" || userSt != "DISABLED" {
		t.Fatalf("exit: %s %v %s", st, exit, userSt)
	}
	if c, _ := p.do("GET", "/api/v1/auth/me", empTok, nil); c != 401 {
		t.Fatalf("the exited employee's session must be revoked, got %d", c)
	}
	var loanSt, advSt string
	var open, outstanding int64
	_ = p.env.Owner.QueryRow(ctx, `SELECT status, outstanding_paise FROM employee_loans WHERE employee_id=$1`, empID).Scan(&loanSt, &outstanding)
	_ = p.env.Owner.QueryRow(ctx, `SELECT status FROM program_advances WHERE employee_id=$1`, empID).Scan(&advSt)
	_ = p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM inv_salary_recoveries WHERE employee_id=$1 AND status='PENDING'`, empID).Scan(&open)
	if loanSt != "CLOSED" || outstanding != 0 || advSt != "SETTLED" || open != 0 {
		t.Fatalf("recoveries must close: loan %s/%d advance %s uniform-open %d", loanSt, outstanding, advSt, open)
	}
	var prepaid int
	_ = p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM loan_repayment_schedule WHERE employee_id=$1 AND status='PREPAID' AND paid_paise=emi_paise`, empID).Scan(&prepaid)
	if prepaid != 2 {
		t.Fatalf("both instalments must be closed as prepaid, got %d", prepaid)
	}
	if p.auditCount("fnf.pay") != 1 || p.auditCount("fnf.lock") != 2 {
		t.Fatal("the payment and both locks must be audited")
	}
	// the exited employee is no longer in payroll scope for new enrollments, and cannot be settled twice
	p.must("POST", ins+"/enrollments", p.admin, map[string]any{"policy_id": str(free, "id"), "employee_id": empID}, 409)
	p.must("POST", fnf, p.admin, in, 409)
}

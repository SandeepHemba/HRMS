//go:build integration

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"testing"
	"time"
)

// upload posts a receipt the way the browser does and returns the status code.
func (p *p2) upload(path, tok, filename string, data []byte) (int, map[string]any) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", filename)
	_, _ = fw.Write(data)
	_ = mw.Close()
	req := httptest.NewRequest("POST", path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+tok)
	req.RemoteAddr = "203.0.113.9:4444"
	w := httptest.NewRecorder()
	p.h.ServeHTTP(w, req)
	out := map[string]any{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestFinanceLoansExpensesAndPayroll(t *testing.T) {
	p := newP2(t)
	ctx := context.Background()
	ist := time.FixedZone("IST", 5*3600+1800)
	p.clk.set(time.Date(2026, 12, 5, 10, 0, 0, 0, ist))
	const fa, fm, fe = "/api/v1/admin/finance", "/api/v1/finance", "/api/v1/finance/team"

	desg := p.must("POST", "/api/v1/org/designations", p.admin, map[string]any{"code": "OPR", "name": "Operator", "id_prefix": "OPR"}, 201)
	shift := p.must("POST", "/api/v1/org/shifts", p.admin, map[string]any{"code": "GEN", "name": "General", "start_time": "09:00", "end_time": "18:00"}, 201)
	gID, sID := str(desg, "id"), str(shift, "id")
	sup := p.hire("Sita", "sita@acme.co", "SUPERVISOR", "", sID, gID, "")
	sup2 := p.hire("Omar", "omar@acme.co", "SUPERVISOR", "", sID, gID, "")
	emp := p.hire("Ravi", "ravi@acme.co", "EMPLOYEE", str(sup, "id"), sID, gID, "")
	supTok, sup2Tok, empTok := p.activate(sup), p.activate(sup2), p.activate(emp)
	empID := str(emp, "id")
	other := p.activate(p.hire("Nina", "nina@acme.co", "EMPLOYEE", str(sup2, "id"), sID, gID, ""))

	// ---- access ----
	p.must("GET", fa+"/loans", empTok, nil, 403)
	p.must("GET", fa+"/loans", supTok, nil, 403)
	p.must("GET", fe+"/loans", empTok, nil, 403)
	p.must("GET", fm+"/my-loans", p.admin, nil, 403) // admins do not borrow through this flow

	// ---- loan masters ----
	p.must("POST", fa+"/loan-heads", p.admin, map[string]any{"code": "PL", "name": "Personal loan", "category": "LOAN", "max_amount_paise": 1000, "max_tenure_months": 12}, 201)
	pl := items(t, p.must("GET", fa+"/loan-heads", p.admin, nil, 200), "items")[0]
	p.must("PUT", fa+"/loan-heads/"+str(pl, "id"), p.admin, map[string]any{"name": "Personal loan", "category": "LOAN", "max_amount_paise": 10000000, "max_tenure_months": 12, "annual_interest_rate_bps": 1200, "interest_method": "REDUCING", "min_service_months": 3}, 200)
	p.must("POST", fa+"/loan-heads", p.admin, map[string]any{"code": "PL", "name": "dup", "category": "LOAN", "max_amount_paise": 1, "max_tenure_months": 1}, 409)
	adv := p.must("POST", fa+"/loan-heads", p.admin, map[string]any{"code": "SAL_ADV", "name": "Salary advance", "category": "SALARY_ADVANCE", "max_amount_paise": 2000000, "max_tenure_months": 1}, 201)
	senior := p.must("POST", fa+"/loan-heads", p.admin, map[string]any{"code": "SENIOR", "name": "Senior only", "category": "LOAN", "max_amount_paise": 100, "max_tenure_months": 6, "min_service_months": 36}, 201)
	p.must("POST", fa+"/loan-heads", empTok, map[string]any{"code": "X", "name": "x", "category": "LOAN", "max_amount_paise": 1, "max_tenure_months": 1}, 403)

	// ---- application rules ----
	apply := func(tok, head string, amt int64, n int) (int, map[string]any) {
		return p.do("POST", fm+"/my-loans", tok, map[string]any{"head_id": head, "principal_paise": amt, "tenure_months": n, "reason": "medical"})
	}
	if c, _ := apply(empTok, str(pl, "id"), 20000000, 4); c != 422 {
		t.Fatalf("over the limit must be refused, got %d", c)
	}
	if c, _ := apply(empTok, str(pl, "id"), 1000000, 24); c != 422 {
		t.Fatalf("over the tenure must be refused, got %d", c)
	}
	if c, _ := apply(empTok, str(senior, "id"), 100, 2); c != 422 {
		t.Fatalf("minimum service must be enforced, got %d", c)
	}
	c, loan := apply(empTok, str(pl, "id"), 1000000, 4)
	if c != 201 || loan["status"] != "PENDING_SUPERVISOR" || num(loan, "emi_amount_paise") <= 0 {
		t.Fatalf("apply: %d %v", c, loan)
	}
	lid := str(loan, "id")
	if c, _ := apply(empTok, str(pl, "id"), 1000, 1); c != 409 {
		t.Fatalf("a second open application for the same type must conflict, got %d", c)
	}

	// scope: only the employee's own supervisor sees and decides it
	if l := items(t, p.must("GET", fe+"/loans", sup2Tok, nil, 200), "items"); len(l) != 0 {
		t.Fatalf("another team's supervisor must not see it: %v", l)
	}
	p.must("POST", fe+"/loans/"+lid+"/review", sup2Tok, map[string]any{"approve": true}, 404)
	p.must("GET", fm+"/my-loans/"+lid, other, nil, 404)
	p.must("POST", fa+"/loans/"+lid+"/decide", p.admin, map[string]any{"approve": true}, 409) // supervisor has not reviewed yet
	if l := items(t, p.must("GET", fe+"/loans", supTok, nil, 200), "items"); len(l) != 1 {
		t.Fatalf("supervisor queue: %v", l)
	}
	p.must("POST", fe+"/loans/"+lid+"/review", supTok, map[string]any{"approve": false}, 422) // notes required to reject
	if v := p.must("POST", fe+"/loans/"+lid+"/review", supTok, map[string]any{"approve": true, "notes": "recommended"}, 200); v["status"] != "PENDING_ADMIN" {
		t.Fatalf("review: %v", v)
	}
	p.must("POST", fe+"/loans/"+lid+"/review", supTok, map[string]any{"approve": true}, 409)

	// admin approves a lower amount, then disburses from November 2026
	p.must("POST", fa+"/loans/"+lid+"/decide", p.admin, map[string]any{"approve": true, "principal_paise": 99999999}, 422)
	ap := p.must("POST", fa+"/loans/"+lid+"/decide", p.admin, map[string]any{"approve": true, "principal_paise": 800000, "tenure_months": 4}, 200)
	if ap["status"] != "APPROVED" || num(ap, "principal_paise") != 800000 || num(ap, "requested_paise") != 1000000 {
		t.Fatalf("approve: %v", ap)
	}
	if v := p.must("GET", fa+"/loans/"+lid, p.admin, nil, 200); len(items(t, v, "schedule")) != 0 {
		t.Fatalf("no schedule before disbursement: %v", v)
	}
	d := p.must("POST", fa+"/loans/"+lid+"/disburse", p.admin, map[string]any{"disbursement_date": "2026-10-28", "start_deduction_month": 11, "start_deduction_year": 2026}, 200)
	if d["status"] != "DISBURSED" || num(d, "outstanding_paise") != num(d, "total_payable_paise") || num(d, "total_payable_paise") <= 800000 {
		t.Fatalf("disburse: %v", d)
	}
	p.must("POST", fa+"/loans/"+lid+"/disburse", p.admin, map[string]any{}, 409)
	sch := items(t, p.must("GET", fm+"/my-loans/"+lid, empTok, nil, 200), "schedule")
	if len(sch) != 4 || num(sch[0], "due_month") != 11 || num(sch[3], "due_month") != 2 || num(sch[3], "due_year") != 2027 {
		t.Fatalf("schedule: %v", sch)
	}
	var princ int64
	for _, s := range sch {
		princ += num(s, "principal_component_paise")
	}
	if princ != 800000 {
		t.Fatalf("principal components must add up to the principal, got %d", princ)
	}
	emi1 := num(sch[0], "emi_paise")

	// pause the second instalment: it is repeated after the last one
	p.must("POST", fa+"/loans/"+lid+"/installments/2/skip", p.admin, map[string]any{}, 422)
	sk := p.must("POST", fa+"/loans/"+lid+"/installments/2/skip", p.admin, map[string]any{"reason": "festival month"}, 200)
	if sk["tenure_months"] != float64(5) || len(items(t, sk, "schedule")) != 5 {
		t.Fatalf("skip must extend the tenure: %v", sk)
	}
	p.must("POST", fa+"/loans/"+lid+"/installments/2/skip", p.admin, map[string]any{"reason": "again"}, 409)

	// a one-month salary advance, due in the same run
	c, ad := apply(empTok, str(adv, "id"), 500000, 1)
	if c != 201 {
		t.Fatalf("advance: %d %v", c, ad)
	}
	aid := str(ad, "id")
	p.must("POST", fe+"/loans/"+aid+"/review", supTok, map[string]any{"approve": true}, 200)
	p.must("POST", fa+"/loans/"+aid+"/decide", p.admin, map[string]any{"approve": true}, 200)
	p.must("POST", fa+"/loans/"+aid+"/disburse", p.admin, map[string]any{"start_deduction_month": 11, "start_deduction_year": 2026}, 200)

	// ---- expense masters ----
	p.must("POST", fa+"/expense-heads", p.admin, map[string]any{"code": "KM", "name": "Own vehicle", "expense_type": "TRAVEL_PER_KM"}, 422)
	km := p.must("POST", fa+"/expense-heads", p.admin, map[string]any{"code": "KM", "name": "Own vehicle", "expense_type": "TRAVEL_PER_KM", "rate_per_km_paise": 1200}, 201)
	fix := p.must("POST", fa+"/expense-heads", p.admin, map[string]any{"code": "DA", "name": "Daily allowance", "expense_type": "TRAVEL_FIXED_ALLOWANCE", "fixed_allowance_paise": 50000}, 201)
	food := p.must("POST", fa+"/expense-heads", p.admin, map[string]any{"code": "FOOD", "name": "Meals", "expense_type": "FOOD", "max_limit_paise": 100000, "requires_receipt": true}, 201)
	act := p.must("POST", fa+"/expense-heads", p.admin, map[string]any{"code": "TKT", "name": "Tickets", "expense_type": "TRAVEL_ACTUAL"}, 201)

	// ---- program advance ----
	adr := p.must("POST", fm+"/my-advances", empTok, map[string]any{"program_name": "Field camp", "purpose": "travel and meals", "requested_paise": 500000}, 201)
	pid := str(adr, "id")
	p.must("POST", fa+"/program-advances/"+pid+"/decide", p.admin, map[string]any{"approve": true}, 409) // supervisor first
	p.must("POST", fe+"/program-advances/"+pid+"/review", supTok, map[string]any{"approve": true}, 200)
	p.must("POST", fa+"/program-advances/"+pid+"/decide", p.admin, map[string]any{"approve": true, "approved_paise": 900000}, 422)
	dd := p.must("POST", fa+"/program-advances/"+pid+"/decide", p.admin, map[string]any{"approve": true, "approved_paise": 400000, "payment_ref": "NEFT-1"}, 200)
	if dd["status"] != "DISBURSED" || num(dd, "balance_paise") != 400000 {
		t.Fatalf("advance: %v", dd)
	}

	// ---- claim 1: per-km + fixed + meals, adjusted against the advance ----
	line := func(head map[string]any, extra map[string]any) map[string]any {
		m := map[string]any{"expense_head_id": str(head, "id"), "expense_date": "2026-11-20", "description": "site visit"}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	bad := map[string]any{"title": "Camp", "program_advance_id": pid, "lines": []any{line(food, map[string]any{"amount_paise": 200000})}}
	p.must("POST", fm+"/my-claims", empTok, bad, 422)                                                            // above the limit
	p.must("POST", fm+"/my-claims", empTok, map[string]any{"title": "Camp", "lines": []any{line(km, nil)}}, 422) // distance needed
	body := map[string]any{"title": "Camp travel", "program_advance_id": pid, "lines": []any{
		line(km, map[string]any{"distance_km": 120.5, "amount_paise": 1}), line(fix, nil), line(food, map[string]any{"amount_paise": 30000})}}
	cl := p.must("POST", fm+"/my-claims", empTok, body, 201)
	ls := items(t, cl, "lines")
	if cl["status"] != "DRAFT" || num(cl, "total_claimed_paise") != 224600 || len(ls) != 3 {
		t.Fatalf("claim pricing (120.5 km x 12.00 + 500.00 + 300.00 = 2246.00): %v", cl)
	}
	var foodLine string
	for _, l := range ls {
		switch l["head_code"] {
		case "KM":
			if num(l, "claimed_paise") != 144600 {
				t.Fatalf("per-km line: %v", l)
			}
		case "FOOD":
			foodLine = str(l, "id")
		}
	}
	cid := str(cl, "id")
	p.must("POST", fm+"/my-claims/"+cid+"/submit", empTok, nil, 422) // meals need a receipt
	if c, _ := p.upload(fm+"/my-claims/"+cid+"/lines/"+foodLine+"/receipt", empTok, "bill.exe", []byte("x")); c != 400 {
		t.Fatalf("receipt type must be checked, got %d", c)
	}
	if c, out := p.upload(fm+"/my-claims/"+cid+"/lines/"+foodLine+"/receipt", empTok, "bill.pdf", []byte("%PDF-1.4 receipt")); c != 201 || out["has_receipt"] != true {
		t.Fatalf("upload: %d %v", c, out)
	}
	if c, _ := p.upload(fm+"/my-claims/"+cid+"/lines/"+foodLine+"/receipt", other, "bill.pdf", []byte("%PDF-1.4 receipt")); c != 404 {
		t.Fatalf("someone else's claim must be hidden, got %d", c)
	}
	if sb := p.must("POST", fm+"/my-claims/"+cid+"/submit", empTok, nil, 200); sb["status"] != "PENDING_SUPERVISOR" {
		t.Fatalf("submit: %v", sb)
	}
	p.must("POST", fm+"/my-claims/"+cid+"/submit", empTok, nil, 409)
	p.must("GET", fe+"/receipts/"+foodLine, sup2Tok, nil, 404)
	if r := p.must("GET", fe+"/receipts/"+foodLine, supTok, nil, 200); r["url"] == nil {
		t.Fatalf("supervisor receipt link: %v", r)
	}
	p.must("GET", fm+"/receipts/"+foodLine, other, nil, 404)
	p.must("POST", fa+"/expense-claims/"+cid+"/decide", p.admin, map[string]any{"approve": true}, 409)
	if l := items(t, p.must("GET", fe+"/expense-claims", sup2Tok, nil, 200), "items"); len(l) != 0 {
		t.Fatalf("scope leak: %v", l)
	}
	p.must("POST", fe+"/expense-claims/"+cid+"/review", supTok, map[string]any{"approve": true, "lines": []any{map[string]any{"id": foodLine, "approved_paise": 99999999}}}, 422)
	sv := p.must("POST", fe+"/expense-claims/"+cid+"/review", supTok, map[string]any{"approve": true, "notes": "meals capped", "lines": []any{map[string]any{"id": foodLine, "approved_paise": 20000}}}, 200)
	if sv["status"] != "PENDING_ADMIN" || num(sv, "total_approved_paise") != 214600 {
		t.Fatalf("supervisor approval: %v", sv)
	}
	fin := p.must("POST", fa+"/expense-claims/"+cid+"/decide", p.admin, map[string]any{"approve": true}, 200)
	if fin["status"] != "SETTLED" || num(fin, "advance_adjusted_paise") != 214600 || num(fin, "net_payable_paise") != 0 {
		t.Fatalf("fully covered by the advance: %v", fin)
	}
	a1 := items(t, p.must("GET", fm+"/my-advances", empTok, nil, 200), "items")[0]
	if a1["status"] != "PARTIALLY_ADJUSTED" || num(a1, "balance_paise") != 185400 || num(a1, "adjusted_paise") != 214600 {
		t.Fatalf("advance after claim 1: %v", a1)
	}

	// ---- claim 2: exceeds what is left of the advance, the rest is reimbursed ----
	cl2 := p.must("POST", fm+"/my-claims", empTok, map[string]any{"title": "Return tickets", "program_advance_id": pid, "lines": []any{line(act, map[string]any{"amount_paise": 300000})}}, 201)
	c2 := str(cl2, "id")
	p.must("POST", fm+"/my-claims/"+c2+"/submit", empTok, nil, 200)
	p.must("POST", fe+"/expense-claims/"+c2+"/review", supTok, map[string]any{"approve": true}, 200)
	f2 := p.must("POST", fa+"/expense-claims/"+c2+"/decide", p.admin, map[string]any{"approve": true}, 200)
	if f2["status"] != "APPROVED" || num(f2, "advance_adjusted_paise") != 185400 || num(f2, "net_payable_paise") != 114600 {
		t.Fatalf("claim 2: %v", f2)
	}
	p.must("POST", fa+"/expense-claims/"+c2+"/reimburse", p.admin, map[string]any{}, 422)
	if r := p.must("POST", fa+"/expense-claims/"+c2+"/reimburse", p.admin, map[string]any{"payment_ref": "NEFT-77"}, 200); r["status"] != "REIMBURSED" {
		t.Fatalf("reimburse: %v", r)
	}
	if a2 := items(t, p.must("GET", fm+"/my-advances", empTok, nil, 200), "items")[0]; a2["status"] != "SETTLED" || num(a2, "balance_paise") != 0 {
		t.Fatalf("advance must be settled once used up: %v", a2)
	}
	p.must("POST", fm+"/my-claims", empTok, map[string]any{"title": "late", "program_advance_id": pid, "lines": []any{line(act, map[string]any{"amount_paise": 100})}}, 422) // closed advance
	// a claim that is rejected releases nothing and cannot be reopened
	cl3 := p.must("POST", fm+"/my-claims", empTok, map[string]any{"title": "Doubtful", "lines": []any{line(act, map[string]any{"amount_paise": 5000})}}, 201)
	p.must("POST", fm+"/my-claims/"+str(cl3, "id")+"/submit", empTok, nil, 200)
	p.must("POST", fe+"/expense-claims/"+str(cl3, "id")+"/review", supTok, map[string]any{"approve": false}, 422)
	if r := p.must("POST", fe+"/expense-claims/"+str(cl3, "id")+"/review", supTok, map[string]any{"approve": false, "notes": "no bill"}, 200); r["status"] != "REJECTED" {
		t.Fatalf("reject: %v", r)
	}
	p.must("POST", fa+"/expense-claims/"+str(cl3, "id")+"/decide", p.admin, map[string]any{"approve": true}, 409)

	// ---- an unspent advance is recovered from salary ----
	ad2 := p.must("POST", fm+"/my-advances", empTok, map[string]any{"program_name": "Workshop", "requested_paise": 100000}, 201)
	p.must("POST", fe+"/program-advances/"+str(ad2, "id")+"/review", supTok, map[string]any{"approve": true}, 200)
	p.must("POST", fa+"/program-advances/"+str(ad2, "id")+"/decide", p.admin, map[string]any{"approve": true}, 200)
	p.must("POST", fa+"/program-advances/"+str(ad2, "id")+"/settle", p.admin, map[string]any{"mode": "PAYROLL", "note": "event cancelled"}, 200)
	p.must("POST", fa+"/program-advances/"+str(ad2, "id")+"/settle", p.admin, map[string]any{"mode": "PAYROLL"}, 409)

	// ---- payroll: instalment 1 lands in LOAN_DED; the salary advance and the recovery in ADVANCE_DED ----
	const pb = "/api/v1/admin/payroll"
	p.must("POST", pb+"/employees/"+empID+"/structure", p.admin, map[string]any{"effective_from": "2026-01-05", "components": []any{
		map[string]any{"head_code": "BASIC", "amount_paise": 3000000}, map[string]any{"head_code": "HRA"}, map[string]any{"head_code": "SPL_ALLOW", "amount_paise": 800000}}}, 201)
	if _, err := p.env.Owner.Exec(ctx, `INSERT INTO att_daily (company_id, employee_id, business_date, status, worked_min)
		SELECT $1, $2, d::date, 'PRESENT'::att_day_status, 480 FROM generate_series('2026-11-01'::date, '2026-11-30'::date, '1 day') d`, p.co, empID); err != nil {
		t.Fatal(err)
	}
	want, wantAdvance := emi1, int64(500000+100000)
	run := p.must("POST", pb+"/runs", p.admin, map[string]any{"month": 11, "year": 2026}, 201)
	rid := str(run["run"].(map[string]any), "id")
	it := items(t, p.must("GET", pb+"/runs/"+rid+"?lines=true", p.admin, nil, 200), "items")
	if len(it) != 1 || lineAmt(it[0], "LOAN_DED") != want || lineAmt(it[0], "ADVANCE_DED") != wantAdvance {
		t.Fatalf("LOAN_DED want %d, ADVANCE_DED want %d: %v", want, wantAdvance, it)
	}
	p.must("POST", fa+"/loans/"+lid+"/prepay", p.admin, map[string]any{"amount_paise": 1000}, 409)                  // held by the open run
	p.must("POST", fa+"/loans/"+lid+"/installments/1/skip", p.admin, map[string]any{"reason": "late request"}, 409) // reserved
	p.must("POST", pb+"/runs", p.admin, map[string]any{"month": 11, "year": 2026}, 201)                             // regenerating must not double deduct
	it = items(t, p.must("GET", pb+"/runs/"+rid+"?lines=true", p.admin, nil, 200), "items")
	if lineAmt(it[0], "LOAN_DED") != want || lineAmt(it[0], "ADVANCE_DED") != wantAdvance {
		t.Fatalf("regenerated run changed the deduction: %v", it)
	}
	p.must("POST", pb+"/runs/"+rid+"/process", p.admin, nil, 200)
	p.must("POST", pb+"/runs/"+rid+"/lock", p.admin, nil, 200)

	after := p.must("GET", fm+"/my-loans/"+lid, empTok, nil, 200)
	if num(after, "outstanding_paise") != num(d, "total_payable_paise")-emi1 || after["status"] != "DISBURSED" {
		t.Fatalf("loan after lock: %v", after)
	}
	if sch := items(t, after, "schedule"); sch[0]["status"] != "DEDUCTED" || sch[1]["status"] != "SKIPPED" || sch[2]["status"] != "PENDING" {
		t.Fatalf("schedule after lock: %v", sch)
	}
	if one := p.must("GET", fm+"/my-loans/"+aid, empTok, nil, 200); one["status"] != "CLOSED" || num(one, "outstanding_paise") != 0 {
		t.Fatalf("the one-month advance must close on deduction: %v", one)
	}
	var recStatus string
	if err := p.env.Owner.QueryRow(ctx, `SELECT status FROM finance_recoveries WHERE company_id=$1`, p.co).Scan(&recStatus); err != nil || recStatus != "DEDUCTED" {
		t.Fatalf("recovery after lock: %q %v", recStatus, err)
	}

	// ---- prepayment and foreclosure ----
	out := num(after, "outstanding_paise")
	p.must("POST", fa+"/loans/"+lid+"/prepay", p.admin, map[string]any{"amount_paise": out + 1}, 422)
	pp := p.must("POST", fa+"/loans/"+lid+"/prepay", p.admin, map[string]any{"amount_paise": 10000, "note": "cash"}, 200)
	if num(pp, "outstanding_paise") != out-10000 || pp["status"] != "DISBURSED" {
		t.Fatalf("prepay: %v", pp)
	}
	fc := p.must("POST", fa+"/loans/"+lid+"/prepay", p.admin, map[string]any{"foreclose": true}, 200)
	if fc["status"] != "CLOSED" || num(fc, "outstanding_paise") != 0 {
		t.Fatalf("foreclose: %v", fc)
	}
	for _, s := range items(t, fc, "schedule") {
		if s["status"] != "DEDUCTED" && s["status"] != "PREPAID" && s["status"] != "SKIPPED" {
			t.Fatalf("a closed loan has nothing pending: %v", s)
		}
	}
	p.must("POST", fa+"/loans/"+lid+"/prepay", p.admin, map[string]any{"amount_paise": 1}, 409)

	// ---- the employee payslip carries the deduction; supervisors see their team only ----
	if ps := items(t, p.must("GET", "/api/v1/payroll/my-payslips", empTok, nil, 200), "items"); len(ps) != 1 {
		t.Fatalf("payslip: %v", ps)
	}
	if l := items(t, p.must("GET", fe+"/loans", supTok, nil, 200), "items"); len(l) != 2 {
		t.Fatalf("team loans: %v", l)
	}

	// ---- tenancy and audit ----
	var forced int
	if err := p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM pg_class WHERE relforcerowsecurity AND relname IN
		('loan_advance_heads','employee_loans','loan_repayment_schedule','finance_recoveries','expense_heads','program_advances','expense_claims','expense_claim_lines')`).Scan(&forced); err != nil || forced != 8 {
		t.Fatalf("every finance table must force RLS, got %d (%v)", forced, err)
	}
	for _, a := range []string{"LOAN_APPLIED", "LOAN_SUPERVISOR_REVIEWED", "LOAN_ADMIN_DECIDED", "LOAN_DISBURSED", "LOAN_INSTALLMENT_SKIPPED", "LOAN_PREPAID", "LOAN_FORECLOSED",
		"PROGRAM_ADVANCE_ADMIN_DECIDED", "PROGRAM_ADVANCE_SETTLED", "EXPENSE_CLAIM_CREATED", "EXPENSE_RECEIPT_UPLOADED", "EXPENSE_CLAIM_ADMIN_DECIDED", "EXPENSE_CLAIM_REIMBURSED", "EXPENSE_HEAD_CREATED", "LOAN_HEAD_CREATED"} {
		var n int
		if err := p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE company_id=$1 AND action=$2`, p.co, a).Scan(&n); err != nil || n == 0 {
			t.Errorf("audit row missing for %s (%v)", a, err)
		}
	}
}

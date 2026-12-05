//go:build integration

package e2e

import (
	"context"
	"strings"
	"testing"
	"time"
)

func rowsOf(t *testing.T, tbl map[string]any) [][]string {
	t.Helper()
	var out [][]string
	for _, r := range tbl["rows"].([]any) {
		var row []string
		for _, c := range r.([]any) {
			row = append(row, c.(string))
		}
		out = append(out, row)
	}
	return out
}

func TestInventoryVouchersGSTAndRecoveries(t *testing.T) {
	p := newP2(t)
	ctx := context.Background()
	ist := time.FixedZone("IST", 5*3600+1800)
	p.clk.set(time.Date(2026, 12, 5, 10, 0, 0, 0, ist))
	const base = "/api/v1/admin/inventory"

	var coState string
	if err := p.env.Owner.QueryRow(ctx, `SELECT gst_state_code::text FROM companies WHERE id=$1`, p.co).Scan(&coState); err != nil {
		t.Fatal(err)
	}
	otherState := "29"
	if coState == "29" {
		otherState = "07"
	}

	desg := p.must("POST", "/api/v1/org/designations", p.admin, map[string]any{"code": "OPR", "name": "Operator", "id_prefix": "OPR"}, 201)
	shift := p.must("POST", "/api/v1/org/shifts", p.admin, map[string]any{"code": "GEN", "name": "General", "start_time": "09:00", "end_time": "18:00"}, 201)
	gID, sID := str(desg, "id"), str(shift, "id")
	emp := p.hire("Ravi", "ravi@acme.co", "EMPLOYEE", "", sID, gID, "")
	empTok := p.activate(emp)
	empID := str(emp, "id")

	// ---- access ----
	for _, path := range []string{"/gst-slabs/", "/parties", "/vouchers", "/statements/stock?from_date=2026-12-01&to_date=2026-12-31", "/replacement-requests", "/recoveries"} {
		p.must("GET", base+strings.TrimSuffix(path, "/"), empTok, nil, 403)
	}

	// ---- GST masters, items inherit the group's slab ----
	slab := p.must("POST", base+"/gst-slabs", p.admin, map[string]any{"name": "GST 5%", "hsn_code": "6109", "rate_bps": 500}, 201)
	p.must("POST", base+"/gst-slabs", p.admin, map[string]any{"name": "GST 5%", "rate_bps": 500}, 409)
	p.must("POST", base+"/gst-slabs", p.admin, map[string]any{"name": "bad", "rate_bps": 5000}, 422)
	grp := p.must("POST", base+"/groups", p.admin, map[string]any{"code": "UNI", "name": "Uniforms", "gst_slab_id": str(slab, "id")}, 201)
	store := p.must("POST", base+"/stores", p.admin, map[string]any{"code": "MAIN", "name": "Main store"}, 201)
	sid := str(store, "id")
	shirt := p.must("POST", base+"/items", p.admin, map[string]any{"code": "SHIRT", "name": "Work shirt", "item_type": "UNIFORM", "group_id": str(grp, "id"), "size_applicable": true,
		"sizes": []string{"M", "L"}, "unit_cost_paise": 45000, "reorder_level": 2}, 201)
	cap := p.must("POST", base+"/items", p.admin, map[string]any{"code": "CAP", "name": "Cap", "item_type": "ACCESSORY", "unit_cost_paise": 10000}, 201) // no group: exempt
	shirtID, capID := str(shirt, "id"), str(cap, "id")

	// ---- suppliers: GSTIN fixes the state ----
	p.must("POST", base+"/parties", p.admin, map[string]any{"name": "No state"}, 422)
	p.must("POST", base+"/parties", p.admin, map[string]any{"name": "Bad", "gstin": "27AAPFU0939F1ZV", "state_code": "29"}, 422)
	intra := p.must("POST", base+"/parties", p.admin, map[string]any{"name": "Local Textiles", "state_code": coState}, 201)
	inter := p.must("POST", base+"/parties", p.admin, map[string]any{"name": "Far Mills", "state_code": otherState}, 201)

	pur := func(party, item string, size string, qty int, rate int64) map[string]any {
		return p.must("POST", base+"/vouchers", p.admin, map[string]any{"voucher_type": "PURCHASE", "voucher_date": "2026-12-01", "party_id": party, "store_id": sid, "invoice_number": "S-1",
			"lines": []map[string]any{{"item_id": item, "size": size, "qty": qty, "rate_paise": rate}}}, 201)
	}
	// intra-state: 5% of 333.33 = 16.6665 -> 16.67, split 8.33 + 8.34
	v1 := pur(str(intra, "id"), shirtID, "M", 1, 33333)
	if v1["voucher_number"] != "PUR-00001" || v1["tax_type"] != "INTRA" || num(v1, "taxable_amount_paise") != 33333 || num(v1, "cgst_paise") != 833 || num(v1, "sgst_paise") != 834 || num(v1, "igst_paise") != 0 || num(v1, "total_amount_paise") != 35000 {
		t.Fatalf("intra-state purchase: %v", v1)
	}
	// inter-state: IGST only
	v2 := pur(str(inter, "id"), shirtID, "L", 10, 40000)
	if v2["voucher_number"] != "PUR-00002" || v2["tax_type"] != "INTER" || num(v2, "igst_paise") != 20000 || num(v2, "cgst_paise") != 0 || num(v2, "total_amount_paise") != 420000 {
		t.Fatalf("inter-state purchase: %v", v2)
	}
	// ungrouped item is exempt
	v3 := pur(str(intra, "id"), capID, "", 5, 10000)
	if num(v3, "cgst_paise")+num(v3, "sgst_paise")+num(v3, "igst_paise") != 0 || num(v3, "total_amount_paise") != 50000 {
		t.Fatalf("exempt purchase: %v", v3)
	}
	p.must("POST", base+"/vouchers", p.admin, map[string]any{"voucher_type": "PURCHASE", "party_id": str(intra, "id"), "store_id": sid, "lines": []map[string]any{{"item_id": shirtID, "size": "XL", "qty": 1}}}, 422)
	emptyEmp := p.must("GET", base+"/parties?party_type=EMPLOYEE", p.admin, nil, 200)
	if len(items(t, emptyEmp, "items")) != 0 {
		t.Fatalf("no employee party yet: %v", emptyEmp)
	}
	bal := items(t, p.must("GET", base+"/stock?item_id="+shirtID, p.admin, nil, 200), "items")
	if len(bal) != 2 || num(bal[0], "qty")+num(bal[1], "qty") != 11 {
		t.Fatalf("purchases must add stock: %v", bal)
	}

	// ---- payments and the party ledger ----
	p.must("POST", base+"/vouchers", p.admin, map[string]any{"voucher_type": "PAYMENT", "voucher_date": "2026-12-03", "party_id": str(intra, "id"), "amount_paise": 20000, "payment_mode": "UPI"}, 201)
	p.must("POST", base+"/vouchers", p.admin, map[string]any{"voucher_type": "PAYMENT", "party_id": str(intra, "id")}, 422) // amount required
	led := p.must("GET", base+"/statements/party-ledger?party_id="+str(intra, "id")+"&from_date=2026-12-01&to_date=2026-12-31", p.admin, nil, 200)
	rows := rowsOf(t, items(t, led, "tables")[0])
	// purchases 350.00 + 500.00 credit, payment 200.00 debit -> 650.00 Cr
	if last := rows[len(rows)-1]; last[3] != "200.00" || last[4] != "850.00" || last[5] != "650.00 Cr" {
		t.Fatalf("party ledger closing row: %v", last)
	}
	late := p.must("GET", base+"/statements/party-ledger?party_id="+str(intra, "id")+"&from_date=2026-12-04&to_date=2026-12-31", p.admin, nil, 200)
	if r := rowsOf(t, items(t, late, "tables")[0]); r[0][5] != "650.00 Cr" && r[0][5] != "850.00 Cr" {
		t.Fatalf("opening balance carried forward: %v", r[0])
	} else if r[0][5] != "650.00 Cr" {
		// opening at 2026-12-04 includes both purchases (credit 850) and the payment dated 12-03 (debit 200)
		t.Fatalf("opening balance: %v", r[0])
	}
	p.must("GET", base+"/statements/party-ledger?from_date=2026-12-01&to_date=2026-12-31", p.admin, nil, 422)
	p.must("GET", base+"/statements/party-ledger?party_id="+str(intra, "id")+"&from_date=2026-12-31&to_date=2026-12-01", p.admin, nil, 422)
	pay := p.must("GET", base+"/statements/payments?from_date=2026-12-01&to_date=2026-12-31", p.admin, nil, 200)
	if r := rowsOf(t, items(t, pay, "tables")[0]); len(r) != 2 || r[1][5] != "200.00" {
		t.Fatalf("payments statement: %v", r)
	}

	// ---- GST registers ----
	reg := p.must("GET", base+"/statements/gst-purchase?from_date=2026-12-01&to_date=2026-12-31", p.admin, nil, 200)
	tabs := items(t, reg, "tables")
	if len(tabs) != 2 {
		t.Fatalf("register tables: %v", reg)
	}
	hsn := rowsOf(t, tabs[0])
	tot := hsn[len(hsn)-1]
	// taxable 333.33 + 4000.00 + 500.00; CGST 8.33, SGST 8.34, IGST 200.00; invoice value 350.00+4200.00+500.00
	if tot[2] != "4833.33" || tot[3] != "8.33" || tot[4] != "8.34" || tot[5] != "200.00" || tot[7] != "5050.00" {
		t.Fatalf("HSN register totals: %v", tot)
	}
	if hsn[0][0] != "-" && hsn[0][0] != "6109" {
		t.Fatalf("hsn rows: %v", hsn)
	}
	for _, f := range []string{"csv", "xlsx"} {
		code, body, ct := p.raw("GET", base+"/statements/gst-purchase?from_date=2026-12-01&to_date=2026-12-31&format="+f, p.admin)
		if code != 200 || (f == "csv" && (!strings.Contains(ct, "text/csv") || !strings.Contains(body, "HSN-wise Summary"))) || (f == "xlsx" && !strings.HasPrefix(body, "PK")) {
			t.Fatalf("%s export: %d %s %.40q", f, code, ct, body)
		}
	}
	p.must("GET", base+"/statements/nope?from_date=2026-12-01&to_date=2026-12-31", p.admin, nil, 404)

	// ---- issue to an employee: stock, auto voucher, employee party ----
	p.must("POST", base+"/entitlements", p.admin, map[string]any{"designation_id": gID, "item_id": shirtID, "qty": 2, "cycle_days": 180}, 201)
	al := p.must("POST", base+"/allocations", p.admin, map[string]any{"employee_id": empID, "item_id": shirtID, "store_id": sid, "size": "L", "qty": 2, "issue_date": "2026-12-05"}, 201)
	aid := str(al, "id")
	if v := items(t, p.must("GET", base+"/vouchers?voucher_type=ISSUE", p.admin, nil, 200), "items"); len(v) != 1 || v[0]["voucher_number"] != "ISS-00001" {
		t.Fatalf("issue voucher: %v", v)
	}
	if ps := items(t, p.must("GET", base+"/parties?party_type=EMPLOYEE", p.admin, nil, 200), "items"); len(ps) != 1 {
		t.Fatalf("employee party: %v", ps)
	}

	// ---- chargeable sale to the employee, then a receipt ----
	emp0 := items(t, p.must("GET", base+"/parties?party_type=EMPLOYEE", p.admin, nil, 200), "items")[0]
	sale := p.must("POST", base+"/vouchers", p.admin, map[string]any{"voucher_type": "SALE", "voucher_date": "2026-12-06", "party_id": str(emp0, "id"), "store_id": sid,
		"lines": []map[string]any{{"item_id": shirtID, "size": "L", "qty": 1, "rate_paise": 60000}}}, 201)
	if sale["tax_type"] != "INTRA" || num(sale, "cgst_paise") != 1500 || num(sale, "sgst_paise") != 1500 || num(sale, "total_amount_paise") != 63000 {
		t.Fatalf("sale voucher: %v", sale)
	}
	p.must("POST", base+"/vouchers", p.admin, map[string]any{"voucher_type": "RECEIPT", "voucher_date": "2026-12-07", "party_id": str(emp0, "id"), "amount_paise": 30000, "payment_mode": "CASH", "ref_voucher_id": str(sale, "id")}, 201)
	el := p.must("GET", base+"/statements/party-ledger?party_id="+str(emp0, "id")+"&from_date=2026-12-01&to_date=2026-12-31", p.admin, nil, 200)
	if r := rowsOf(t, items(t, el, "tables")[0]); r[len(r)-1][5] != "330.00 Dr" {
		t.Fatalf("employee ledger: %v", r)
	}
	rec := p.must("GET", base+"/statements/receipts?from_date=2026-12-01&to_date=2026-12-31", p.admin, nil, 200)
	if r := rowsOf(t, items(t, rec, "tables")[0]); len(r) != 2 || r[0][4] != "SALE-00001" {
		t.Fatalf("receipts statement: %v", r)
	}
	sreg := p.must("GET", base+"/statements/gst-sales?from_date=2026-12-01&to_date=2026-12-31", p.admin, nil, 200)
	if r := rowsOf(t, items(t, sreg, "tables")[1]); r[len(r)-1][1] != "600.00" || r[len(r)-1][6] != "630.00" {
		t.Fatalf("sales register: %v", r)
	}

	// ---- stock statement and valuation ----
	ss := p.must("GET", base+"/statements/stock?from_date=2026-12-01&to_date=2026-12-31&store_id="+sid, p.admin, nil, 200)
	srows := rowsOf(t, items(t, ss, "tables")[0])
	var found bool
	for _, r := range srows {
		if r[1] == "SHIRT" && r[3] == "L" { // 10 bought, 2 issued, 1 sold
			found = true
			if r[5] != "10" || r[6] != "3" || r[7] != "7" || r[8] != "400.00" || r[9] != "2800.00" {
				t.Fatalf("shirt L stock row: %v", r)
			}
		}
	}
	if !found {
		t.Fatalf("stock statement: %v", srows)
	}

	// ---- vouchers and ledgers are immutable ----
	for _, tbl := range []string{"inv_vouchers", "inv_voucher_lines", "inv_party_ledger"} {
		if _, err := p.env.Owner.Exec(ctx, `DELETE FROM `+tbl); err == nil {
			t.Errorf("%s must be append-only", tbl)
		}
	}

	// ---- confirm receipt, replacement requests ----
	p.must("POST", "/api/v1/inventory/my-allocations/"+aid+"/confirm", p.admin, nil, 403)
	c := p.must("POST", "/api/v1/inventory/my-allocations/"+aid+"/confirm", empTok, nil, 200)
	if c["status"] != "ISSUED" || c["confirmed_at"] == nil {
		t.Fatalf("confirm: %v", c)
	}
	var confirmed bool
	if err := p.env.Owner.QueryRow(ctx, `SELECT confirmed_at IS NOT NULL FROM inv_allocations WHERE id=$1`, aid).Scan(&confirmed); err != nil || !confirmed {
		t.Fatalf("confirmed_at not set: %v", err)
	}
	p.must("POST", "/api/v1/inventory/my-allocations/"+uuidZero+"/confirm", empTok, nil, 404)
	reqBody := map[string]any{"allocation_id": aid, "qty": 1, "reason": "DAMAGED", "requested_size": "XL"}
	p.must("POST", "/api/v1/inventory/my-replacement-requests", empTok, reqBody, 422) // size not offered
	reqBody["requested_size"] = "M"
	r1 := p.must("POST", "/api/v1/inventory/my-replacement-requests", empTok, reqBody, 201)
	if r1["status"] != "PENDING" || r1["is_chargeable"] != true {
		t.Fatalf("request: %v", r1)
	}
	p.must("POST", "/api/v1/inventory/my-replacement-requests", empTok, reqBody, 409) // already open
	p.must("POST", base+"/replacement-requests/"+str(r1, "id")+"/reject", p.admin, map[string]any{}, 422)
	rej := p.must("POST", base+"/replacement-requests/"+str(r1, "id")+"/reject", p.admin, map[string]any{"review_notes": "inspect first"}, 200)
	if rej["status"] != "REJECTED" {
		t.Fatalf("reject: %v", rej)
	}
	p.must("POST", base+"/replacement-requests/"+str(r1, "id")+"/approve", p.admin, map[string]any{}, 409) // decided already
	r2 := p.must("POST", "/api/v1/inventory/my-replacement-requests", empTok, reqBody, 201)
	p.must("POST", base+"/replacement-requests/"+str(r2, "id")+"/approve", p.admin, map[string]any{"issue_replacement": true}, 422) // store needed
	ap := p.must("POST", base+"/replacement-requests/"+str(r2, "id")+"/approve", p.admin, map[string]any{"issue_replacement": true, "store_id": sid, "review_notes": "damaged on shift"}, 200)
	if ap["status"] != "FULFILLED" || num(ap, "charge_amount_paise") != 45000 || ap["is_chargeable"] != true {
		t.Fatalf("approve: %v", ap)
	}
	if mine := items(t, p.must("GET", "/api/v1/inventory/my-replacement-requests", empTok, nil, 200), "items"); len(mine) != 2 {
		t.Fatalf("my requests: %v", mine)
	}

	// ---- recoveries: from the request, and from a chargeable scrap return ----
	recs := items(t, p.must("GET", base+"/recoveries?status=PENDING", p.admin, nil, 200), "items")
	if len(recs) != 1 || recs[0]["source_type"] != "CHARGEABLE_REPLACEMENT" || num(recs[0], "amount_paise") != 45000 {
		t.Fatalf("recoveries after approval: %v", recs)
	}
	p.must("POST", base+"/allocations/"+aid+"/return", p.admin, map[string]any{"qty": 1, "action": "SCRAP", "chargeable": true, "amount_paise": 15000, "note": "torn"}, 200)
	recs = items(t, p.must("GET", base+"/recoveries?status=PENDING", p.admin, nil, 200), "items")
	if len(recs) != 2 {
		t.Fatalf("scrap recovery: %v", recs)
	}
	if mine := items(t, p.must("GET", "/api/v1/inventory/my-recoveries", empTok, nil, 200), "items"); len(mine) != 2 {
		t.Fatalf("my recoveries: %v", mine)
	}

	// ---- payroll pulls the recoveries into UNIFORM_DED ----
	const pb = "/api/v1/admin/payroll"
	p.must("POST", pb+"/employees/"+empID+"/structure", p.admin, map[string]any{"effective_from": "2026-01-05", "components": []any{
		map[string]any{"head_code": "BASIC", "amount_paise": 3000000}, map[string]any{"head_code": "HRA"}, map[string]any{"head_code": "SPL_ALLOW", "amount_paise": 800000}}}, 201)
	if _, err := p.env.Owner.Exec(ctx, `INSERT INTO att_daily (company_id, employee_id, business_date, status, worked_min)
		SELECT $1, $2, d::date, 'PRESENT'::att_day_status, 480 FROM generate_series('2026-11-01'::date, '2026-11-30'::date, '1 day') d`, p.co, empID); err != nil {
		t.Fatal(err)
	}
	run := p.must("POST", pb+"/runs", p.admin, map[string]any{"month": 11, "year": 2026}, 201)
	rid := str(run["run"].(map[string]any), "id")
	it := items(t, p.must("GET", pb+"/runs/"+rid+"?lines=true", p.admin, nil, 200), "items")
	if len(it) != 1 || lineAmt(it[0], "UNIFORM_DED") != 60000 { // 450.00 + 150.00
		t.Fatalf("UNIFORM_DED line: %v", it)
	}
	var reserved int64
	if err := p.env.Owner.QueryRow(ctx, `SELECT COALESCE(SUM(reserved_paise),0) FROM inv_salary_recoveries WHERE payroll_run_id=$1`, rid).Scan(&reserved); err != nil || reserved != 60000 {
		t.Fatalf("recoveries must be reserved by the draft: %d %v", reserved, err)
	}
	p.must("POST", base+"/recoveries/"+str(recs[0], "id")+"/waive", p.admin, map[string]any{"reason": "x"}, 409) // in an open run
	p.must("POST", pb+"/runs", p.admin, map[string]any{"month": 11, "year": 2026}, 201)                          // regenerate keeps one deduction
	it = items(t, p.must("GET", pb+"/runs/"+rid+"?lines=true", p.admin, nil, 200), "items")
	if lineAmt(it[0], "UNIFORM_DED") != 60000 {
		t.Fatalf("regenerated run double counts or loses the deduction: %v", it)
	}
	p.must("POST", pb+"/runs/"+rid+"/process", p.admin, nil, 200)
	p.must("POST", pb+"/runs/"+rid+"/lock", p.admin, nil, 200)
	var pending, deducted int
	if err := p.env.Owner.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status='PENDING'), count(*) FILTER (WHERE status='DEDUCTED') FROM inv_salary_recoveries WHERE company_id=$1`, p.co).Scan(&pending, &deducted); err != nil || pending != 0 || deducted != 2 {
		t.Fatalf("locking the run must mark the recoveries deducted: pending=%d deducted=%d %v", pending, deducted, err)
	}
	if mine := items(t, p.must("GET", "/api/v1/payroll/my-payslips", empTok, nil, 200), "items"); len(mine) != 1 {
		t.Fatalf("payslip: %v", mine)
	}
}

const uuidZero = "00000000-0000-0000-0000-000000000000"

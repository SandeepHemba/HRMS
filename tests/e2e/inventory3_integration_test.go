//go:build integration

package e2e

import (
	"context"
	"testing"
	"time"
)

func TestInventoryExchangeDamageLossFeedPayroll(t *testing.T) {
	p := newP2(t)
	ctx := context.Background()
	ist := time.FixedZone("IST", 5*3600+1800)
	p.clk.set(time.Date(2026, 12, 5, 10, 0, 0, 0, ist))
	const base = "/api/v1/admin/inventory"

	desg := p.must("POST", "/api/v1/org/designations", p.admin, map[string]any{"code": "OPR", "name": "Operator", "id_prefix": "OPR"}, 201)
	shift := p.must("POST", "/api/v1/org/shifts", p.admin, map[string]any{"code": "GEN", "name": "General", "start_time": "09:00", "end_time": "18:00"}, 201)
	emp := p.hire("Ravi", "ravi@acme.co", "EMPLOYEE", "", str(shift, "id"), str(desg, "id"), "")
	empTok := p.activate(emp)
	empID := str(emp, "id")

	store := p.must("POST", base+"/stores", p.admin, map[string]any{"code": "MAIN", "name": "Main store"}, 201)
	sid := str(store, "id")
	shirt := p.must("POST", base+"/items", p.admin, map[string]any{"code": "SHIRT", "name": "Work shirt", "item_type": "UNIFORM", "size_applicable": true,
		"sizes": []string{"M", "L"}, "unit_cost_paise": 45000}, 201)
	shirtID := str(shirt, "id")
	var st string
	if err := p.env.Owner.QueryRow(ctx, `SELECT gst_state_code::text FROM companies WHERE id=$1`, p.co).Scan(&st); err != nil {
		t.Fatal(err)
	}
	sup := p.must("POST", base+"/parties", p.admin, map[string]any{"name": "Home Mills", "state_code": st}, 201)
	for size, qty := range map[string]int{"L": 10, "M": 5} {
		p.must("POST", base+"/vouchers", p.admin, map[string]any{"voucher_type": "PURCHASE", "party_id": str(sup, "id"), "store_id": sid,
			"lines": []map[string]any{{"item_id": shirtID, "size": size, "qty": qty, "rate_paise": 40000}}}, 201)
	}
	al := p.must("POST", base+"/allocations", p.admin, map[string]any{"employee_id": empID, "item_id": shirtID, "store_id": sid, "size": "L", "qty": 3, "issue_date": "2026-12-05"}, 201)
	aid := str(al, "id")

	stock := func() map[string]int64 {
		out := map[string]int64{}
		for _, r := range items(t, p.must("GET", base+"/stock?item_id="+shirtID, p.admin, nil, 200), "items") {
			out[str(r, "size")] = num(r, "qty")
		}
		return out
	}
	if s := stock(); s["L"] != 7 || s["M"] != 5 {
		t.Fatalf("stock after issue: %v", s)
	}

	// access and validation
	p.must("POST", base+"/allocations/"+aid+"/exchange", empTok, map[string]any{"new_size": "M", "return_condition": "RESTOCK"}, 403)
	p.must("POST", base+"/allocations/"+aid+"/exchange", p.admin, map[string]any{"qty": 1, "new_size": "L", "return_condition": "RESTOCK"}, 422) // same size
	p.must("POST", base+"/allocations/"+aid+"/exchange", p.admin, map[string]any{"qty": 1, "new_size": "XL", "return_condition": "RESTOCK"}, 422)
	p.must("POST", base+"/allocations/"+aid+"/exchange", p.admin, map[string]any{"qty": 9, "new_size": "M", "return_condition": "RESTOCK"}, 422)

	// exchange 1: restocked, no charge. L comes back, M goes out
	ex := p.must("POST", base+"/allocations/"+aid+"/exchange", p.admin, map[string]any{"qty": 1, "new_size": "M", "return_condition": "RESTOCK"}, 201)
	if ex["size"] != "M" || num(ex, "qty") != 1 {
		t.Fatalf("exchange allocation: %v", ex)
	}
	if s := stock(); s["L"] != 8 || s["M"] != 4 {
		t.Fatalf("stock after restocked exchange: %v", s)
	}
	// exchange 2: returned unit scrapped and chargeable
	p.must("POST", base+"/allocations/"+aid+"/exchange", p.admin, map[string]any{"qty": 1, "new_size": "M", "return_condition": "SCRAP", "chargeable": true, "note": "stained"}, 201)
	if s := stock(); s["L"] != 8 || s["M"] != 3 {
		t.Fatalf("stock after scrapped exchange: %v", s)
	}
	if v := items(t, p.must("GET", base+"/vouchers?voucher_type=EXCHANGE", p.admin, nil, 200), "items"); len(v) != 2 || v[1]["voucher_number"] != "EXC-00001" && v[0]["voucher_number"] != "EXC-00001" {
		t.Fatalf("exchange vouchers: %v", v)
	}

	// damage/loss on what is still out (1 unit), chargeable with an override
	p.must("POST", base+"/allocations/"+aid+"/damage-loss", p.admin, map[string]any{"kind": "BROKEN"}, 422)
	dl := p.must("POST", base+"/allocations/"+aid+"/damage-loss", p.admin, map[string]any{"kind": "LOST", "chargeable": true, "amount_paise": 20000, "note": "lost on site"}, 200)
	if dl["status"] != "RETURNED" || num(dl, "returned_qty") != 3 {
		t.Fatalf("damage-loss allocation: %v", dl)
	}
	p.must("POST", base+"/allocations/"+aid+"/damage-loss", p.admin, map[string]any{"kind": "LOST"}, 422) // nothing left
	if v := items(t, p.must("GET", base+"/vouchers?voucher_type=DAMAGE_LOSS", p.admin, nil, 200), "items"); len(v) != 1 {
		t.Fatalf("damage-loss voucher: %v", v)
	}

	// store write-off needs a reason and enough stock, and moves stock with a DAMAGE ledger entry
	p.must("POST", base+"/stock/write-offs", p.admin, map[string]any{"store_id": sid, "item_id": shirtID, "size": "L", "qty": 2}, 422)
	p.must("POST", base+"/stock/write-offs", p.admin, map[string]any{"store_id": sid, "item_id": shirtID, "size": "L", "qty": 99, "reason": "moth"}, 409)
	wo := p.must("POST", base+"/stock/write-offs", p.admin, map[string]any{"store_id": sid, "item_id": shirtID, "size": "L", "qty": 2, "reason": "moth damage"}, 201)
	if wo["voucher_type"] != "DAMAGE_LOSS" {
		t.Fatalf("write-off: %v", wo)
	}
	if s := stock(); s["L"] != 6 {
		t.Fatalf("stock after write-off: %v", s)
	}
	var dmg int
	if err := p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM inv_stock_ledger WHERE company_id=$1 AND txn_type='DAMAGE' AND qty=-2`, p.co).Scan(&dmg); err != nil || dmg != 1 {
		t.Fatalf("DAMAGE ledger row: %d %v", dmg, err)
	}

	// recoveries: exchange scrap 450.00 + loss 200.00
	recs := items(t, p.must("GET", base+"/recoveries?status=PENDING", p.admin, nil, 200), "items")
	if len(recs) != 2 {
		t.Fatalf("recoveries: %v", recs)
	}
	kinds := map[string]int64{}
	for _, r := range recs {
		kinds[str(r, "source_type")] = num(r, "amount_paise")
	}
	if kinds["EXCHANGE"] != 45000 || kinds["DAMAGE_LOSS"] != 20000 {
		t.Fatalf("recovery sources: %v", kinds)
	}

	// payroll deducts them into UNIFORM_DED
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
	if len(it) != 1 || lineAmt(it[0], "UNIFORM_DED") != 65000 {
		t.Fatalf("UNIFORM_DED line: %v", it)
	}
	p.must("POST", pb+"/runs/"+rid+"/process", p.admin, nil, 200)
	p.must("POST", pb+"/runs/"+rid+"/lock", p.admin, nil, 200)
	var deducted int
	if err := p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM inv_salary_recoveries WHERE company_id=$1 AND status='DEDUCTED'`, p.co).Scan(&deducted); err != nil || deducted != 2 {
		t.Fatalf("recoveries not deducted: %d %v", deducted, err)
	}
	var audits int
	if err := p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE company_id=$1 AND action IN ('inventory.allocation.exchange','inventory.allocation.damage_loss','inventory.stock.write_off')`, p.co).Scan(&audits); err != nil || audits != 4 {
		t.Fatalf("audit rows: %d %v", audits, err)
	}
}

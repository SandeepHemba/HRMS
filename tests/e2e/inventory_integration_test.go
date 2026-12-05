//go:build integration

package e2e

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
)

func TestInventoryEndToEnd(t *testing.T) {
	p := newP2(t)
	ctx := context.Background()
	ist := time.FixedZone("IST", 5*3600+1800)
	p.clk.set(time.Date(2026, 12, 5, 10, 0, 0, 0, ist))

	desg := p.must("POST", "/api/v1/org/designations", p.admin, map[string]any{"code": "OPR", "name": "Operator", "id_prefix": "OPR"}, 201)
	shift := p.must("POST", "/api/v1/org/shifts", p.admin, map[string]any{"code": "GEN", "name": "General", "start_time": "09:00", "end_time": "18:00"}, 201)
	gID, sID := str(desg, "id"), str(shift, "id")
	sup := p.hire("Sita", "sita@acme.co", "SUPERVISOR", "", sID, gID, "")
	emp := p.hire("Ravi", "ravi@acme.co", "EMPLOYEE", str(sup, "id"), sID, gID, "")
	supTok, empTok := p.activate(sup), p.activate(emp)
	const base = "/api/v1/admin/inventory"

	// ---- access control ----
	for _, path := range []string{"/groups", "/items", "/stores", "/stock", "/stock/ledger", "/entitlements", "/allocations"} {
		p.must("GET", base+path, empTok, nil, 403)
		p.must("GET", base+path, supTok, nil, 403)
		p.must("GET", base+path, "", nil, 401)
	}
	p.must("GET", "/api/v1/inventory/my-allocations", p.admin, nil, 403)

	// ---- masters ----
	grp := p.must("POST", base+"/groups", p.admin, map[string]any{"code": "UNI", "name": "Uniforms"}, 201)
	p.must("POST", base+"/groups", p.admin, map[string]any{"code": "UNI", "name": "dup"}, 409)
	p.must("POST", base+"/groups", p.admin, map[string]any{"code": "bad code", "name": "x"}, 400)
	store := p.must("POST", base+"/stores", p.admin, map[string]any{"code": "MAIN", "name": "Main store"}, 201)
	sid := str(store, "id")
	shirt := p.must("POST", base+"/items", p.admin, map[string]any{"code": "SHIRT", "name": "Work shirt", "item_type": "UNIFORM", "group_id": str(grp, "id"),
		"size_applicable": true, "sizes": []string{"s", "m", "L", "M"}, "unit_cost_paise": 45000, "reorder_level": 5}, 201)
	if sz, _ := shirt["sizes"].([]any); len(sz) != 3 {
		t.Fatalf("sizes should be upper-cased and de-duplicated: %v", shirt["sizes"])
	}
	p.must("POST", base+"/items", p.admin, map[string]any{"code": "BAD", "name": "x", "item_type": "UNIFORM", "size_applicable": false, "sizes": []string{"M"}}, 422)
	p.must("POST", base+"/items", p.admin, map[string]any{"code": "BAD2", "name": "x", "item_type": "UNIFORM", "size_applicable": true}, 422)
	cap := p.must("POST", base+"/items", p.admin, map[string]any{"code": "CAP", "name": "Cap", "item_type": "ACCESSORY"}, 201)
	shirtID, capID := str(shirt, "id"), str(cap, "id")

	// ---- stock: receipts, validation, never negative ----
	rc := func(item, size string, qty int) map[string]any {
		return map[string]any{"store_id": sid, "item_id": item, "size": size, "qty": qty, "unit_cost_paise": 45000, "supplier": "Acme Textiles", "invoice_no": "INV-1"}
	}
	p.must("POST", base+"/stock/receipts", p.admin, rc(shirtID, "", 10), 422)   // size required
	p.must("POST", base+"/stock/receipts", p.admin, rc(shirtID, "XL", 10), 422) // not in the item's sizes
	p.must("POST", base+"/stock/receipts", p.admin, rc(capID, "M", 10), 422)    // item has no sizes
	p.must("POST", base+"/stock/receipts", p.admin, rc(shirtID, "M", 0), 422)   // qty
	p.must("POST", base+"/stock/receipts", p.admin, rc(shirtID, "m", 10), 201)
	p.must("POST", base+"/stock/receipts", p.admin, rc(capID, "", 20), 201)
	p.must("POST", base+"/stock/adjustments", p.admin, map[string]any{"store_id": sid, "item_id": shirtID, "size": "M", "qty": -50, "reason": "stock count"}, 409)
	p.must("POST", base+"/stock/adjustments", p.admin, map[string]any{"store_id": sid, "item_id": shirtID, "size": "M", "qty": -1}, 422)
	p.must("POST", base+"/stock/adjustments", p.admin, map[string]any{"store_id": sid, "item_id": shirtID, "size": "M", "qty": -2, "reason": "damaged in store"}, 201)
	bal := items(t, p.must("GET", base+"/stock?item_id="+shirtID, p.admin, nil, 200), "items")
	if len(bal) != 1 || num(bal[0], "qty") != 8 || bal[0]["low"] != false {
		t.Fatalf("shirt balance: %v", bal)
	}

	// ---- entitlements and issue ----
	p.must("POST", base+"/entitlements", p.admin, map[string]any{"designation_id": gID, "item_id": shirtID, "qty": 2, "cycle_days": 180}, 201)
	p.must("POST", base+"/entitlements", p.admin, map[string]any{"designation_id": gID, "item_id": shirtID, "qty": 3, "cycle_days": 180}, 201) // upsert
	ents := items(t, p.must("GET", base+"/entitlements", p.admin, nil, 200), "items")
	if len(ents) != 1 || num(ents[0], "qty") != 3 {
		t.Fatalf("entitlement upsert: %v", ents)
	}
	issue := map[string]any{"employee_id": str(emp, "id"), "item_id": shirtID, "store_id": sid, "size": "M", "qty": 3, "issue_date": "2026-12-05"}
	a := p.must("POST", base+"/allocations", p.admin, issue, 201)
	if a["next_replacement_date"] != "2027-06-03" || num(a, "qty") != 3 || a["status"] != "ISSUED" {
		t.Fatalf("allocation: %v", a)
	}
	bal = items(t, p.must("GET", base+"/stock?item_id="+shirtID, p.admin, nil, 200), "items")
	if num(bal[0], "qty") != 5 || bal[0]["low"] != true { // 5 left, reorder level 5
		t.Fatalf("balance after issue / low flag: %v", bal)
	}
	issue["qty"] = 6
	p.must("POST", base+"/allocations", p.admin, issue, 409) // only 5 left
	issue["qty"], issue["size"] = 1, ""
	p.must("POST", base+"/allocations", p.admin, issue, 422)
	p.must("POST", base+"/allocations", p.admin, map[string]any{"employee_id": uuid.NewString(), "item_id": capID, "store_id": sid, "qty": 1}, 404)

	// ---- returns ----
	aid := str(a, "id")
	p.must("POST", base+"/allocations/"+aid+"/return", p.admin, map[string]any{"qty": 9, "action": "RESTOCK"}, 422)
	r := p.must("POST", base+"/allocations/"+aid+"/return", p.admin, map[string]any{"qty": 1, "action": "RESTOCK"}, 200)
	if num(r, "returned_qty") != 1 || r["status"] != "ISSUED" {
		t.Fatalf("partial return: %v", r)
	}
	r = p.must("POST", base+"/allocations/"+aid+"/return", p.admin, map[string]any{"action": "SCRAP", "note": "worn out"}, 200)
	if num(r, "returned_qty") != 3 || r["status"] != "RETURNED" {
		t.Fatalf("full return: %v", r)
	}
	bal = items(t, p.must("GET", base+"/stock?item_id="+shirtID, p.admin, nil, 200), "items")
	if num(bal[0], "qty") != 6 { // 8 - 3 issued + 1 restocked; 2 scrapped never re-enter stock
		t.Fatalf("balance after returns: %v", bal)
	}
	led := items(t, p.must("GET", base+"/stock/ledger?item_id="+shirtID, p.admin, nil, 200), "items")
	var sum int64
	for _, l := range led {
		sum += num(l, "qty")
	}
	if len(led) != 4 || sum != 6 { // receipt +10, adjustment -2, issue -3, return +1; the scrap never touches stock
		t.Fatalf("ledger must reconcile with balance: %d rows, sum %d", len(led), sum)
	}

	// ---- ledger is append-only ----
	if _, err := p.env.Owner.Exec(ctx, `UPDATE inv_stock_ledger SET qty = 99`); err == nil {
		t.Error("ledger rows must not be updatable")
	}
	if _, err := p.env.Owner.Exec(ctx, `DELETE FROM inv_stock_ledger`); err == nil {
		t.Error("ledger rows must not be deletable")
	}

	// ---- sizes and self service ----
	p.must("PUT", base+"/employees/"+str(emp, "id")+"/sizes", empTok, map[string]any{"sizes": []map[string]any{{"size_key": "SHIRT", "size": "m"}}}, 403)
	p.must("PUT", base+"/employees/"+str(emp, "id")+"/sizes", p.admin, map[string]any{"sizes": []map[string]any{{"size_key": "SHIRT", "size": "m"}, {"size_key": "SHOE", "size": "9"}}}, 200)
	p.must("PUT", "/api/v1/inventory/my-sizes", empTok, map[string]any{"sizes": []map[string]any{{"size_key": "SHIRT", "size": "L"}}}, 200)
	sz := items(t, p.must("GET", "/api/v1/inventory/my-sizes", empTok, nil, 200), "items")
	if len(sz) != 2 || sz[0]["size"] != "L" {
		t.Fatalf("my sizes: %v", sz)
	}
	mine := items(t, p.must("GET", "/api/v1/inventory/my-allocations", empTok, nil, 200), "items")
	if len(mine) != 1 || mine[0]["status"] != "RETURNED" {
		t.Fatalf("my allocations: %v", mine)
	}
	if other := items(t, p.must("GET", "/api/v1/inventory/my-allocations", supTok, nil, 200), "items"); len(other) != 0 {
		t.Fatalf("a supervisor must not see another employee's allocations: %v", other)
	}

	// ---- audit ----
	for action, min := range map[string]int{"inventory.item.create": 2, "inventory.stock.receive": 2, "inventory.allocation.issue": 1, "inventory.allocation.return": 2} {
		var n int
		if err := p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE company_id=$1 AND action=$2`, p.co, action).Scan(&n); err != nil || n < min {
			t.Errorf("audit %s: %d (<%d) %v", action, n, min, err)
		}
	}

	// ---- RLS ----
	other := uuid.New()
	for _, tbl := range []string{"inv_item_groups", "inv_items", "inv_stores", "inv_stock_balance", "inv_stock_ledger", "inv_entitlements", "inv_employee_sizes", "inv_allocations"} {
		var foreign int
		err := p.env.App.WithTenantTx(ctx, tenantFor(other), func(ctx context.Context, tx pgx.Tx, _ *db.Queries) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM `+tbl).Scan(&foreign)
		})
		if err != nil || foreign != 0 {
			t.Errorf("RLS leak on %s: %d rows visible to another tenant (%v)", tbl, foreign, err)
		}
	}
	if err := p.env.App.WithTenantTx(ctx, tenantFor(other), func(ctx context.Context, tx pgx.Tx, _ *db.Queries) error {
		_, err := tx.Exec(ctx, `INSERT INTO inv_item_groups (company_id, code, name) VALUES ($1,'X','x')`, p.co)
		return err
	}); err == nil {
		t.Error("a tenant must not be able to insert rows for another company")
	}
}

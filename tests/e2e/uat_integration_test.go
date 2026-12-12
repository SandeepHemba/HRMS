//go:build integration

package e2e

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestUATFindings drives the fixes of the UAT round through the real gateway, services and database:
// joining-date editing, leave notifications and attribution, manual payslip lines, run state and tenancy.
func TestUATFindings(t *testing.T) {
	p := newP2(t)
	ctx := context.Background()
	ist := time.FixedZone("IST", 5*3600+1800)
	p.clk.set(time.Date(2026, 12, 5, 10, 0, 0, 0, ist))
	const base = "/api/v1/admin/payroll"

	desg := p.must("POST", "/api/v1/org/designations", p.admin, map[string]any{"code": "ENG", "name": "Engineer", "id_prefix": "ENG"}, 201)
	shift := p.must("POST", "/api/v1/org/shifts", p.admin, map[string]any{"code": "GEN", "name": "General", "start_time": "09:00", "end_time": "18:00"}, 201)
	gID, sID := str(desg, "id"), str(shift, "id")
	sup := p.hire("Sita", "sita@acme.co", "SUPERVISOR", "", sID, gID, "")
	emp := p.hire("Ravi", "ravi@acme.co", "EMPLOYEE", str(sup, "id"), sID, gID, "")
	supTok, empTok := p.activate(sup), p.activate(emp)
	empID := str(emp, "id")

	// ---- D-03: the joining date changes only while nothing depends on it --------------------
	get := func() map[string]any { return p.must("GET", "/api/v1/employees/"+empID, p.admin, nil, 200) }
	update := func(doj string, want int) map[string]any {
		cur := get()
		return p.must("PUT", "/api/v1/employees/"+empID, p.admin, map[string]any{"first_name": "Ravi", "last_name": "Test", "email": "ravi@acme.co",
			"designation_id": gID, "shift_id": sID, "supervisor_id": cur["supervisor_id"], "doj": doj}, want)
	}
	if get()["doj_locked"] != false {
		t.Fatalf("a new employee has nothing locking the joining date: %v", get())
	}
	update("2026-01-12", 200)
	if got := str(get(), "doj"); got != "2026-01-12" {
		t.Fatalf("joining date must persist, got %s", got)
	}

	// ---- F-03/07/09: leave notifications and who acted ---------------------------------------
	box := func(tok string) (int64, []map[string]any) {
		m := p.must("GET", "/api/v1/notifications", tok, nil, 200)
		return num(m, "unread"), items(t, m, "items")
	}
	types := items(t, p.must("GET", "/api/v1/leave/types", empTok, nil, 200), "items")
	if len(types) == 0 {
		lt := p.must("POST", "/api/v1/leave/types", p.admin, map[string]any{"code": "LWP", "name": "Leave Without Pay", "paid": false, "tracked": false, "accrual": "NONE"}, 201)
		types = []map[string]any{lt}
	}
	lwp := ""
	for _, x := range types {
		if x["tracked"] == false {
			lwp = str(x, "id")
		}
	}
	if lwp == "" {
		lwp = str(p.must("POST", "/api/v1/leave/types", p.admin, map[string]any{"code": "UNP", "name": "Unpaid", "paid": false, "tracked": false, "accrual": "NONE"}, 201), "id")
	}
	app := p.must("POST", "/api/v1/leave/applications", empTok, map[string]any{"leave_type_id": lwp, "from_date": "2026-12-14", "reason": "family function"}, 201)
	if n, l := box(supTok); n != 1 || l[0]["kind"] != "LEAVE_APPLIED" || l[0]["link"] != "/supervisor/approvals" {
		t.Fatalf("supervisor inbox: %d %v", n, l)
	}
	if n, _ := box(empTok); n != 0 {
		t.Fatalf("nobody is notified of their own action: %d", n)
	}
	p.must("POST", "/api/v1/leave/applications/"+str(app, "id")+"/approve", supTok, map[string]any{"remarks": "enjoy"}, 200)
	if n, l := box(empTok); n != 1 || l[0]["kind"] != "LEAVE_APPROVED" {
		t.Fatalf("employee inbox after approval: %d %v", n, l)
	}
	p.must("POST", "/api/v1/notifications/read", empTok, nil, 204)
	if n, _ := box(empTok); n != 0 {
		t.Fatalf("mark all read: %d", n)
	}
	p.must("POST", "/api/v1/leave/applications/"+str(app, "id")+"/cancel", p.admin, map[string]any{"reason": "office event"}, 200)
	if n, l := box(empTok); n != 1 || l[0]["kind"] != "LEAVE_CANCELLED" {
		t.Fatalf("employee inbox after cancellation: %d %v", n, l)
	}
	mine := items(t, p.must("GET", "/api/v1/leave/applications?mine=true", empTok, nil, 200), "items")
	if len(mine) != 1 || mine[0]["applied_by"] != "Ravi Test" || str(mine[0], "decided_by") == "" || mine[0]["status"] != "CANCELLED" {
		t.Fatalf("attribution: %v", mine)
	}
	update("2026-01-05", 422) // leave history now depends on the joining date
	if get()["doj_locked"] != true {
		t.Fatalf("joining date must report locked")
	}

	// ---- salary revision keeps the amounts typed --------------------------------------------
	structure := func(from string, basic, spl int64, want int) map[string]any {
		return p.must("POST", base+"/employees/"+empID+"/structure", p.admin, map[string]any{"effective_from": from, "components": []any{
			map[string]any{"head_code": "BASIC", "amount_paise": basic},
			map[string]any{"head_code": "HRA", "amount_paise": 0, "formula_override": "5000"},
			map[string]any{"head_code": "SPL_ALLOW", "amount_paise": spl},
		}}, want)
	}
	structure("2026-10-01", 1200000, 200000, 201)
	structure("2026-11-01", 1400000, 100000, 201)
	structure("2026-11-01", 1500000, 100000, 409) // not strictly later
	cur := p.must("GET", base+"/employees/"+empID+"/structure", p.admin, nil, 200)["current"].(map[string]any)
	if num(cur, "monthly_gross_paise") != 2000000 {
		t.Fatalf("revision amounts (14000 + 5000 + 1000): %v", cur)
	}

	// ---- manual lines on a draft run --------------------------------------------------------
	for d := 1; d <= 30; d++ {
		day := time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC)
		if day.Weekday() == time.Sunday {
			continue
		}
		if _, err := p.env.Owner.Exec(ctx, `INSERT INTO att_daily (company_id, employee_id, business_date, status, worked_min) VALUES ($1,$2,$3,'PRESENT',480)`, p.co, empID, day); err != nil {
			t.Fatal(err)
		}
	}
	run := p.must("POST", base+"/runs", p.admin, map[string]any{"month": 11, "year": 2026}, 201)
	rid := str(run["run"].(map[string]any), "id")
	item := func(d map[string]any) map[string]any {
		for _, it := range items(t, d, "items") {
			if it["employee_id"] == empID {
				return it
			}
		}
		t.Fatalf("no payslip for the employee: %v", d)
		return nil
	}
	read := func() map[string]any { return p.must("GET", base+"/runs/"+rid+"?lines=true", p.admin, nil, 200) }
	before := item(read())
	net := num(before, "net_paise")

	bonus := map[string]any{"employee_id": empID, "line_type": "EARNING", "label": "Spot award", "amount_paise": 100000, "note": "release night"}
	p.must("POST", base+"/runs/"+rid+"/overrides", empTok, bonus, 403)
	p.must("POST", base+"/runs/"+rid+"/overrides", p.admin, map[string]any{"employee_id": empID, "line_type": "EARNING", "label": "x", "amount_paise": -5, "note": "negative"}, 422)
	p.must("POST", base+"/runs/"+rid+"/overrides", p.admin, map[string]any{"employee_id": empID, "line_type": "EARNING", "label": "x", "amount_paise": 100, "note": "  "}, 422)
	p.must("POST", base+"/runs/"+rid+"/overrides", p.admin, map[string]any{"employee_id": empID, "line_type": "EARNING", "head_code": "PF_EE", "amount_paise": 100, "note": "statutory head"}, 422)
	added := p.must("POST", base+"/runs/"+rid+"/overrides", p.admin, bonus, 201)
	if got := num(item(added), "net_paise"); got != net+100000 {
		t.Fatalf("earning must raise net by 1000: %d -> %d", net, got)
	}
	line := str(items(t, added, "overrides")[0], "id")

	// recalculating neither drops nor doubles the line
	p.must("POST", base+"/runs", p.admin, map[string]any{"month": 11, "year": 2026}, 201)
	p.must("POST", base+"/runs", p.admin, map[string]any{"month": 11, "year": 2026}, 201)
	if got := num(item(read()), "net_paise"); got != net+100000 {
		t.Fatalf("recompute must be idempotent: %d", got)
	}
	changed := p.must("PUT", base+"/runs/"+rid+"/overrides/"+line, p.admin, map[string]any{"line_type": "DEDUCTION", "label": "Damaged badge", "amount_paise": 50000, "note": "replacement cost"}, 200)
	if got := num(item(changed), "net_paise"); got != net-50000 {
		t.Fatalf("edit to a deduction: %d want %d", got, net-50000)
	}
	// a deduction larger than the pay never produces a negative net
	huge := p.must("PUT", base+"/runs/"+rid+"/overrides/"+line, p.admin, map[string]any{"line_type": "DEDUCTION", "label": "Damage", "amount_paise": 900000000, "note": "clamp check"}, 200)
	if it := item(huge); num(it, "net_paise") != 0 || len(it["warnings"].([]any)) == 0 {
		t.Fatalf("net must clamp at zero and warn: %v", it)
	}
	if it := item(read()); len(it["warnings"].([]any)) == 0 {
		t.Fatalf("warnings must be stored with the draft: %v", it)
	}
	removed := p.must("DELETE", base+"/runs/"+rid+"/overrides/"+line, p.admin, nil, 200)
	if got := num(item(removed), "net_paise"); got != net {
		t.Fatalf("removing the line restores net: %d want %d", got, net)
	}
	p.must("DELETE", base+"/runs/"+rid+"/overrides/"+line, p.admin, nil, 404)
	p.must("POST", base+"/runs/"+rid+"/overrides", p.admin, bonus, 201)

	// ---- tenant isolation -------------------------------------------------------------------
	coB := uuid.New()
	if _, err := p.env.Owner.Exec(ctx, `INSERT INTO companies (id, code, legal_name, trade_name, gstin, pan, gst_state_code, registered_address, contact_email, contact_mobile, status)
		VALUES ($1,'BETA001','Beta','Beta','27AAACR5055K1Z7','AAACR5055K','27','2 Road, Mumbai','b@beta.co','+919800000001','ACTIVE')`, coB); err != nil {
		t.Fatal(err)
	}
	if _, err := p.env.Owner.Exec(ctx, `INSERT INTO users (company_id, role, full_name, email, password_hash) SELECT $1, 'COMPANY_ADMIN', 'Other', 'adm@beta.co', password_hash FROM users WHERE email='adm@acme.co'`, coB); err != nil {
		t.Fatal(err)
	}
	other := p.login(map[string]any{"company_code": "BETA001", "identifier": "adm@beta.co", "password": p.pw})
	p.must("GET", base+"/runs/"+rid, other, nil, 404)
	p.must("POST", base+"/runs/"+rid+"/overrides", other, bonus, 404)
	p.must("POST", base+"/runs/"+rid+"/process", other, nil, 404)
	p.must("GET", base+"/employees/"+empID+"/structure", other, nil, 404)
	p.must("GET", "/api/v1/employees/"+empID, other, nil, 404)
	if m := p.must("GET", "/api/v1/notifications", other, nil, 200); num(m, "unread") != 0 {
		t.Fatalf("another tenant sees no notifications of ours: %v", m)
	}

	// ---- state machine ----------------------------------------------------------------------
	p.must("POST", base+"/runs/"+rid+"/mark-paid", p.admin, map[string]any{}, 409) // DRAFT cannot be paid
	p.must("POST", base+"/runs/"+rid+"/lock", p.admin, nil, 409)                   // nor locked
	p.must("POST", base+"/runs/"+rid+"/process", p.admin, nil, 200)
	if got := num(item(read()), "net_paise"); got != net+100000 {
		t.Fatalf("processing keeps the manual line: %d", got)
	}
	p.must("POST", base+"/runs/"+rid+"/overrides", p.admin, bonus, 409)
	p.must("POST", base+"/runs/"+rid+"/lock", p.admin, nil, 200)
	p.must("POST", base+"/runs/"+rid+"/overrides", p.admin, bonus, 409)
	p.must("POST", base+"/runs/"+rid+"/process", p.admin, nil, 409)
	p.must("POST", base+"/runs", p.admin, map[string]any{"month": 11, "year": 2026}, 409)
	p.must("POST", base+"/runs/"+rid+"/mark-paid", p.admin, map[string]any{}, 200)
	p.must("POST", base+"/runs/"+rid+"/lock", p.admin, nil, 409)

	// ---- exports ----------------------------------------------------------------------------
	total := num(p.must("GET", base+"/runs/"+rid, p.admin, nil, 200)["totals"].(map[string]any), "net_paise")
	for _, typ := range []string{"register", "bank-advice", "statutory", "tds-24q", "epf-ecr", "esic", "pt-lwf"} {
		status, body, _ := p.raw("GET", base+"/runs/"+rid+"/export/"+typ+"?format=csv", p.admin)
		if status != 200 || body == "" {
			t.Fatalf("export %s: %d %s", typ, status, body)
		}
		if typ == "bank-advice" && !containsAmount(body, total) {
			t.Fatalf("bank advice must total the run net %d: %s", total, body)
		}
		if status, _, _ := p.raw("GET", base+"/runs/"+rid+"/export/"+typ, other); status != 404 {
			t.Fatalf("export %s across tenants: %d", typ, status)
		}
	}
}

// containsAmount reports whether the CSV shows the paise amount in rupees.
func containsAmount(csv string, paise int64) bool {
	return strings.Contains(csv, fmt.Sprintf("TOTAL,,,,%d.%02d", paise/100, paise%100)) || strings.Contains(csv, fmt.Sprintf("TOTAL,,,,%d,", paise/100))
}

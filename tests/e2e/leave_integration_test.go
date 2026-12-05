//go:build integration

package e2e

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func balanceOf(t *testing.T, items any, code string) (bal, pending, taken float64) {
	t.Helper()
	for _, it := range items.([]any) {
		m := it.(map[string]any)
		if m["code"] == code {
			return m["balance"].(float64), m["pending_days"].(float64), m["taken_days"].(float64)
		}
	}
	t.Fatalf("leave type %s missing in %v", code, items)
	return
}

func near(a, b float64) bool { return math.Abs(a-b) < 0.001 }

func TestLeaveModule(t *testing.T) {
	p := newP2(t)
	ist := time.FixedZone("IST", 5*3600+1800)
	p.clk.set(time.Date(2026, 3, 2, 9, 0, 0, 0, ist))
	ctx := context.Background()

	// ---- types ------------------------------------------------------------------
	cl := p.must("POST", "/api/v1/leave/types", p.admin, map[string]any{"code": "cl", "name": "Casual Leave", "accrual": "YEARLY", "annual_days": 12}, 201)
	el := p.must("POST", "/api/v1/leave/types", p.admin, map[string]any{"code": "EL", "name": "Earned Leave", "accrual": "MONTHLY", "annual_days": 15, "carry_forward_max": 30, "count_weekly_offs": true}, 201)
	lwp := p.must("POST", "/api/v1/leave/types", p.admin, map[string]any{"code": "LWP", "name": "Leave Without Pay", "paid": false, "tracked": false, "accrual": "NONE"}, 201)
	short := p.must("POST", "/api/v1/leave/types", p.admin, map[string]any{"code": "SHORT", "name": "Short Break", "accrual": "NONE", "tracked": false, "max_consecutive_days": 2}, 201)
	mat := p.must("POST", "/api/v1/leave/types", p.admin, map[string]any{"code": "MAT", "name": "Maternity", "accrual": "NONE", "tracked": false, "gender": "FEMALE"}, 201)
	p.must("POST", "/api/v1/leave/types", p.admin, map[string]any{"code": "CL", "name": "dup", "accrual": "YEARLY", "annual_days": 1}, 409)
	p.must("POST", "/api/v1/leave/types", p.admin, map[string]any{"code": "BAD", "name": "x", "accrual": "YEARLY", "annual_days": 0}, 422)                     // accruing type needs days
	p.must("POST", "/api/v1/leave/types", p.admin, map[string]any{"code": "BAD2", "name": "x", "accrual": "MONTHLY", "annual_days": 5, "tracked": false}, 422) // unlimited cannot accrue
	p.must("PUT", "/api/v1/leave/types/"+str(cl, "id"), p.admin, map[string]any{"name": "Casual Leave", "annual_days": 12}, 200)
	if cl["code"] != "CL" {
		t.Fatalf("code should be upper-cased: %v", cl["code"])
	}

	// ---- holidays ---------------------------------------------------------------
	hol := p.must("POST", "/api/v1/leave/holidays", p.admin, map[string]any{"date": "2026-03-04", "name": "Holi"}, 201)
	p.must("POST", "/api/v1/leave/holidays", p.admin, map[string]any{"date": "2026-03-04", "name": "Dup"}, 409)
	p.must("POST", "/api/v1/leave/holidays", p.admin, map[string]any{"date": "04-03-2026", "name": "bad"}, 422)
	junk := p.must("POST", "/api/v1/leave/holidays", p.admin, map[string]any{"date": "2026-03-30", "name": "Temp"}, 201)
	p.must("DELETE", "/api/v1/leave/holidays/"+str(junk, "id"), p.admin, nil, 204)
	p.must("DELETE", "/api/v1/leave/holidays/"+str(junk, "id"), p.admin, nil, 404)
	if l := p.must("GET", "/api/v1/leave/holidays?year=2026", p.admin, nil, 200)["items"].([]any); len(l) != 1 {
		t.Fatalf("holidays: %v", l)
	}
	_ = hol

	// ---- people -----------------------------------------------------------------
	dept := p.must("POST", "/api/v1/org/departments", p.admin, map[string]any{"code": "OPS", "name": "Ops"}, 201)
	desg := p.must("POST", "/api/v1/org/designations", p.admin, map[string]any{"code": "ENG", "name": "Engineer", "id_prefix": "ENG"}, 201)
	shift := p.must("POST", "/api/v1/org/shifts", p.admin, map[string]any{"code": "GEN", "name": "General", "start_time": "09:00", "end_time": "18:00"}, 201)
	_ = dept
	gID, sID := str(desg, "id"), str(shift, "id")
	sup := p.hire("Sita", "sita@acme.co", "SUPERVISOR", "", sID, gID, "")
	emp := p.hire("Ravi", "ravi@acme.co", "EMPLOYEE", str(sup, "id"), sID, gID, "")
	supTok, empTok := p.activate(sup), p.activate(emp)
	p.must("POST", "/api/v1/leave/types", empTok, map[string]any{"code": "X", "name": "x"}, 403)
	p.must("POST", "/api/v1/leave/holidays", empTok, map[string]any{"date": "2026-06-01", "name": "x"}, 403)

	// ---- accrual: yearly pro-rata, monthly catch-up, idempotent -----------------
	acc := p.tm.Accrual
	if n, err := acc.RunOnce(ctx); err != nil || n == 0 {
		t.Fatalf("first accrual run: n=%d err=%v", n, err)
	}
	if n, _ := acc.RunOnce(ctx); n != 0 {
		t.Fatalf("accrual must be idempotent, wrote %d more lines", n)
	}
	bal := p.must("GET", "/api/v1/leave/balances", empTok, nil, 200)["items"]
	if b, _, _ := balanceOf(t, bal, "CL"); !near(b, 12) {
		t.Fatalf("CL balance %v", b)
	}
	if b, _, _ := balanceOf(t, bal, "EL"); !near(b, 3.75) { // Jan, Feb, Mar x 1.25
		t.Fatalf("EL balance %v", b)
	}
	// a joiner mid-year is pro-rated to whole months and half days
	lateJoin := p.must("POST", "/api/v1/employees", p.admin, map[string]any{"first_name": "Nina", "designation_id": gID, "doj": "2026-03-01", "gender": "FEMALE", "shift_id": sID}, 201)
	acc.RunOnce(ctx)
	if b, _, _ := balanceOf(t, p.must("GET", "/api/v1/leave/balances?employee_id="+str(lateJoin, "id"), p.admin, nil, 200)["items"], "CL"); !near(b, 10) { // 12 * 10/12
		t.Fatalf("pro-rated CL for a March joiner should be 10, got %v", b)
	}

	// ---- preview / apply --------------------------------------------------------
	app := map[string]any{"leave_type_id": str(cl, "id"), "from_date": "2026-03-02", "to_date": "2026-03-06", "reason": "family function"}
	pv := p.must("POST", "/api/v1/leave/applications/preview", empTok, app, 200)
	if pv["days"].(float64) != 4 || !near(pv["remaining"].(float64), 8) { // Mon..Fri minus Holi
		t.Fatalf("preview: %v", pv)
	}
	a1 := p.must("POST", "/api/v1/leave/applications", empTok, app, 201)
	if a1["days"].(float64) != 4 || a1["status"] != "PENDING" {
		t.Fatalf("apply: %v", a1)
	}
	b, pend, _ := balanceOf(t, p.must("GET", "/api/v1/leave/balances", empTok, nil, 200)["items"], "CL")
	if !near(b, 8) || !near(pend, 4) {
		t.Fatalf("balance reserved on apply: bal=%v pending=%v", b, pend)
	}
	p.must("POST", "/api/v1/leave/applications", empTok, app, 409) // overlap
	if b, _, _ := balanceOf(t, p.must("GET", "/api/v1/leave/balances", empTok, nil, 200)["items"], "CL"); !near(b, 8) {
		t.Fatalf("failed apply must not change the balance, got %v", b)
	}
	big := map[string]any{"leave_type_id": str(cl, "id"), "from_date": "2026-03-09", "to_date": "2026-03-20", "reason": "long trip"}
	p.must("POST", "/api/v1/leave/applications", empTok, big, 422) // 10 days > 8 available
	half1 := map[string]any{"leave_type_id": str(cl, "id"), "from_date": "2026-03-09", "to_date": "2026-03-09", "half_day": "FIRST", "reason": "doctor"}
	p.must("POST", "/api/v1/leave/applications", empTok, half1, 201)
	half2 := map[string]any{"leave_type_id": str(cl, "id"), "from_date": "2026-03-09", "to_date": "2026-03-09", "half_day": "SECOND", "reason": "errand"}
	p.must("POST", "/api/v1/leave/applications", empTok, half2, 201) // other half of the same day is free
	p.must("POST", "/api/v1/leave/applications", empTok, half1, 409)
	p.must("POST", "/api/v1/leave/applications", empTok, map[string]any{"leave_type_id": str(cl, "id"), "from_date": "2026-03-08", "to_date": "2026-03-08", "reason": "sunday"}, 422)   // only a weekly off
	p.must("POST", "/api/v1/leave/applications", empTok, map[string]any{"leave_type_id": str(cl, "id"), "from_date": "2026-03-04", "to_date": "2026-03-04", "reason": "holiday"}, 422)  // only a holiday
	p.must("POST", "/api/v1/leave/applications", empTok, map[string]any{"leave_type_id": str(cl, "id"), "from_date": "2025-12-30", "to_date": "2026-01-02", "reason": "year end"}, 422) // spans years
	p.must("POST", "/api/v1/leave/applications", empTok, map[string]any{"leave_type_id": str(cl, "id"), "from_date": "2026-01-05", "to_date": "2026-01-05", "reason": "too old"}, 422)  // back-dated > 30 days
	p.must("POST", "/api/v1/leave/applications", empTok, map[string]any{"leave_type_id": str(short, "id"), "from_date": "2026-04-06", "to_date": "2026-04-09", "reason": "break"}, 422) // max 2 consecutive
	p.must("POST", "/api/v1/leave/applications", empTok, map[string]any{"leave_type_id": str(mat, "id"), "from_date": "2026-04-06", "to_date": "2026-04-07", "reason": "gender"}, 422)  // FEMALE only
	if ev := p.outbox("hrms.leave.requested"); len(ev) < 1 || !contains(ev[0]["to"], "sita@acme.co") {
		t.Fatalf("approver notification: %v", ev)
	}

	// ---- approval ---------------------------------------------------------------
	id1 := str(a1, "id")
	p.must("POST", "/api/v1/leave/applications/"+id1+"/approve", empTok, nil, 403) // employees cannot approve
	p.must("POST", "/api/v1/leave/applications/"+id1+"/reject", supTok, nil, 422)  // reject needs remarks
	p.must("POST", "/api/v1/leave/applications/"+id1+"/approve", supTok, map[string]any{"remarks": "ok"}, 200)
	p.must("POST", "/api/v1/leave/applications/"+id1+"/approve", supTok, nil, 409)
	var n int
	if err := p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM att_daily WHERE status='LEAVE' AND business_date BETWEEN '2026-03-02' AND '2026-03-06'`).Scan(&n); err != nil || n != 4 {
		t.Fatalf("approved leave should create 4 LEAVE days, got %d (%v)", n, err)
	}
	if _, _, taken := balanceOf(t, p.must("GET", "/api/v1/leave/balances", empTok, nil, 200)["items"], "CL"); !near(taken, 4) {
		t.Fatalf("taken days: %v", taken)
	}
	if ev := p.outbox("hrms.leave.decided"); len(ev) != 1 || !contains(ev[0]["to"], "ravi@acme.co") {
		t.Fatalf("decision notification: %v", ev)
	}
	// started leave: only the admin can cancel it, with a reason
	p.must("POST", "/api/v1/leave/applications/"+id1+"/cancel", empTok, nil, 403)
	p.must("POST", "/api/v1/leave/applications/"+id1+"/cancel", p.admin, nil, 422)
	p.must("POST", "/api/v1/leave/applications/"+id1+"/cancel", p.admin, map[string]any{"reason": "recalled to work"}, 200)
	if err := p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM att_daily WHERE status='LEAVE'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("cancelled leave must remove its LEAVE days, got %d", n)
	}
	if b, pend, _ := balanceOf(t, p.must("GET", "/api/v1/leave/balances", empTok, nil, 200)["items"], "CL"); !near(b, 11) || pend != 1 { // 12 - two half days still pending
		t.Fatalf("balance after cancel: bal=%v pending=%v", b, pend)
	}
	p.must("POST", "/api/v1/leave/applications/"+id1+"/cancel", p.admin, map[string]any{"reason": "again"}, 409)

	// reject releases; owner cancels a pending request
	rj := p.must("POST", "/api/v1/leave/applications", empTok, map[string]any{"leave_type_id": str(cl, "id"), "from_date": "2026-03-16", "to_date": "2026-03-17", "reason": "visit"}, 201)
	p.must("POST", "/api/v1/leave/applications/"+str(rj, "id")+"/reject", supTok, map[string]any{"remarks": "project deadline"}, 200)
	cn := p.must("POST", "/api/v1/leave/applications", empTok, map[string]any{"leave_type_id": str(cl, "id"), "from_date": "2026-03-18", "to_date": "2026-03-18", "reason": "visit"}, 201)
	p.must("POST", "/api/v1/leave/applications/"+str(cn, "id")+"/cancel", empTok, nil, 200)
	if b, _, _ := balanceOf(t, p.must("GET", "/api/v1/leave/balances", empTok, nil, 200)["items"], "CL"); !near(b, 11) {
		t.Fatalf("balance after reject+cancel: %v", b)
	}
	// freed dates can be booked again (slots were released)
	p.must("POST", "/api/v1/leave/applications", empTok, map[string]any{"leave_type_id": str(cl, "id"), "from_date": "2026-03-16", "to_date": "2026-03-16", "reason": "rebook"}, 201)

	// unlimited type: no ledger movement; sandwich rule on EL
	pl := p.must("POST", "/api/v1/leave/applications", empTok, map[string]any{"leave_type_id": str(lwp, "id"), "from_date": "2026-03-23", "to_date": "2026-03-27", "reason": "personal"}, 201)
	if pl["days"].(float64) != 5 {
		t.Fatalf("lwp: %v", pl)
	}
	if err := p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM leave_ledger WHERE leave_type_id=$1`, str(lwp, "id")).Scan(&n); err != nil || n != 0 {
		t.Fatalf("untracked type must not touch the ledger, got %d", n)
	}
	sw := p.must("POST", "/api/v1/leave/applications/preview", empTok, map[string]any{"leave_type_id": str(el, "id"), "from_date": "2026-03-14", "to_date": "2026-03-16", "reason": "long weekend"}, 200)
	if sw["days"].(float64) != 3 { // Sat + Sun (sandwiched) + Mon
		t.Fatalf("sandwich preview: %v", sw)
	}

	// ---- visibility ---------------------------------------------------------------
	if l := p.must("GET", "/api/v1/leave/applications?from=2026-01-01&to=2026-12-31", empTok, nil, 200)["items"].([]any); len(l) == 0 {
		t.Fatal("employee should see own applications")
	}
	if l := p.must("GET", "/api/v1/leave/applications?from=2026-01-01&to=2026-12-31&status=PENDING", supTok, nil, 200)["items"].([]any); len(l) == 0 {
		t.Fatal("supervisor should see team applications")
	}
	p.must("GET", "/api/v1/leave/balances?employee_id="+str(sup, "id"), empTok, nil, 404) // not a report, not admin
	p.must("GET", "/api/v1/leave/balances?employee_id="+str(emp, "id"), supTok, nil, 200)

	// ---- manual adjustment + ledger immutability --------------------------------
	p.must("POST", "/api/v1/leave/balances/adjust", supTok, map[string]any{"employee_id": str(emp, "id"), "leave_type_id": str(cl, "id"), "year": 2026, "days": 1, "reason": "bonus day"}, 403)
	p.must("POST", "/api/v1/leave/balances/adjust", p.admin, map[string]any{"employee_id": str(emp, "id"), "leave_type_id": str(cl, "id"), "year": 2026, "days": -50, "reason": "bad idea"}, 409)
	if r := p.must("POST", "/api/v1/leave/balances/adjust", p.admin, map[string]any{"employee_id": str(emp, "id"), "leave_type_id": str(cl, "id"), "year": 2026, "days": 2, "reason": "festival bonus"}, 200); !near(r["balance"].(float64), 12) {
		t.Fatalf("adjust: %v", r)
	}
	if _, err := p.env.App.Pool.Exec(ctx, `UPDATE leave_ledger SET qty = 99`); err == nil {
		t.Fatal("the application role must not be able to rewrite the ledger")
	}
	if _, err := p.env.Owner.Exec(ctx, `DELETE FROM leave_ledger`); err == nil {
		t.Fatal("even the owner must not be able to delete ledger rows (trigger)")
	}

	// ---- year end: lapse + carry-forward ----------------------------------------
	p.clk.set(time.Date(2027, 1, 15, 9, 0, 0, 0, ist))
	if n, err := acc.RunOnce(ctx); err != nil || n == 0 {
		t.Fatalf("year-end run: n=%d err=%v", n, err)
	}
	if n, _ := acc.RunOnce(ctx); n != 0 {
		t.Fatalf("year-end run must be idempotent, wrote %d", n)
	}
	b27 := p.must("GET", "/api/v1/leave/balances?year=2027", empTok, nil, 200)["items"]
	if b, _, _ := balanceOf(t, b27, "CL"); !near(b, 12) { // no carry for CL
		t.Fatalf("CL 2027: %v", b)
	}
	if b, _, _ := balanceOf(t, b27, "EL"); !near(b, 3.75+1.25) { // 3.75 carried + January
		t.Fatalf("EL 2027: %v", b)
	}
	b26 := p.must("GET", "/api/v1/leave/balances?year=2026", empTok, nil, 200)["items"]
	if b, _, _ := balanceOf(t, b26, "CL"); !near(b, 0) {
		t.Fatalf("CL 2026 should be closed (lapsed) to 0, got %v", b)
	}

	// ---- tenant isolation -------------------------------------------------------
	coB := uuid.New()
	p.sql(`INSERT INTO companies (id, code, legal_name, trade_name, gstin, pan, gst_state_code, registered_address, contact_email, contact_mobile, status)
		VALUES ($1,'BETA001','Beta','Beta','27AAACR5055K1Z7','AAACR5055K','27','2 Road, Mumbai','b@beta.co','+919800000001','ACTIVE')`, coB)
	p.sql(`INSERT INTO users (company_id, role, full_name, email, password_hash) SELECT $1,'COMPANY_ADMIN','B Admin','adm@beta.co',password_hash FROM users WHERE email='adm@acme.co'`, coB)
	bTok := p.login(map[string]any{"company_code": "BETA001", "identifier": "adm@beta.co", "password": p.pw})
	if l := p.must("GET", "/api/v1/leave/types", bTok, nil, 200)["items"].([]any); len(l) != 0 {
		t.Fatalf("tenant B must not see tenant A leave types: %v", l)
	}
	p.must("POST", "/api/v1/leave/balances/adjust", bTok, map[string]any{"employee_id": str(emp, "id"), "leave_type_id": str(cl, "id"), "year": 2026, "days": 5, "reason": "cross tenant"}, 404)
}

// A company approved through identity gets the standard leave types from hrms-time:
// the sweep seeds ACTIVE companies that have none, and is idempotent.
func TestLeaveDefaultsSeededForApprovedCompany(t *testing.T) {
	p := newAPI(t)
	co, _ := p.seed("COMPANY_ADMIN", "admin@acme.co", true)
	ctx := context.Background()
	n, err := p.tm.Defaults.RunOnce(ctx)
	if err != nil || n != 1 {
		t.Fatalf("sweep seeded %d companies (err %v), want 1", n, err)
	}
	var codes []string
	rows, err := p.env.Owner.Query(ctx, `SELECT code FROM leave_types WHERE company_id=$1 ORDER BY code`, co)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var c string
		_ = rows.Scan(&c)
		codes = append(codes, c)
	}
	rows.Close()
	if strings.Join(codes, ",") != "CL,EL,LWP,SL" {
		t.Fatalf("default leave types = %v", codes)
	}
	if n, _ := p.tm.Defaults.RunOnce(ctx); n != 0 {
		t.Fatalf("second sweep seeded %d companies, want 0", n)
	}
}

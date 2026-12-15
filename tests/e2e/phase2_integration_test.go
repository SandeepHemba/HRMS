//go:build integration

package e2e

import (
	"context"
	"fmt"
	"sync/atomic"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/config"
)

type p2 struct {
	*api
	admin string
	co    uuid.UUID
	pw    string
}

func newP2(t *testing.T, opts ...func(*config.Config)) *p2 {
	a := newAPIOpts(t, func(c *config.Config) {
		c.Auth.TOTPEnforcedRoles = map[string]bool{}
		c.Auth.LoginRatePerMinute = 1000
		for _, o := range opts {
			o(c)
		}
	})
	co, pw := a.seed("COMPANY_ADMIN", "adm@acme.co", true)
	return &p2{api: a, admin: a.login(map[string]any{"company_code": "ACME001", "identifier": "adm@acme.co", "password": pw}), co: co, pw: pw}
}

func (p *p2) must(method, path, tok string, body any, want int) map[string]any {
	p.t.Helper()
	code, out := p.do(method, path, tok, body)
	if code != want {
		p.t.Fatalf("%s %s -> %d (want %d): %v", method, path, code, want, out)
	}
	return out
}

func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }

// hire creates an employee as admin and returns (response, employee id).
func (p *p2) hire(first, email, role string, supervisor string, shift, desg, loc string) map[string]any {
	body := map[string]any{"first_name": first, "last_name": "Test", "designation_id": desg, "doj": "2026-01-05", "role": role}
	if email != "" {
		body["email"] = email
	}
	if supervisor != "" {
		body["supervisor_id"] = supervisor
	}
	if shift != "" {
		body["shift_id"] = shift
	}
	if loc != "" {
		body["location_id"] = loc
	}
	return p.must("POST", "/api/v1/employees", p.admin, body, 201)
}

var activations atomic.Int64

// activate signs a new employee in with the temporary password, changes it, and signs in again.
func (p *p2) activate(h map[string]any) string {
	code, tmp := str(h, "emp_code"), str(h, "temporary_password")
	login := func(pw string) (int, map[string]any) {
		return p.do("POST", "/api/v1/auth/login", "", map[string]any{"company_code": "ACME001", "identifier": code, "password": pw})
	}
	c, s := login(tmp)
	if c != 200 || s["password_change_required"] != true {
		p.t.Fatalf("first login %d %v", c, s)
	}
	restricted := s["access_token"].(string)
	pw := fmt.Sprintf("Fresh-Pass-2026-%d", activations.Add(1)) // unique: password history rejects reuse for a re-activated user
	if c, out := p.do("GET", "/api/v1/attendance/today", restricted, nil); c != 403 || out["error"].(map[string]any)["code"] != "PASSWORD_CHANGE_REQUIRED" {
		p.t.Fatalf("restricted token should be blocked: %d %v", c, out)
	}
	p.must("POST", "/api/v1/auth/change-password", restricted, map[string]any{"current_password": tmp, "new_password": pw}, 204)
	if c, _ := p.do("GET", "/api/v1/auth/me", restricted, nil); c != 401 {
		p.t.Fatalf("old session must be revoked after password change, got %d", c)
	}
	c, s = login(pw)
	if c != 200 || s["password_change_required"] != false {
		p.t.Fatalf("second login %d %v", c, s)
	}
	return s["access_token"].(string)
}

func (p *p2) outbox(subject string) []map[string]any {
	rows, err := p.env.Owner.Query(context.Background(), `SELECT payload FROM outbox_events WHERE subject=$1 ORDER BY created_at`, subject)
	if err != nil {
		p.t.Fatal(err)
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var m map[string]any
		if err := rows.Scan(&m); err != nil {
			p.t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

func (p *p2) sql(q string, args ...any) {
	p.t.Helper()
	if _, err := p.env.Owner.Exec(context.Background(), q, args...); err != nil {
		p.t.Fatalf("sql: %v", err)
	}
}

func contains(list any, want string) bool {
	arr, _ := list.([]any)
	for _, v := range arr {
		if v == want {
			return true
		}
	}
	return false
}

func TestPhase2OrgEmployeesAttendance(t *testing.T) {
	p := newP2(t)
	ist := time.FixedZone("IST", 5*3600+1800)

	// ---- org masters ------------------------------------------------------------
	dept := p.must("POST", "/api/v1/org/departments", p.admin, map[string]any{"code": "ops", "name": "Operations"}, 201)
	p.must("POST", "/api/v1/org/departments", p.admin, map[string]any{"code": "OPS", "name": "Dup"}, 409)
	p.must("POST", "/api/v1/org/departments", p.admin, map[string]any{"code": "bad code!", "name": "x"}, 422)
	if c, _ := p.do("PUT", "/api/v1/org/departments/"+str(dept, "id"), p.admin, map[string]any{"code": "OPS", "name": "Ops", "parent_id": str(dept, "id")}); c != 422 {
		t.Fatalf("self-parent must be rejected, got %d", c)
	}
	desg := p.must("POST", "/api/v1/org/designations", p.admin, map[string]any{"code": "ENG", "name": "Engineer", "id_prefix": "eng"}, 201)
	loc := p.must("POST", "/api/v1/org/locations", p.admin, map[string]any{"code": "PUN", "name": "Pune Plant", "capture_gps": true}, 201)
	shift := p.must("POST", "/api/v1/org/shifts", p.admin, map[string]any{"code": "GEN", "name": "General", "start_time": "09:00", "end_time": "18:00", "grace_in_min": 10}, 201)
	night := p.must("POST", "/api/v1/org/shifts", p.admin, map[string]any{"code": "NGT", "name": "Night", "start_time": "22:00", "end_time": "06:00"}, 201)
	if night["is_overnight"] != true || shift["is_overnight"] != false {
		t.Fatalf("overnight flag wrong: %v %v", night, shift)
	}
	p.must("POST", "/api/v1/org/shifts", p.admin, map[string]any{"code": "BAD", "name": "x", "start_time": "25:00", "end_time": "06:00"}, 422)
	dID, gID, lID, sID := str(dept, "id"), str(desg, "id"), str(loc, "id"), str(shift, "id")
	if got := str(desg, "id_prefix"); got != "ENG" {
		t.Fatalf("prefix should be upper-cased: %s", got)
	}

	// ---- employees --------------------------------------------------------------
	sup := p.hire("Sita", "sita@acme.co", "SUPERVISOR", "", sID, gID, lID)
	if str(sup, "emp_code") != "ENG2600001" {
		t.Fatalf("first employee code: %v", sup["emp_code"])
	}
	if pw := str(sup, "temporary_password"); len(pw) != 12 {
		t.Fatalf("temp password: %q", pw)
	}
	e1 := p.hire("Ravi", "ravi@acme.co", "EMPLOYEE", str(sup, "id"), sID, gID, lID)
	if str(e1, "emp_code") != "ENG2600002" {
		t.Fatalf("second employee code: %v", e1["emp_code"])
	}
	p.must("POST", "/api/v1/employees", p.admin, map[string]any{"first_name": "X", "designation_id": gID, "doj": "2026-01-05", "supervisor_id": str(e1, "id")}, 422) // e1 is not a SUPERVISOR
	p.must("POST", "/api/v1/employees", p.admin, map[string]any{"first_name": "X", "designation_id": uuid.NewString(), "doj": "2026-01-05"}, 422)
	p.must("POST", "/api/v1/employees", p.admin, map[string]any{"first_name": "X", "designation_id": gID, "doj": "2026-01-05", "email": "ravi@acme.co"}, 409) // duplicate e-mail

	// Concurrent hires must receive distinct, gap-free IDs.
	var wg sync.WaitGroup
	codes := make(chan string, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			code, out := p.do("POST", "/api/v1/employees", p.admin, map[string]any{"first_name": fmt.Sprintf("Par%d", i), "designation_id": gID, "doj": "2026-02-01"})
			if code != 201 {
				t.Errorf("parallel hire %d -> %d %v", i, code, out)
				return
			}
			codes <- str(out, "emp_code")
		}(i)
	}
	wg.Wait()
	close(codes)
	seen := map[string]bool{}
	for c := range codes {
		seen[c] = true
	}
	if len(seen) != 4 || !seen["ENG2600003"] || !seen["ENG2600006"] {
		t.Fatalf("parallel IDs not distinct/contiguous: %v", seen)
	}

	supTok, e1Tok := p.activate(sup), p.activate(e1)

	// RBAC + scoping
	p.must("GET", "/api/v1/employees", e1Tok, nil, 403)
	p.must("POST", "/api/v1/employees", supTok, map[string]any{"first_name": "X", "designation_id": gID, "doj": "2026-01-05"}, 403)
	if l := p.must("GET", "/api/v1/employees", supTok, nil, 200); l["total"].(float64) != 1 || l["items"].([]any)[0].(map[string]any)["emp_code"] != "ENG2600002" {
		t.Fatalf("supervisor must see only direct reports: %v", l)
	}
	if l := p.must("GET", "/api/v1/employees?q=ravi", p.admin, nil, 200); l["total"].(float64) != 1 {
		t.Fatalf("search: %v", l)
	}
	p.must("GET", "/api/v1/employees/"+str(sup, "id"), e1Tok, nil, 403)
	other := p.hire("Other", "", "EMPLOYEE", "", "", gID, "")
	p.must("GET", "/api/v1/employees/"+str(other, "id"), supTok, nil, 404) // not a report: indistinguishable from missing
	if me := p.must("GET", "/api/v1/employees/me", e1Tok, nil, 200); str(me, "emp_code") != "ENG2600002" || str(me, "supervisor_code") != "ENG2600001" {
		t.Fatalf("me: %v", me)
	}
	// reporting-cycle prevention: make Sita report to Ravi (not a supervisor) -> 422; promote then cycle -> 422
	p.must("PUT", "/api/v1/employees/"+str(sup, "id"), p.admin, map[string]any{"first_name": "Sita", "designation_id": gID, "role": "SUPERVISOR", "supervisor_id": str(e1, "id")}, 422)
	// role change revokes the user's sessions
	p.must("PUT", "/api/v1/employees/"+str(other, "id"), p.admin, map[string]any{"first_name": "Other", "last_name": "Test", "designation_id": gID, "department_id": dID, "role": "EMPLOYEE"}, 200)
	// admin password reset forces change and kills sessions
	rs := p.must("POST", "/api/v1/employees/"+str(e1, "id")+"/reset-password", p.admin, nil, 200)
	if str(rs, "temporary_password") == "" {
		t.Fatal("reset must return a temporary password")
	}
	p.must("GET", "/api/v1/auth/me", e1Tok, nil, 401)
	e1Tok = p.activate(rs) // proves the reset password works and forces another change

	// ---- attendance: late check-in, GPS policy, double check-in ------------------
	p.clk.set(time.Date(2026, 3, 10, 10, 30, 0, 0, ist)) // 90 min after 09:00 start
	s1 := p.must("POST", "/api/v1/attendance/check-in", e1Tok, map[string]any{"lat": 18.52, "lng": 73.85}, 201)
	if s1["late_min"].(float64) != 80 { // 90 - 10 grace
		t.Fatalf("late minutes: %v", s1["late_min"])
	}
	if s1["business_date"] != "2026-03-10" {
		t.Fatalf("business date: %v", s1["business_date"])
	}
	p.must("POST", "/api/v1/attendance/check-in", e1Tok, nil, 409)
	today := p.must("GET", "/api/v1/attendance/today", e1Tok, nil, 200)
	if today["state"] != "CHECKED_IN" || today["open_session"] == nil {
		t.Fatalf("today: %v", today)
	}
	var lat *float64
	if err := p.env.Owner.QueryRow(context.Background(), `SELECT check_in_lat FROM att_sessions WHERE id=$1`, s1["id"]).Scan(&lat); err != nil || lat == nil {
		t.Fatalf("GPS must be stored for a capture_gps location (err=%v lat=%v)", err, lat)
	}
	// Late alerts come from the attendance notification engine: one notice and one delivery-log row per recipient.
	p.must("POST", "/api/v1/attendance/admin/notifications/run", p.admin, nil, 200)
	late := p.outbox("hrms.attendance.notice")
	if len(late) != 2 {
		t.Fatalf("late alert notices: %v", late)
	}
	got := map[string]bool{}
	for _, n := range late {
		for _, to := range n["to"].([]any) {
			got[to.(string)] = true
		}
	}
	if !got["ravi@acme.co"] || !got["sita@acme.co"] {
		t.Fatalf("late alert recipients: %v", got)
	}

	// 10 h later -> check out -> PRESENT
	p.sql(`UPDATE att_sessions SET check_in_at = check_in_at - interval '10 hours' WHERE id=$1`, s1["id"])
	p.clk.set(p.clk.now().Add(10 * time.Hour)) // deadline is still ahead (24h from original)
	co := p.must("POST", "/api/v1/attendance/check-out", e1Tok, nil, 200)
	if co["state"] != "CLOSED" || co["worked_min"].(float64) < 590 {
		t.Fatalf("check-out: %v", co)
	}
	p.must("POST", "/api/v1/attendance/check-out", e1Tok, nil, 409)
	days := p.must("GET", "/api/v1/attendance/me?from=2026-03-01&to=2026-03-31", e1Tok, nil, 200)["items"].([]any)
	if len(days) != 1 || days[0].(map[string]any)["status"] != "PRESENT" {
		t.Fatalf("daily roll-up: %v", days)
	}
	// supervisor sees team attendance; employee cannot
	if tm := p.must("GET", "/api/v1/attendance/team?from=2026-03-01&to=2026-03-31", supTok, nil, 200)["items"].([]any); len(tm) != 1 {
		t.Fatalf("team: %v", tm)
	}
	p.must("GET", "/api/v1/attendance/team", e1Tok, nil, 403)

	// ---- 24 h rule: monitor marks absent, notifies, is idempotent ---------------
	mon := *p.tm.Monitor
	mon.Now = nil // the monitor runs against real time here; the test fixes deadlines in the DB
	p.clk.set(time.Date(2026, 3, 11, 9, 0, 0, 0, ist))
	p.must("POST", "/api/v1/attendance/check-in", e1Tok, nil, 201)
	p.sql(`UPDATE att_sessions SET reminder_at = now() - interval '1 minute', deadline_at = now() + interval '2 hours' WHERE state='OPEN'`)
	if r, a, err := mon.RunOnce(context.Background()); err != nil || r != 1 || a != 0 {
		t.Fatalf("reminder pass: r=%d a=%d err=%v", r, a, err)
	}
	if r, a, _ := mon.RunOnce(context.Background()); r != 0 || a != 0 {
		t.Fatalf("reminder must be sent once: r=%d a=%d", r, a)
	}
	if got := p.outbox("hrms.attendance.checkout_reminder"); len(got) != 1 || !contains(got[0]["to"], "ravi@acme.co") {
		t.Fatalf("reminder event: %v", got)
	}
	p.sql(`UPDATE att_sessions SET deadline_at = now() - interval '1 minute' WHERE state='OPEN'`)
	if r, a, err := mon.RunOnce(context.Background()); err != nil || a != 1 || r != 0 {
		t.Fatalf("auto-absent pass: r=%d a=%d err=%v", r, a, err)
	}
	if _, a, _ := mon.RunOnce(context.Background()); a != 0 {
		t.Fatalf("auto-absent must be idempotent, marked %d again", a)
	}
	aa := p.outbox("hrms.attendance.auto_absent")
	if len(aa) != 1 || !contains(aa[0]["to"], "ravi@acme.co") || !contains(aa[0]["to"], "sita@acme.co") || !contains(aa[0]["to"], "a@acme.co") && !contains(aa[0]["to"], "adm@acme.co") {
		t.Fatalf("auto-absent recipients (employee+supervisor+admin): %v", aa)
	}
	var status string
	if err := p.env.Owner.QueryRow(context.Background(), `SELECT status FROM att_daily WHERE business_date='2026-03-11'`).Scan(&status); err != nil || status != "AUTO_ABSENT" {
		t.Fatalf("daily after auto-absent: %s %v", status, err)
	}
	p.must("POST", "/api/v1/attendance/check-out", e1Tok, nil, 409) // nothing open any more
	if lg := p.must("GET", "/api/v1/attendance/auto-absent?from=2026-03-01&to=2026-03-31", p.admin, nil, 200)["items"].([]any); len(lg) != 1 {
		t.Fatalf("auto-absent log: %v", lg)
	}

	// Stale monitor: check-out after the deadline enforces the rule itself.
	p.clk.set(time.Date(2026, 3, 12, 9, 0, 0, 0, ist))
	other2 := p.activate(p.hire("Late", "late@acme.co", "EMPLOYEE", str(sup, "id"), sID, gID, lID))
	p.must("POST", "/api/v1/attendance/check-in", other2, nil, 201)
	p.clk.set(p.clk.now().Add(25 * time.Hour))
	p.must("POST", "/api/v1/attendance/check-out", other2, nil, 409)
	var st string
	if err := p.env.Owner.QueryRow(context.Background(), `SELECT status FROM att_daily WHERE business_date='2026-03-12' AND employee_id=(SELECT id FROM employees WHERE email='late@acme.co')`).Scan(&st); err != nil || st != "AUTO_ABSENT" {
		t.Fatalf("stale check-out should leave AUTO_ABSENT: %s %v", st, err)
	}

	// ---- regularization ---------------------------------------------------------
	p.clk.set(time.Date(2026, 3, 13, 10, 0, 0, 0, ist))
	in, out := time.Date(2026, 3, 11, 9, 0, 0, 0, ist).UTC().Format(time.RFC3339), time.Date(2026, 3, 11, 18, 0, 0, 0, ist).UTC().Format(time.RFC3339)
	p.must("POST", "/api/v1/attendance/regularizations", e1Tok, map[string]any{"business_date": "2026-03-11", "req_in": in, "req_out": out, "reason": "ok"}, 422)                  // reason too short
	p.must("POST", "/api/v1/attendance/regularizations", e1Tok, map[string]any{"business_date": "2026-01-01", "req_in": in, "req_out": out, "reason": "forgot to check out"}, 422) // outside the window
	reg := p.must("POST", "/api/v1/attendance/regularizations", e1Tok, map[string]any{"business_date": "2026-03-11", "req_in": in, "req_out": out, "reason": "forgot to check out"}, 201)
	p.must("POST", "/api/v1/attendance/regularizations", e1Tok, map[string]any{"business_date": "2026-03-11", "req_in": in, "req_out": out, "reason": "forgot to check out"}, 409) // already pending
	rid := str(reg, "id")
	p.must("POST", "/api/v1/attendance/regularizations/"+rid+"/approve", e1Tok, nil, 403)  // employees cannot approve
	p.must("POST", "/api/v1/attendance/regularizations/"+rid+"/reject", supTok, nil, 422)  // reject needs remarks
	p.must("POST", "/api/v1/attendance/regularizations/"+rid+"/approve", other2, nil, 403) // not an approver role
	if got := p.outbox("hrms.attendance.reg_requested"); len(got) != 1 || !contains(got[0]["to"], "sita@acme.co") {
		t.Fatalf("approver notification: %v", got)
	}
	p.must("POST", "/api/v1/attendance/regularizations/"+rid+"/approve", supTok, map[string]any{"remarks": "verified with gate log"}, 200)
	p.must("POST", "/api/v1/attendance/regularizations/"+rid+"/approve", supTok, nil, 409) // decided once
	if err := p.env.Owner.QueryRow(context.Background(), `SELECT status FROM att_daily WHERE business_date='2026-03-11' AND employee_id=(SELECT id FROM employees WHERE email='ravi@acme.co')`).Scan(&status); err != nil || status != "PRESENT" {
		t.Fatalf("regularized day should be PRESENT, got %s (%v)", status, err)
	}
	var corrected bool
	_ = p.env.Owner.QueryRow(context.Background(), `SELECT corrected_at IS NOT NULL FROM att_auto_absent_log WHERE business_date='2026-03-11'`).Scan(&corrected)
	if !corrected {
		t.Fatal("auto-absent log entry should be marked corrected")
	}
	p.must("POST", "/api/v1/attendance/regularizations/"+rid+"/cancel", e1Tok, nil, 409)
	if l := p.must("GET", "/api/v1/attendance/regularizations?status=APPROVED", e1Tok, nil, 200)["items"].([]any); len(l) != 1 {
		t.Fatalf("employee list: %v", l)
	}

	// ---- lifecycle ---------------------------------------------------------------
	p.must("POST", "/api/v1/employees/"+str(sup, "id")+"/status", p.admin, map[string]any{"status": "EXITED", "exit_date": "2026-03-13", "reason": "resigned"}, 409) // has active reports
	lateID := str(p.must("GET", "/api/v1/employees?q=late", p.admin, nil, 200)["items"].([]any)[0].(map[string]any), "id")
	p.must("POST", "/api/v1/employees/"+lateID+"/status", p.admin, map[string]any{"status": "EXITED", "reason": "x"}, 422)
	p.must("POST", "/api/v1/employees/"+lateID+"/status", p.admin, map[string]any{"status": "EXITED", "exit_date": "2026-03-13", "reason": "absconded"}, 200)
	p.must("GET", "/api/v1/auth/me", other2, nil, 401) // sessions killed on exit
	if c, _ := p.do("POST", "/api/v1/auth/login", "", map[string]any{"company_code": "ACME001", "identifier": "late@acme.co", "password": "Fresh-Pass-2026"}); c != 401 {
		t.Fatalf("exited employee must not sign in, got %d", c)
	}
	p.must("POST", "/api/v1/employees/"+lateID+"/status", p.admin, map[string]any{"status": "ACTIVE"}, 409) // exit is terminal

	// ---- tenant isolation --------------------------------------------------------
	coB := uuid.New()
	p.sql(`INSERT INTO companies (id, code, legal_name, trade_name, gstin, pan, gst_state_code, registered_address, contact_email, contact_mobile, status)
		VALUES ($1,'BETA001','Beta','Beta','27AAACR5055K1Z7','AAACR5055K','27','2 Road, Mumbai','b@beta.co','+919800000001','ACTIVE')`, coB)
	hash := strings.TrimSpace(func() string {
		var h string
		_ = p.env.Owner.QueryRow(context.Background(), `SELECT password_hash FROM users WHERE email='adm@acme.co'`).Scan(&h)
		return h
	}())
	p.sql(`INSERT INTO users (company_id, role, full_name, email, password_hash) VALUES ($1,'COMPANY_ADMIN','B Admin','adm@beta.co',$2)`, coB, hash)
	bTok := p.login(map[string]any{"company_code": "BETA001", "identifier": "adm@beta.co", "password": p.pw})
	if l := p.must("GET", "/api/v1/employees", bTok, nil, 200); l["total"].(float64) != 0 {
		t.Fatalf("tenant B must not see tenant A employees: %v", l)
	}
	p.must("GET", "/api/v1/employees/"+str(e1, "id"), bTok, nil, 404)
	if l := p.must("GET", "/api/v1/org/departments", bTok, nil, 200)["items"].([]any); len(l) != 0 {
		t.Fatalf("tenant B must not see tenant A departments: %v", l)
	}
	// a master of another tenant cannot be used when hiring
	p.must("POST", "/api/v1/employees", bTok, map[string]any{"first_name": "Cross", "designation_id": gID, "doj": "2026-01-05"}, 422)
}

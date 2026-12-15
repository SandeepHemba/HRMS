//go:build integration

package e2e

import (
	"context"
	"testing"
	"time"
)

// The attendance notification engine against a real database: settings, shift/holiday/weekly-off awareness,
// per-cycle de-duplication and the delivery log.
func TestAttendanceNotificationEngine(t *testing.T) {
	p := newP2(t)
	ist := time.FixedZone("IST", 5*3600+1800)
	mk := func(path string, body map[string]any) string {
		return str(p.must("POST", "/api/v1/org/"+path, p.admin, body, 201), "id")
	}
	desg := mk("designations", map[string]any{"code": "OPR", "name": "Operator", "id_prefix": "OPR"})
	shift := mk("shifts", map[string]any{"code": "GEN", "name": "General", "start_time": "09:00", "end_time": "18:00"})
	sup := p.hire("Sita", "sita@acme.co", "SUPERVISOR", "", shift, desg, "")
	punctual := p.hire("Ravi", "ravi@acme.co", "EMPLOYEE", str(sup, "id"), shift, desg, "")
	late := p.hire("Late", "late@acme.co", "EMPLOYEE", str(sup, "id"), shift, desg, "")
	noShow := p.hire("Mina", "mina@acme.co", "EMPLOYEE", str(sup, "id"), shift, desg, "")
	supTok, punctualTok, lateTok := p.activate(sup), p.activate(punctual), p.activate(late)
	rules, logs, run := "/api/v1/attendance/admin/notifications/rules", "/api/v1/attendance/admin/notifications/logs", "/api/v1/attendance/admin/notifications/run"

	// ---- settings -----------------------------------------------------------------
	items := p.must("GET", rules, p.admin, nil, 200)["items"].([]any)
	if len(items) != 10 {
		t.Fatalf("every notification type is listed, got %d", len(items))
	}
	byType := map[string]map[string]any{}
	for _, it := range items {
		m := it.(map[string]any)
		byType[str(m, "type")] = m
	}
	if byType["LATE_ARRIVAL"]["enabled"] != true || byType["LATE_ARRIVAL"]["is_default"] != true || byType["CHECKIN_REMINDER"]["enabled"] != false {
		t.Fatalf("defaults: late alerts on, everything else off: %v %v", byType["LATE_ARRIVAL"], byType["CHECKIN_REMINDER"])
	}
	for _, tok := range []string{punctualTok, supTok} {
		p.must("GET", rules, tok, nil, 403)
		p.must("GET", logs, tok, nil, 403)
		p.must("POST", run, tok, nil, 403)
		p.must("PUT", rules+"/CHECKIN_REMINDER", tok, map[string]any{"enabled": false, "frequency": "DAILY"}, 403)
	}
	p.must("GET", logs, "", nil, 401)
	p.must("PUT", rules+"/NOPE", p.admin, map[string]any{"enabled": false, "frequency": "DAILY"}, 404)
	p.must("PUT", rules+"/CHECKIN_REMINDER", p.admin, map[string]any{"enabled": true, "frequency": "DAILY", "recipients": []string{}}, 422)
	p.must("PUT", rules+"/CHECKIN_REMINDER", p.admin, map[string]any{"enabled": true, "frequency": "MONTHLY", "recipients": []string{"EMPLOYEE"}}, 422)
	p.must("PUT", rules+"/SUPERVISOR_SUMMARY", p.admin, map[string]any{"enabled": true, "frequency": "DAILY", "send_time": "18:00", "recipients": []string{"EMPLOYEE"}}, 422)
	p.must("PUT", rules+"/SUPERVISOR_SUMMARY", p.admin, map[string]any{"enabled": true, "frequency": "DAILY", "send_time": "6pm", "recipients": []string{"SUPERVISOR"}}, 422)
	saved := p.must("PUT", rules+"/CHECKIN_REMINDER", p.admin, map[string]any{"enabled": true, "frequency": "DAILY", "offset_min": 15, "recipients": []string{"EMPLOYEE", "SUPERVISOR"}}, 200)
	if saved["enabled"] != true || saved["is_default"] != false || saved["offset_min"] != float64(15) {
		t.Fatalf("saved rule: %v", saved)
	}
	again := p.must("GET", rules, p.admin, nil, 200)["items"].([]any)
	for _, it := range again {
		if m := it.(map[string]any); str(m, "type") == "CHECKIN_REMINDER" && m["enabled"] != true {
			t.Fatalf("the setting persists: %v", m)
		}
	}
	if n := auditCount(p, "ATTENDANCE_NOTIFICATION_RULE_UPDATED"); n != 1 {
		t.Fatalf("the change is audited, got %d", n)
	}

	// ---- one working Tuesday -------------------------------------------------------
	punch := func(tok string, at time.Time) {
		p.clk.set(at)
		p.must("POST", "/api/v1/attendance/check-in", tok, nil, 201)
	}
	tue := time.Date(2026, 3, 10, 9, 0, 0, 0, ist)
	punch(supTok, tue)
	punch(punctualTok, tue)
	punch(lateTok, tue.Add(30*time.Minute)) // 30 minutes late
	// noShow never checks in; at 09:30 the reminder (shift start + 15 min) is due
	res := p.must("POST", run, p.admin, nil, 200)
	if res["queued"].(float64)+res["skipped"].(float64) != 4 { // late: employee + supervisor; no-show: employee + supervisor
		t.Fatalf("first pass: %v", res)
	}
	page := func(query string) ([]any, int) {
		out := p.must("GET", logs+query, p.admin, nil, 200)
		return out["items"].([]any), int(out["total"].(float64))
	}
	if _, n := page(""); n != 4 {
		t.Fatalf("4 log rows, got %d", n)
	}
	lateRows, n := page("?type=LATE_ARRIVAL")
	if n != 2 {
		t.Fatalf("late arrival goes to the employee and the supervisor, got %d", n)
	}
	roles := map[string]string{}
	for _, r := range lateRows {
		m := r.(map[string]any)
		roles[str(m, "recipient_role")] = str(m, "recipient_email")
		if str(m, "emp_code") != str(late, "emp_code") || str(m, "attendance_date") != "2026-03-10" || str(m, "channel") != "EMAIL" || str(m, "trigger_event") == "" || str(m, "subject") == "" {
			t.Fatalf("log row detail: %v", m)
		}
	}
	if roles["EMPLOYEE"] != "late@acme.co" || roles["SUPERVISOR"] != "sita@acme.co" {
		t.Fatalf("recipients: %v", roles)
	}
	ci, n := page("?type=CHECKIN_REMINDER")
	if n != 2 {
		t.Fatalf("only the employee who did not check in is reminded, got %d", n)
	}
	for _, r := range ci {
		if m := r.(map[string]any); str(m, "emp_code") != str(noShow, "emp_code") {
			t.Fatalf("reminded the wrong employee: %v", m)
		}
	}
	if _, n := page("?status=FAILED"); n != 0 {
		t.Fatalf("nothing failed: %d", n)
	}
	if _, n := page("?q=mina"); n != 2 {
		t.Fatalf("search by employee name, got %d", n)
	}
	if _, n := page("?q=sita@acme.co"); n != 2 { // the supervisor's copy of the late and the no-show alert
		t.Fatalf("search by recipient address, got %d", n)
	}
	if _, n := page("?from=2026-03-10&to=2026-03-10"); n != 4 {
		t.Fatalf("date range on the attendance date, got %d", n)
	}
	if _, n := page("?from=2026-03-11"); n != 0 {
		t.Fatalf("outside the range, got %d", n)
	}
	p.must("GET", logs+"?from=10-03-2026", p.admin, nil, 422)

	// ---- de-duplication ------------------------------------------------------------
	p.clk.set(tue.Add(3 * time.Hour))
	res = p.must("POST", run, p.admin, nil, 200)
	if res["queued"].(float64) != 0 || res["skipped"].(float64) != 0 || res["duplicates"].(float64) < 4 {
		t.Fatalf("a second pass sends nothing: %v", res)
	}
	if _, n := page(""); n != 4 {
		t.Fatalf("still 4 rows, got %d", n)
	}

	// ---- weekly off and holiday ------------------------------------------------------
	p.clk.set(time.Date(2026, 3, 15, 9, 30, 0, 0, ist)) // Sunday: the shift's weekly off
	p.must("POST", run, p.admin, nil, 200)
	p.must("POST", "/api/v1/leave/holidays", p.admin, map[string]any{"date": "2026-03-17", "name": "Festival"}, 201)
	p.clk.set(time.Date(2026, 3, 17, 9, 30, 0, 0, ist)) // Tuesday, but a public holiday
	p.must("POST", run, p.admin, nil, 200)
	if _, n := page(""); n != 4 {
		t.Fatalf("no reminders on a weekly off or a holiday, got %d rows", n)
	}
	p.clk.set(time.Date(2026, 3, 18, 9, 30, 0, 0, ist)) // an ordinary Wednesday: a new cycle
	p.must("POST", run, p.admin, nil, 200)
	// Tuesday's pair, plus four employees x (employee copy, supervisor copy); the supervisor has none above them, so that copy is SKIPPED.
	if _, n := page("?type=CHECKIN_REMINDER"); n != 2+8 {
		t.Fatalf("a new day starts a new cycle, got %d", n)
	}
	if _, n := page("?type=CHECKIN_REMINDER&status=SKIPPED"); n != 1 {
		t.Fatalf("the missing recipient is logged as skipped, got %d", n)
	}
}

func auditCount(p *p2, action string) (n int) {
	_ = p.env.Owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_logs WHERE company_id=$1 AND action=$2`, p.co, action).Scan(&n)
	return n
}

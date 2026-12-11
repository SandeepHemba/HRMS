//go:build integration

package e2e

import (
	"context"
	"testing"
	"time"
)

// Tier 3: company admin entry/override and the bulk client sheet (preview, idempotent commit).
func TestAdminAttendanceEntryAndBulkImport(t *testing.T) {
	p := newP2(t)
	ctx := context.Background()
	ist := time.FixedZone("IST", 5*3600+1800)

	desg := p.must("POST", "/api/v1/org/designations", p.admin, map[string]any{"code": "OPR", "name": "Operator", "id_prefix": "OPR"}, 201)
	shift := p.must("POST", "/api/v1/org/shifts", p.admin, map[string]any{"code": "GEN", "name": "General", "start_time": "09:00", "end_time": "18:00"}, 201)
	g, s := str(desg, "id"), str(shift, "id")
	sup := p.hire("Sita", "sita@acme.co", "SUPERVISOR", "", s, g, "")
	e1 := p.hire("Ravi", "ravi@acme.co", "EMPLOYEE", str(sup, "id"), s, g, "")
	e2 := p.hire("Mina", "mina@acme.co", "EMPLOYEE", "", s, g, "")
	supTok, e1Tok := p.activate(sup), p.activate(e1)
	e1ID, e1Code, e2Code := str(e1, "id"), str(e1, "emp_code"), str(e2, "emp_code")
	p.clk.set(time.Date(2026, 12, 10, 10, 0, 0, 0, ist))
	// DOJ of every hire is 2026-01-05 (see hire())

	entry := func(tok string, body map[string]any, want int) map[string]any {
		return p.must("PUT", "/api/v1/attendance/admin/entry", tok, body, want)
	}

	// ---- access ------------------------------------------------------------------
	body := map[string]any{"employee_id": e1ID, "business_date": "2026-02-02", "status": "PRESENT", "reason": "client timesheet"}
	entry(e1Tok, body, 403)
	entry(supTok, body, 403) // supervisors use the Tier 2 endpoints
	entry("", body, 401)

	// ---- unrestricted back-dating (> 45 days), override and history ---------------------
	r := entry(p.admin, body, 200)
	if r["action"] != "ADD" || r["day"].(map[string]any)["source"] != "ADMIN_OVERRIDE" {
		t.Fatalf("admin add: %v", r)
	}
	body["status"] = "HALF_DAY"
	body["reason"] = "corrected after client reconciliation"
	body["client_reference"] = "BATCH-9"
	r = entry(p.admin, body, 200)
	if r["action"] != "OVERRIDE" || r["day"].(map[string]any)["client_reference"] != "BATCH-9" {
		t.Fatalf("admin override: %v", r)
	}
	r = entry(p.admin, map[string]any{"employee_id": e1ID, "business_date": "2026-02-03", "status": "PRESENT", "reason": "timesheet",
		"in_time": "2026-02-03T09:00:00+05:30", "out_time": "2026-02-03T18:30:00+05:30"}, 200)
	if r["day"].(map[string]any)["worked_min"].(float64) != 570 {
		t.Fatalf("worked: %v", r)
	}
	// rejections
	entry(p.admin, map[string]any{"employee_id": e1ID, "business_date": "2026-12-11", "status": "PRESENT", "reason": "tomorrow"}, 422)
	entry(p.admin, map[string]any{"employee_id": e1ID, "business_date": "2026-01-04", "status": "PRESENT", "reason": "before joining"}, 422)
	entry(p.admin, map[string]any{"employee_id": e1ID, "business_date": "2026-02-02", "status": "PRESENT", "reason": "x"}, 422)
	entry(p.admin, map[string]any{"employee_id": e1ID, "business_date": "2026-02-02", "status": "LEAVE", "reason": "invalid status"}, 422)
	entry(p.admin, map[string]any{"employee_id": "7c1e5d0e-3b5a-4a63-9a3c-0f5f1f2a9b11", "business_date": "2026-02-02", "status": "PRESENT", "reason": "nobody"}, 404)

	var hist, aud, evs int
	_ = p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM att_daily_history WHERE employee_id=$1 AND new_source='ADMIN_OVERRIDE'`, e1ID).Scan(&hist)
	_ = p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE company_id=$1 AND action='ATTENDANCE_ADMIN_OVERRIDE'`, p.co).Scan(&aud)
	evs = len(p.outbox("hrms.attendance.overridden"))
	if hist != 3 || aud != 3 || evs != 3 {
		t.Fatalf("history=%d audit=%d events=%d", hist, aud, evs)
	}

	// ---- template ------------------------------------------------------------------------
	p.must("GET", "/api/v1/attendance/admin/import/template", supTok, nil, 403)

	// ---- bulk sheet: preview ------------------------------------------------------------
	sheet := "employee_id,date,status,in_time,out_time,client_reference,remarks\n" +
		e1Code + ",2026-03-02,PRESENT,09:00,18:00,TS-1,client timesheet\n" + // ADD
		e2Code + ",2026-03-02,ABSENT,,,TS-2,\n" + // ADD (batch reason)
		e1Code + ",2026-03-02,HALF_DAY,,,TS-3,dup\n" + // duplicate of row 1
		"NOPE99,2026-03-02,PRESENT,,,,x y z\n" + // unknown employee
		e1Code + ",2026-12-11,PRESENT,,,,future\n" + // future
		e1Code + ",2026-01-02,PRESENT,,,,before joining\n" + // before DOJ
		e1Code + ",2026-02-02,HALF_DAY,,,,existing day\n" + // UNCHANGED vs the admin entry above? status HALF_DAY, no times -> same
		e1Code + ",2026-03-04,WEEK_OFF,,,,weekly off\n" // ADD
	up := func(mode, reason string, data string, tok string) (int, map[string]any) {
		return p.uploadForm("/api/v1/attendance/admin/import?mode="+mode, tok, map[string]string{"reason": reason}, "sheet.csv", []byte(data))
	}
	if c, _ := up("preview", "x", sheet, supTok); c != 403 {
		t.Fatalf("supervisor import: %d", c)
	}
	if c, _ := up("preview", "x", "employee_id,date\n1,2\n", p.admin); c != 422 {
		t.Fatalf("missing column: %d", c)
	}
	if c, _ := up("bogus", "x", sheet, p.admin); c != 422 {
		t.Fatalf("bad mode: %d", c)
	}
	var before int
	_ = p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM att_daily`).Scan(&before)
	c, prev := up("preview", "Client batch 11", sheet, p.admin)
	if c != 200 || num(prev, "total") != 8 || num(prev, "valid") != 4 || num(prev, "invalid") != 4 || num(prev, "added") != 3 || num(prev, "unchanged") != 1 {
		t.Fatalf("preview: %d %v", c, prev)
	}
	rows := items(t, prev, "rows")
	if rows[2]["state"] != "ERROR" || rows[2]["errors"].(map[string]any)["date"] == nil {
		t.Fatalf("duplicate row: %v", rows[2])
	}
	if rows[3]["errors"].(map[string]any)["employee_id"] == nil || rows[4]["errors"].(map[string]any)["date"] == nil || rows[5]["errors"].(map[string]any)["date"] == nil {
		t.Fatalf("row errors: %v %v %v", rows[3], rows[4], rows[5])
	}
	if rows[6]["action"] != "UNCHANGED" || rows[0]["action"] != "ADD" {
		t.Fatalf("actions: %v %v", rows[6], rows[0])
	}
	var after int
	_ = p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM att_daily`).Scan(&after)
	var imp int
	_ = p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM att_daily_history WHERE new_source='CLIENT_IMPORT'`).Scan(&imp)
	if after != before || imp != 0 {
		t.Fatalf("preview must not write: days %d->%d, import history %d", before, after, imp)
	}

	// ---- commit and idempotent re-upload ----------------------------------------------------
	c, done := up("commit", "Client batch 11", sheet, p.admin)
	if c != 200 || num(done, "added") != 3 || num(done, "invalid") != 4 {
		t.Fatalf("commit: %d %v", c, done)
	}
	applied := 0
	for _, r := range items(t, done, "rows") {
		if r["applied"] == true {
			applied++
		}
	}
	if applied != 3 {
		t.Fatalf("applied rows: %d", applied)
	}
	var src, ref string
	var worked int
	if err := p.env.Owner.QueryRow(ctx, `SELECT source::text, client_reference, worked_min FROM att_daily WHERE employee_id=$1 AND business_date='2026-03-02'`, e1ID).Scan(&src, &ref, &worked); err != nil ||
		src != "CLIENT_IMPORT" || ref != "TS-1" || worked != 540 {
		t.Fatalf("imported day: %s %s %d %v", src, ref, worked, err)
	}
	_ = p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM att_daily_history WHERE new_source='CLIENT_IMPORT'`).Scan(&imp)
	_ = p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE company_id=$1 AND action IN ('ATTENDANCE_IMPORT','ATTENDANCE_BULK_IMPORT')`, p.co).Scan(&aud)
	evs = len(p.outbox("hrms.attendance.overridden"))
	if imp != 3 || aud != 4 || evs != 6 {
		t.Fatalf("import history=%d audit=%d events=%d", imp, aud, evs)
	}
	c, again := up("commit", "Client batch 11", sheet, p.admin)
	if c != 200 || num(again, "added") != 0 || num(again, "updated") != 0 || num(again, "unchanged") != 4 {
		t.Fatalf("re-upload must be a no-op: %d %v", c, again)
	}
	_ = p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM att_daily_history`).Scan(&hist)
	_ = p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE company_id=$1 AND action IN ('ATTENDANCE_IMPORT','ATTENDANCE_BULK_IMPORT')`, p.co).Scan(&aud)
	if hist != 6 || aud != 4 || len(p.outbox("hrms.attendance.overridden")) != 6 {
		t.Fatalf("re-upload wrote: history=%d audit=%d", hist, aud)
	}
	// a corrected line is an UPDATE of just that day
	fixed := "employee_id,date,status,remarks\n" + e1Code + ",2026-03-04,ABSENT,client corrected the sheet\n"
	if c, r := up("commit", "", fixed, p.admin); c != 200 || num(r, "updated") != 1 {
		t.Fatalf("correction: %d %v", c, r)
	}
	// size cap
	big := make([]byte, 2<<20+10)
	if c, _ := p.upload("/api/v1/attendance/admin/import?mode=preview", p.admin, "big.csv", big); c != 422 && c != 413 && c != 400 {
		t.Fatalf("oversized file: %d", c)
	}

	// the template and the employee's own view
	mine := p.must("GET", "/api/v1/attendance/me?from=2026-03-01&to=2026-03-31", e1Tok, nil, 200)["items"].([]any)
	if len(mine) != 2 {
		t.Fatalf("employee view: %v", mine)
	}
}

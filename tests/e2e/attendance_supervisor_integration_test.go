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

// Tier 2 of the attendance fallback: supervisors verify or enter the attendance of direct reports.
func TestSupervisorVerifyAndEntry(t *testing.T) {
	p := newP2(t)
	ctx := context.Background()
	ist := time.FixedZone("IST", 5*3600+1800)

	desg := p.must("POST", "/api/v1/org/designations", p.admin, map[string]any{"code": "OPR", "name": "Operator", "id_prefix": "OPR"}, 201)
	shift := p.must("POST", "/api/v1/org/shifts", p.admin, map[string]any{"code": "GEN", "name": "General", "start_time": "09:00", "end_time": "18:00"}, 201)
	g, s := str(desg, "id"), str(shift, "id")
	sup := p.hire("Sita", "sita@acme.co", "SUPERVISOR", "", s, g, "")
	sup2 := p.hire("Other", "other@acme.co", "SUPERVISOR", "", s, g, "")
	e1 := p.hire("Ravi", "ravi@acme.co", "EMPLOYEE", str(sup, "id"), s, g, "")
	e2 := p.hire("Mina", "mina@acme.co", "EMPLOYEE", str(sup2, "id"), s, g, "")
	supTok, sup2Tok, e1Tok := p.activate(sup), p.activate(sup2), p.activate(e1)
	e1ID, e2ID := str(e1, "id"), str(e2, "id")
	p.clk.set(time.Date(2026, 3, 10, 9, 0, 0, 0, ist))

	// an ordinary punch day for e1 on 2026-03-10
	s1 := p.must("POST", "/api/v1/attendance/check-in", e1Tok, nil, 201)
	p.sql(`UPDATE att_sessions SET check_in_at = check_in_at - interval '10 hours' WHERE id=$1`, s1["id"])
	p.clk.set(p.clk.now().Add(10 * time.Hour))
	p.must("POST", "/api/v1/attendance/check-out", e1Tok, nil, 200)

	verify := func(tok, emp, date, note string, want int) map[string]any {
		return p.must("POST", "/api/v1/attendance/team/verify", tok, map[string]any{"employee_id": emp, "business_date": date, "note": note}, want)
	}
	enter := func(tok, emp, date, status, reason string, extra map[string]any, want int) map[string]any {
		body := map[string]any{"employee_id": emp, "business_date": date, "status": status, "reason": reason}
		for k, v := range extra {
			body[k] = v
		}
		return p.must("PUT", "/api/v1/attendance/team/entry", tok, body, want)
	}

	// ---- access control --------------------------------------------------------
	verify(e1Tok, e1ID, "2026-03-10", "", 403)   // employees have no such permission
	verify(p.admin, e1ID, "2026-03-10", "", 403) // admin overrides arrive in step 3
	enter(e1Tok, e1ID, "2026-03-09", "PRESENT", "self entry attempt", nil, 403)
	verify(supTok, str(sup, "id"), "2026-03-10", "", 403) // not one's own day
	verify(supTok, e2ID, "2026-03-10", "", 404)           // another supervisor's report
	enter(supTok, e2ID, "2026-03-09", "PRESENT", "not my report", nil, 404)
	verify(sup2Tok, e1ID, "2026-03-10", "", 404)
	enter(sup2Tok, e1ID, "2026-03-09", "PRESENT", "not my report", nil, 404)
	p.must("POST", "/api/v1/attendance/team/verify", "", map[string]any{}, 401)

	// ---- verify a punch day: origin stays EMPLOYEE_PUNCH, verifier recorded -------
	v := verify(supTok, e1ID, "2026-03-10", "seen on CCTV", 200)
	if v["action"] != "VERIFY" {
		t.Fatalf("verify: %v", v)
	}
	day := v["day"].(map[string]any)
	if day["status"] != "PRESENT" || day["verification_note"] != "seen on CCTV" || day["verified_by"] == nil || day["verified_at"] == nil {
		t.Fatalf("verified day: %v", day)
	}
	if _, has := day["source"]; has {
		t.Fatalf("a verified punch keeps its EMPLOYEE_PUNCH origin (omitted from JSON): %v", day)
	}
	var src string
	_ = p.env.Owner.QueryRow(ctx, `SELECT source::text FROM att_daily WHERE employee_id=$1 AND business_date='2026-03-10'`, e1ID).Scan(&src)
	if src != "EMPLOYEE_PUNCH" {
		t.Fatalf("source after verify: %s", src)
	}
	verify(supTok, e1ID, "2026-03-04", "", 409) // no record that day: use an entry
	verify(supTok, e1ID, "2026-03-11", "", 422) // future

	// a later change of the verified punch day clears the stale verification; identical data keeps it
	tenant := tenantFor(p.co)
	d10, _ := time.Parse("2006-01-02", "2026-03-10")
	rewrite := func(status string) {
		if err := p.env.App.WithTenantTx(ctx, tenant, func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
			var cur db.AttDaily
			cur, err := q.GetAttDaily(ctx, db.GetAttDailyParams{EmployeeID: uuid.MustParse(e1ID), BusinessDate: d10})
			if err != nil {
				return err
			}
			return q.UpsertAttDaily(ctx, db.UpsertAttDailyParams{CompanyID: p.co, EmployeeID: cur.EmployeeID, BusinessDate: d10, Status: db.AttDayStatus(status),
				FirstIn: cur.FirstIn, LastOut: cur.LastOut, WorkedMin: cur.WorkedMin, LateMin: cur.LateMin})
		}); err != nil {
			t.Fatal(err)
		}
	}
	var by *string
	rewrite("PRESENT")
	_ = p.env.Owner.QueryRow(ctx, `SELECT verified_by::text FROM att_daily WHERE employee_id=$1 AND business_date='2026-03-10'`, e1ID).Scan(&by)
	if by == nil {
		t.Fatal("an unchanged recompute must keep the verification")
	}
	rewrite("HALF_DAY")
	_ = p.env.Owner.QueryRow(ctx, `SELECT verified_by::text FROM att_daily WHERE employee_id=$1 AND business_date='2026-03-10'`, e1ID).Scan(&by)
	if by != nil {
		t.Fatal("a changed recompute must clear the stale verification")
	}

	// ---- direct entry ----------------------------------------------------------------
	enter(supTok, e1ID, "2026-03-05", "ABSENT", "ok", nil, 422) // reason too short
	enter(supTok, e1ID, "2026-03-05", "LEAVE", "not a supervisor status", nil, 422)
	enter(supTok, e1ID, "2026-03-05", "PRESENT", "forgot to punch", map[string]any{"in_time": "2026-03-05T09:00:00+05:30"}, 422) // out missing
	r := enter(supTok, e1ID, "2026-03-05", "ABSENT", "unauthorised absence confirmed", nil, 200)
	if r["action"] != "ADD" || r["day"].(map[string]any)["source"] != "SUPERVISOR_ENTRY" {
		t.Fatalf("add: %v", r)
	}
	r = enter(supTok, e1ID, "2026-03-05", "PRESENT", "was on site; gate log attached", map[string]any{
		"in_time": "2026-03-05T09:05:00+05:30", "out_time": "2026-03-05T18:10:00+05:30", "client_reference": "GATE-42"}, 200)
	d := r["day"].(map[string]any)
	if r["action"] != "UPDATE" || d["status"] != "PRESENT" || d["worked_min"].(float64) != 545 || d["client_reference"] != "GATE-42" || d["verified_by"] == nil {
		t.Fatalf("update: %v", r)
	}
	enter(supTok, e1ID, "2026-03-07", "WEEK_OFF", "rotational week off", nil, 200)

	// ---- 45-day window (today = 2026-03-10) ----------------------------------------------
	enter(supTok, e1ID, "2026-01-24", "ABSENT", "exactly 45 days back", nil, 200)
	enter(supTok, e1ID, "2026-01-23", "ABSENT", "46 days back", nil, 422)
	enter(supTok, e1ID, "2026-03-11", "PRESENT", "tomorrow", nil, 422)
	enter(supTok, e1ID, "2026-01-04", "PRESENT", "before joining", nil, 422)

	// ---- history, audit and events -----------------------------------------------------------
	var hist int
	_ = p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM att_daily_history WHERE employee_id=$1`, e1ID).Scan(&hist)
	if hist != 5 { // verify, add, update, week-off, 45-day boundary
		t.Fatalf("history rows: %d", hist)
	}
	var upd, ver int
	_ = p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM att_daily_history WHERE employee_id=$1 AND business_date='2026-03-05' AND action IN ('ADD','UPDATE')`, e1ID).Scan(&upd)
	_ = p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM att_daily_history WHERE employee_id=$1 AND action='VERIFY' AND old_source='EMPLOYEE_PUNCH' AND new_source='EMPLOYEE_PUNCH'`, e1ID).Scan(&ver)
	if upd != 2 || ver != 1 {
		t.Fatalf("history shape: upd=%d ver=%d", upd, ver)
	}
	if got := p.outbox("hrms.attendance.verified"); len(got) != 1 || !contains(got[0]["to"], "ravi@acme.co") {
		t.Fatalf("verified events: %v", got)
	}
	if got := p.outbox("hrms.attendance.overridden"); len(got) != 4 {
		t.Fatalf("overridden events: %d", len(got))
	}
	var aud int
	_ = p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE company_id=$1 AND action IN ('ATTENDANCE_VERIFIED','ATTENDANCE_ADD','ATTENDANCE_UPDATE')`, p.co).Scan(&aud)
	if aud != 5 {
		t.Fatalf("audit rows: %d", aud)
	}

	// ---- what the employee sees, and the existing flows still work ------------------------------
	mine := p.must("GET", "/api/v1/attendance/me?from=2026-03-01&to=2026-03-31", e1Tok, nil, 200)["items"].([]any)
	if len(mine) != 3 {
		t.Fatalf("employee view: %v", mine)
	}
	if tm := p.must("GET", "/api/v1/attendance/team?from=2026-03-01&to=2026-03-31", supTok, nil, 200)["items"].([]any); len(tm) != 3 {
		t.Fatalf("team view: %v", tm)
	}
	if tm := p.must("GET", "/api/v1/attendance/team?from=2026-03-01&to=2026-03-31", sup2Tok, nil, 200)["items"].([]any); len(tm) != 0 {
		t.Fatalf("other supervisor must not see them: %v", tm)
	}
}

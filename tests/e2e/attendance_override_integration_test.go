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

// Step 1 of the 3-tier attendance fallback: provenance columns, WEEK_OFF, the append-only
// override history, and proof that punches / regularizations / leave never overwrite a
// supervisor-, client- or admin-verified day while ordinary punch days behave exactly as before.
func TestAttendanceOverrideFoundation(t *testing.T) {
	p := newP2(t)
	ctx := context.Background()
	ist := time.FixedZone("IST", 5*3600+1800)

	desg := p.must("POST", "/api/v1/org/designations", p.admin, map[string]any{"code": "OPR", "name": "Operator", "id_prefix": "OPR"}, 201)
	shift := p.must("POST", "/api/v1/org/shifts", p.admin, map[string]any{"code": "GEN", "name": "General", "start_time": "09:00", "end_time": "18:00"}, 201)
	e1 := p.hire("Ravi", "ravi@acme.co", "EMPLOYEE", "", str(shift, "id"), str(desg, "id"), "")
	tok := p.activate(e1)
	empID := uuid.MustParse(str(e1, "id"))
	tenant := tenantFor(p.co)
	day := func(s string) time.Time { d, _ := time.Parse("2006-01-02", s); return d }

	// ---- schema ---------------------------------------------------------------
	var n int
	if err := p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name='att_daily'
		AND column_name IN ('source','verified_by','verified_at','verification_note','client_reference')`).Scan(&n); err != nil || n != 5 {
		t.Fatalf("att_daily provenance columns: %d %v", n, err)
	}
	var weekOff bool
	if err := p.env.Owner.QueryRow(ctx, `SELECT 'WEEK_OFF' = ANY (enum_range(NULL::att_day_status)::text[])`).Scan(&weekOff); err != nil || !weekOff {
		t.Fatalf("WEEK_OFF status missing: %v %v", weekOff, err)
	}
	var def string
	_ = p.env.Owner.QueryRow(ctx, `SELECT column_default FROM information_schema.columns WHERE table_name='att_daily' AND column_name='source'`).Scan(&def)
	if def != "'EMPLOYEE_PUNCH'::att_source" {
		t.Fatalf("source default: %q", def)
	}
	// a manual day must name its verifier
	if _, err := p.env.Owner.Exec(ctx, `INSERT INTO att_daily (company_id, employee_id, business_date, status, source) VALUES ($1,$2,'2026-02-02','PRESENT','SUPERVISOR_ENTRY')`, p.co, empID); err == nil {
		t.Fatal("a manual day without verified_by/verified_at must be rejected")
	}

	// ---- an ordinary punch day is unchanged: EMPLOYEE_PUNCH, and the JSON carries no provenance ----
	p.clk.set(time.Date(2026, 3, 10, 9, 0, 0, 0, ist))
	s1 := p.must("POST", "/api/v1/attendance/check-in", tok, nil, 201)
	p.sql(`UPDATE att_sessions SET check_in_at = check_in_at - interval '10 hours' WHERE id=$1`, s1["id"])
	p.clk.set(p.clk.now().Add(10 * time.Hour))
	p.must("POST", "/api/v1/attendance/check-out", tok, nil, 200)
	days := p.must("GET", "/api/v1/attendance/me?from=2026-03-01&to=2026-03-31", tok, nil, 200)["items"].([]any)
	if len(days) != 1 {
		t.Fatalf("punch day: %v", days)
	}
	d0 := days[0].(map[string]any)
	if d0["status"] != "PRESENT" {
		t.Fatalf("punch day status: %v", d0)
	}
	for _, k := range []string{"source", "verified_by", "verified_at", "verification_note", "client_reference"} {
		if _, has := d0[k]; has {
			t.Fatalf("punch rows must not expose %s (additive contract): %v", k, d0)
		}
	}

	// ---- a verified manual day + its history, through the RLS-bound app role ----
	sup := uuid.New() // the verifying user (any user id; only the audit link matters here)
	manual := func(date, status, source string, ref *string) {
		t.Helper()
		note := "verified by supervisor on site"
		if err := p.env.App.WithTenantTx(ctx, tenant, func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
			if err := q.UpsertManualAttDaily(ctx, db.UpsertManualAttDailyParams{CompanyID: p.co, EmployeeID: empID, BusinessDate: day(date),
				Status: db.AttDayStatus(status), Source: db.AttSource(source), VerifiedBy: &sup, VerificationNote: &note, ClientReference: ref}); err != nil {
				return err
			}
			return q.InsertAttDailyHistory(ctx, db.InsertAttDailyHistoryParams{CompanyID: p.co, EmployeeID: empID, BusinessDate: day(date), Action: "ADD",
				NewStatus: db.AttDayStatus(status), NewSource: db.AttSource(source), Reason: note, ClientReference: ref, ActorID: sup})
		}); err != nil {
			t.Fatalf("manual %s %s: %v", date, status, err)
		}
	}
	manual("2026-03-12", "ABSENT", "SUPERVISOR_ENTRY", nil)
	ref := "CLIENT-77"
	manual("2026-03-08", "WEEK_OFF", "CLIENT_IMPORT", &ref)
	mine := p.must("GET", "/api/v1/attendance/me?from=2026-03-01&to=2026-03-31", tok, nil, 200)["items"].([]any)
	var seen int
	for _, it := range mine {
		m := it.(map[string]any)
		if m["business_date"] == "2026-03-08" && m["status"] == "WEEK_OFF" && m["source"] == "CLIENT_IMPORT" && m["client_reference"] == "CLIENT-77" && m["verified_by"] == sup.String() {
			seen++
		}
	}
	if seen != 1 {
		t.Fatalf("manual WEEK_OFF day must expose provenance: %v", mine)
	}

	// ---- punches never overwrite a verified day -----------------------------------
	p.clk.set(time.Date(2026, 3, 12, 9, 0, 0, 0, ist))
	s2 := p.must("POST", "/api/v1/attendance/check-in", tok, nil, 201)
	p.sql(`UPDATE att_sessions SET check_in_at = check_in_at - interval '10 hours' WHERE id=$1`, s2["id"])
	p.clk.set(p.clk.now().Add(10 * time.Hour))
	p.must("POST", "/api/v1/attendance/check-out", tok, nil, 200)
	var status, source string
	if err := p.env.Owner.QueryRow(ctx, `SELECT status::text, source::text FROM att_daily WHERE employee_id=$1 AND business_date='2026-03-12'`, empID).Scan(&status, &source); err != nil ||
		status != "ABSENT" || source != "SUPERVISOR_ENTRY" {
		t.Fatalf("check-out recompute overwrote a verified day: %s/%s %v", status, source, err)
	}

	// ---- regularization approval (admin) does not overwrite it either ---------------
	p.clk.set(time.Date(2026, 3, 13, 10, 0, 0, 0, ist))
	in, out := time.Date(2026, 3, 12, 9, 0, 0, 0, ist).UTC().Format(time.RFC3339), time.Date(2026, 3, 12, 18, 0, 0, 0, ist).UTC().Format(time.RFC3339)
	p.sql(`DELETE FROM att_sessions WHERE employee_id=$1 AND business_date='2026-03-12'`, empID) // free the slot for an overlap-free request
	reg := p.must("POST", "/api/v1/attendance/regularizations", tok, map[string]any{"business_date": "2026-03-12", "req_in": in, "req_out": out, "reason": "forgot to punch out"}, 201)
	p.must("POST", "/api/v1/attendance/regularizations/"+str(reg, "id")+"/approve", p.admin, map[string]any{"remarks": "ok"}, 200)
	if err := p.env.Owner.QueryRow(ctx, `SELECT status::text, source::text FROM att_daily WHERE employee_id=$1 AND business_date='2026-03-12'`, empID).Scan(&status, &source); err != nil ||
		status != "ABSENT" || source != "SUPERVISOR_ENTRY" {
		t.Fatalf("regularization recompute overwrote a verified day: %s/%s %v", status, source, err)
	}

	// ---- leave neither converts nor deletes a verified day --------------------------
	if err := p.env.App.WithTenantTx(ctx, tenant, func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
		if err := q.UpsertLeaveDaily(ctx, db.UpsertLeaveDailyParams{CompanyID: p.co, EmployeeID: empID, BusinessDate: day("2026-03-12")}); err != nil {
			return err
		}
		return q.DeleteLeaveDaily(ctx, db.DeleteLeaveDailyParams{EmployeeID: empID, BusinessDate: day("2026-03-12")})
	}); err != nil {
		t.Fatal(err)
	}
	if err := p.env.Owner.QueryRow(ctx, `SELECT status::text FROM att_daily WHERE employee_id=$1 AND business_date='2026-03-12'`, empID).Scan(&status); err != nil || status != "ABSENT" {
		t.Fatalf("leave touched a verified day: %s %v", status, err)
	}
	// ... while a plain punch day is still converted by leave exactly as before
	p.sql(`DELETE FROM att_daily WHERE employee_id=$1 AND business_date='2026-03-10'`, empID)
	p.sql(`INSERT INTO att_daily (company_id, employee_id, business_date, status, worked_min) VALUES ($1,$2,'2026-03-10','ABSENT',0)`, p.co, empID)
	if err := p.env.App.WithTenantTx(ctx, tenant, func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
		return q.UpsertLeaveDaily(ctx, db.UpsertLeaveDailyParams{CompanyID: p.co, EmployeeID: empID, BusinessDate: day("2026-03-10")})
	}); err != nil {
		t.Fatal(err)
	}
	if err := p.env.Owner.QueryRow(ctx, `SELECT status::text FROM att_daily WHERE employee_id=$1 AND business_date='2026-03-10'`, empID).Scan(&status); err != nil || status != "LEAVE" {
		t.Fatalf("leave must still convert a punch-derived absence: %s %v", status, err)
	}

	// ---- history: readable, append-only, tenant-isolated ------------------------------
	var hist int
	if err := p.env.App.WithTenantTx(ctx, tenant, func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
		rows, err := q.ListAttDailyHistory(ctx, db.ListAttDailyHistoryParams{EmployeeID: empID, FromDate: day("2026-03-01"), ToDate: day("2026-03-31")})
		hist = len(rows)
		return err
	}); err != nil || hist != 2 {
		t.Fatalf("history rows: %d %v", hist, err)
	}
	if _, err := p.env.App.Pool.Exec(ctx, `UPDATE att_daily_history SET reason = 'tampered'`); err == nil {
		t.Error("hrms_app must not be able to UPDATE the override history")
	}
	if _, err := p.env.App.Pool.Exec(ctx, `DELETE FROM att_daily_history`); err == nil {
		t.Error("hrms_app must not be able to DELETE the override history")
	}
	if _, err := p.env.Owner.Exec(ctx, `UPDATE att_daily_history SET reason = 'tampered'`); err == nil {
		t.Error("even the owner is blocked from rewriting history (immutable trigger)")
	}
	if _, err := p.env.Owner.Exec(ctx, `DELETE FROM att_daily_history`); err == nil {
		t.Error("even the owner is blocked from deleting history (immutable trigger)")
	}
	if _, err := p.env.Owner.Exec(ctx, `TRUNCATE att_daily_history`); err == nil {
		t.Error("TRUNCATE of the history must be blocked")
	}
	other := uuid.New()
	var foreign int
	if err := p.env.App.WithTenantTx(ctx, tenantFor(other), func(ctx context.Context, tx pgx.Tx, _ *db.Queries) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM att_daily_history`).Scan(&foreign)
	}); err != nil || foreign != 0 {
		t.Errorf("RLS leak on att_daily_history: %d (%v)", foreign, err)
	}
	if err := p.env.App.WithTenantTx(ctx, tenantFor(other), func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
		return q.InsertAttDailyHistory(ctx, db.InsertAttDailyHistoryParams{CompanyID: p.co, EmployeeID: empID, BusinessDate: day("2026-03-12"), Action: "ADD",
			NewStatus: "ABSENT", NewSource: "ADMIN_OVERRIDE", Reason: "cross tenant", ActorID: sup})
	}); err == nil {
		t.Error("a tenant must not write history for another company")
	}
}

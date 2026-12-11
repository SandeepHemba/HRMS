//go:build integration

package e2e

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/testutil"
)

// Step 4 of the attendance fallback: structured retro adjustments for verified/manual attendance edits made
// after a payroll cut-off, with the punch path into payroll_arrears left exactly as it was.
func TestRetroAttendanceFoundation(t *testing.T) {
	p := newP2(t)
	ctx := context.Background()
	desg := p.must("POST", "/api/v1/org/designations", p.admin, map[string]any{"code": "OPR", "name": "Operator", "id_prefix": "OPR"}, 201)
	shift := p.must("POST", "/api/v1/org/shifts", p.admin, map[string]any{"code": "GEN", "name": "General", "start_time": "09:00", "end_time": "18:00"}, 201)
	g, s := str(desg, "id"), str(shift, "id")
	e1 := uuid.MustParse(str(p.hire("Ravi", "", "EMPLOYEE", "", s, g, ""), "id"))
	e2 := uuid.MustParse(str(p.hire("Mina", "", "EMPLOYEE", "", s, g, ""), "id"))
	e3 := uuid.MustParse(str(p.hire("Anil", "", "EMPLOYEE", "", s, g, ""), "id"))
	tenant := tenantFor(p.co)
	verifier := uuid.New()
	d := func(s string) time.Time { x, _ := time.Parse("2006-01-02", s); return x }

	// March 2026: Sundays (weekly off) are the 1st, 8th, 15th, 22nd, 29th; the 17th is a public holiday.
	p.sql(`INSERT INTO holidays (company_id, holiday_date, name) VALUES ($1,'2026-03-17','Local festival')`, p.co)
	// baseline rows, written before any payroll run exists (so nothing is recorded)
	p.sql(`INSERT INTO att_daily (company_id, employee_id, business_date, status, worked_min) VALUES
		($1,$2,'2026-03-03','ABSENT',0), ($1,$2,'2026-03-04','PRESENT',540), ($1,$3,'2026-03-03','ABSENT',0)`, p.co, e1, e2)
	var runID uuid.UUID
	if err := p.env.Owner.QueryRow(ctx, `INSERT INTO payroll_runs (company_id, pay_month, pay_year, cutoff_start_date, cutoff_end_date, status)
		VALUES ($1,3,2026,'2026-03-01','2026-03-31','PAID') RETURNING id`, p.co).Scan(&runID); err != nil {
		t.Fatal(err)
	}

	manual := func(emp uuid.UUID, date, status, source string) {
		t.Helper()
		note := "verified"
		if err := p.env.App.WithTenantTx(ctx, tenant, func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
			return q.UpsertManualAttDaily(ctx, db.UpsertManualAttDailyParams{CompanyID: p.co, EmployeeID: emp, BusinessDate: d(date),
				Status: db.AttDayStatus(status), Source: db.AttSource(source), VerifiedBy: &verifier, VerificationNote: &note})
		}); err != nil {
			t.Fatalf("manual %s %s: %v", date, status, err)
		}
	}
	type adj struct {
		n      int
		status string
		delta  float64
		dates  int
	}
	state := func(emp uuid.UUID) adj {
		t.Helper()
		var a adj
		_ = p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM payroll_retro_adjustments WHERE employee_id=$1`, emp).Scan(&a.n)
		_ = p.env.Owner.QueryRow(ctx, `SELECT COALESCE(max(status),''), COALESCE(sum(payable_days_delta),0)::float8, COALESCE(sum(dates_count),0)::int
			FROM payroll_retro_adjustments WHERE employee_id=$1`, emp).Scan(&a.status, &a.delta, &a.dates)
		return a
	}
	arrears := func(emp uuid.UUID) (n int, lop float64) {
		_ = p.env.Owner.QueryRow(ctx, `SELECT count(*), COALESCE(sum(lop_delta),0)::float8 FROM payroll_arrears WHERE employee_id=$1`, emp).Scan(&n, &lop)
		return
	}
	if (state(e1) != adj{}) {
		t.Fatalf("rows written before the run must record nothing: %+v", state(e1))
	}

	// ---- verified sources route to retro adjustments, never to payroll_arrears ---------
	manual(e1, "2026-03-03", "PRESENT", "SUPERVISOR_ENTRY") // ABSENT -> PRESENT: +1 payable day
	if got := state(e1); got != (adj{1, "PENDING", 1, 1}) {
		t.Fatalf("absent->present: %+v", got)
	}
	if n, _ := arrears(e1); n != 0 {
		t.Fatalf("verified edits must not use the legacy arrears path: %d", n)
	}
	var oldS, newS, src string
	var orig, now float64
	var by *uuid.UUID
	_ = p.env.Owner.QueryRow(ctx, `SELECT old_status, new_status, source, orig_lop::float8, new_lop::float8, verified_by FROM payroll_retro_adjustment_days WHERE employee_id=$1 AND business_date='2026-03-03'`, e1).
		Scan(&oldS, &newS, &src, &orig, &now, &by)
	if oldS != "ABSENT" || newS != "PRESENT" || src != "SUPERVISOR_ENTRY" || orig != 1 || now != 0 || by == nil || *by != verifier {
		t.Fatalf("day evidence: %s %s %s %v %v %v", oldS, newS, src, orig, now, by)
	}
	var runOf uuid.UUID
	var sm, sy int
	_ = p.env.Owner.QueryRow(ctx, `SELECT run_id, source_month, source_year FROM payroll_retro_adjustments WHERE employee_id=$1`, e1).Scan(&runOf, &sm, &sy)
	if runOf != runID || sm != 3 || sy != 2026 {
		t.Fatalf("adjustment must link to the source run: %v %d/%d", runOf, sm, sy)
	}

	// ---- repeat edits net out cleanly, never paid twice ------------------------------------
	manual(e1, "2026-03-03", "ABSENT", "ADMIN_OVERRIDE") // back to what was paid: nets to zero
	if got := state(e1); got != (adj{1, "VOID", 0, 0}) {
		t.Fatalf("revert must void the adjustment: %+v", got)
	}
	manual(e1, "2026-03-03", "PRESENT", "ADMIN_OVERRIDE") // and again: the same single adjustment reopens at +1, not +2
	manual(e1, "2026-03-03", "PRESENT", "ADMIN_OVERRIDE") // identical repeat: no change
	if got := state(e1); got != (adj{1, "PENDING", 1, 1}) {
		t.Fatalf("repeat edits must not double-count: %+v", got)
	}
	manual(e1, "2026-03-04", "HALF_DAY", "CLIENT_IMPORT") // PRESENT -> HALF_DAY: -0.5
	if got := state(e1); got != (adj{1, "PENDING", 0.5, 2}) {
		t.Fatalf("half day: %+v", got)
	}

	// ---- late inserts: weekly off / holiday must not create a delta -------------------------
	manual(e3, "2026-03-08", "WEEK_OFF", "CLIENT_IMPORT")   // Sunday: payroll counted no LOP, still none
	manual(e3, "2026-03-15", "PRESENT", "SUPERVISOR_ENTRY") // worked on a weekly off: nothing was deducted, nothing to add
	manual(e3, "2026-03-17", "WEEK_OFF", "ADMIN_OVERRIDE")  // public holiday
	manual(e3, "2026-03-20", "ABSENT", "SUPERVISOR_ENTRY")  // a missing working day was already counted as LOP
	if got := state(e3); got.n != 0 {
		t.Fatalf("week-off/holiday/absent late inserts must create no adjustment: %+v", got)
	}
	// ... while a genuinely missing working day that is now PRESENT pays one day
	manual(e1, "2026-03-18", "PRESENT", "CLIENT_IMPORT")   // +1
	manual(e1, "2026-03-19", "WEEK_OFF", "ADMIN_OVERRIDE") // a working day payroll deducted is now a week off: +1
	manual(e1, "2026-03-08", "WEEK_OFF", "CLIENT_IMPORT")  // zero-delta evidence row inside the open adjustment
	if got := state(e1); got != (adj{1, "PENDING", 2.5, 4}) {
		t.Fatalf("accumulated adjustment: %+v", got)
	}
	var zero int
	_ = p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM payroll_retro_adjustment_days WHERE employee_id=$1 AND payable_delta=0`, e1).Scan(&zero)
	if zero != 1 {
		t.Fatalf("zero-delta rows: %d", zero)
	}

	// ---- punch path is untouched (legacy arrears) ---------------------------------------------
	if err := p.env.App.WithTenantTx(ctx, tenant, func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
		return q.UpsertAttDaily(ctx, db.UpsertAttDailyParams{CompanyID: p.co, EmployeeID: e2, BusinessDate: d("2026-03-03"), Status: "PRESENT", WorkedMin: 540})
	}); err != nil {
		t.Fatal(err)
	}
	if n, lop := arrears(e2); n != 1 || lop != -1 {
		t.Fatalf("a punch change after cut-off still queues a legacy arrear: n=%d lop=%v", n, lop)
	}
	if got := state(e2); got.n != 0 {
		t.Fatalf("a punch change must not create a retro adjustment: %+v", got)
	}

	// ---- only PROCESSED/LOCKED/PAID cut-off windows record anything --------------------------------
	manual(e2, "2026-04-03", "PRESENT", "SUPERVISOR_ENTRY") // no run for April
	p.sql(`INSERT INTO payroll_runs (company_id, pay_month, pay_year, cutoff_start_date, cutoff_end_date, status) VALUES ($1,4,2026,'2026-04-01','2026-04-30','DRAFT')`, p.co)
	manual(e2, "2026-04-06", "ABSENT", "SUPERVISOR_ENTRY")
	if got := state(e2); got.n != 0 {
		t.Fatalf("no run / DRAFT run: payable days flow naturally, nothing to adjust: %+v", got)
	}
	p.sql(`UPDATE payroll_runs SET status='PROCESSED' WHERE pay_month=4 AND company_id=$1`, p.co)
	manual(e2, "2026-04-07", "PRESENT", "SUPERVISOR_ENTRY") // missing working day -> present: +1
	if got := state(e2); got != (adj{1, "PENDING", 1, 1}) {
		t.Fatalf("a PROCESSED window is post-payroll: %+v", got)
	}
	// outside the employee's service nothing can change pay
	manual(e2, "2026-04-05", "PRESENT", "SUPERVISOR_ENTRY") // Sunday: no delta
	p.sql(`UPDATE employees SET exit_date='2026-04-10', status='EXITED' WHERE id=$1`, e2)
	manual(e2, "2026-04-20", "PRESENT", "SUPERVISOR_ENTRY") // after exit
	if got := state(e2); got != (adj{1, "PENDING", 1, 1}) {
		t.Fatalf("after exit: %+v", got)
	}

	// ---- payment ledger ---------------------------------------------------------------------------------
	var adjID uuid.UUID
	_ = p.env.Owner.QueryRow(ctx, `SELECT id FROM payroll_retro_adjustments WHERE employee_id=$1`, e1).Scan(&adjID)
	var payID uuid.UUID
	if err := p.env.Owner.QueryRow(ctx, `INSERT INTO payroll_payment_records (company_id, employee_id, kind, retro_adjustment_id, amount_paise)
		VALUES ($1,$2,'OFF_CYCLE_RETRO',$3,416700) RETURNING id`, p.co, e1, adjID).Scan(&payID); err != nil {
		t.Fatalf("pending payment: %v", err)
	}
	for name, q := range map[string]string{
		"regular without run":      `INSERT INTO payroll_payment_records (company_id, employee_id, kind, amount_paise) VALUES ($1,$2,'REGULAR_RUN',100)`,
		"retro without adjustment": `INSERT INTO payroll_payment_records (company_id, employee_id, kind, amount_paise) VALUES ($1,$2,'OFF_CYCLE_RETRO',100)`,
		"zero amount":              `INSERT INTO payroll_payment_records (company_id, employee_id, kind, run_id, amount_paise) VALUES ($1,$2,'REGULAR_RUN',` + "'" + runID.String() + "'" + `,0)`,
		"paid without reference":   `INSERT INTO payroll_payment_records (company_id, employee_id, kind, run_id, amount_paise, status) VALUES ($1,$2,'REGULAR_RUN',` + "'" + runID.String() + "'" + `,100,'PAID')`,
	} {
		if _, err := p.env.Owner.Exec(ctx, q, p.co, e1); err == nil {
			t.Errorf("%s must be rejected", name)
		}
	}
	if _, err := p.env.Owner.Exec(ctx, `UPDATE payroll_payment_records SET amount_paise = 1 WHERE id=$1`, payID); err == nil {
		t.Error("the amount of a payment record is fixed")
	}
	if _, err := p.env.Owner.Exec(ctx, `UPDATE payroll_payment_records SET status='PAID', payment_mode='NEFT', payment_reference='UTR123', paid_on='2026-04-15' WHERE id=$1`, payID); err != nil {
		t.Fatalf("PENDING -> PAID: %v", err)
	}
	if _, err := p.env.Owner.Exec(ctx, `UPDATE payroll_payment_records SET payment_reference='CHANGED' WHERE id=$1`, payID); err == nil {
		t.Error("a PAID record is immutable")
	}
	if _, err := p.env.Owner.Exec(ctx, `DELETE FROM payroll_payment_records WHERE id=$1`, payID); err == nil {
		t.Error("payment records are permanent")
	}
	if _, err := p.env.App.Pool.Exec(ctx, `DELETE FROM payroll_payment_records`); err == nil {
		t.Error("hrms_app has no DELETE on payment records")
	}
	if _, err := p.env.App.Pool.Exec(ctx, `DELETE FROM payroll_retro_adjustments`); err == nil {
		t.Error("hrms_app has no DELETE on adjustments")
	}

	// ---- RLS ---------------------------------------------------------------------------------------------------
	other := uuid.New()
	for _, tbl := range []string{"payroll_retro_adjustments", "payroll_retro_adjustment_days", "payroll_payment_records"} {
		var foreign int
		if err := p.env.App.WithTenantTx(ctx, tenantFor(other), func(ctx context.Context, tx pgx.Tx, _ *db.Queries) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM `+tbl).Scan(&foreign)
		}); err != nil || foreign != 0 {
			t.Errorf("RLS leak on %s: %d (%v)", tbl, foreign, err)
		}
		var mine int
		_ = p.env.App.WithTenantTx(ctx, tenant, func(ctx context.Context, tx pgx.Tx, _ *db.Queries) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM `+tbl).Scan(&mine)
		})
		if mine == 0 {
			t.Errorf("%s: the owning tenant must see its rows", tbl)
		}
	}
	if err := p.env.App.WithTenantTx(ctx, tenantFor(other), func(ctx context.Context, tx pgx.Tx, _ *db.Queries) error {
		_, err := tx.Exec(ctx, `INSERT INTO payroll_retro_adjustments (company_id, employee_id, run_id, source_month, source_year) VALUES ($1,$2,$3,3,2026)`, p.co, e1, runID)
		return err
	}); err == nil {
		t.Error("a tenant must not write adjustments for another company")
	}

	// ---- down migration restores the legacy trigger; up re-applies it --------------------------------------------
	root := testutil.RepoRoot(t)
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(root, "services", "hrms-payroll", "migrations", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, f := range []string{"000006_retro_disbursement.down.sql", "000005_retro_pricing.down.sql", "000004_retro_attendance.down.sql"} { // newest first, as the migrator does
		if _, err := p.env.Owner.Exec(ctx, read(f)); err != nil {
			t.Fatalf("down %s: %v", f, err)
		}
	}
	var objs int
	_ = p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_name IN ('payroll_retro_adjustments','payroll_retro_adjustment_days','payroll_payment_records')`).Scan(&objs)
	if objs != 0 {
		t.Fatalf("down left %d tables", objs)
	}
	manual(e3, "2026-03-25", "PRESENT", "SUPERVISOR_ENTRY") // legacy function again: a verified insert takes the arrears path
	if n, _ := arrears(e3); n != 1 {
		t.Fatalf("after down the original trigger is back: %d arrears", n)
	}
	for _, f := range []string{"000004_retro_attendance.up.sql", "000005_retro_pricing.up.sql", "000006_retro_disbursement.up.sql"} {
		if _, err := p.env.Owner.Exec(ctx, read(f)); err != nil {
			t.Fatalf("up again %s: %v", f, err)
		}
	}
	manual(e3, "2026-03-26", "PRESENT", "SUPERVISOR_ENTRY")
	if got := state(e3); got != (adj{1, "PENDING", 1, 1}) {
		t.Fatalf("after re-applying up: %+v", got)
	}
}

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

// Step 6: paying missed salary, either with the next regular run (itemised line, PAID when the run is marked PAID)
// or off-cycle with a permanent payment record.
func TestRetroDisbursement(t *testing.T) {
	p := newP2(t)
	ctx := context.Background()
	ist := time.FixedZone("IST", 5*3600+1800)
	p.clk.set(time.Date(2026, 12, 5, 10, 0, 0, 0, ist))
	const base = "/api/v1/admin/payroll"

	desg := p.must("POST", "/api/v1/org/designations", p.admin, map[string]any{"code": "ENG", "name": "Engineer", "id_prefix": "ENG"}, 201)
	shift := p.must("POST", "/api/v1/org/shifts", p.admin, map[string]any{"code": "GEN", "name": "General", "start_time": "09:00", "end_time": "18:00"}, 201)
	ravi := uuid.MustParse(str(p.hire("Ravi", "ravi@acme.co", "EMPLOYEE", "", str(shift, "id"), str(desg, "id"), ""), "id"))
	mina := uuid.MustParse(str(p.hire("Mina", "mina@acme.co", "EMPLOYEE", "", str(shift, "id"), str(desg, "id"), ""), "id"))
	p.must("GET", base+"/settings", p.admin, nil, 200)
	p.must("PUT", base+"/settings", p.admin, map[string]any{"days_basis": "FIXED_30", "rounding_mode": "NEAREST_RUPEE", "attendance_cutoff_day": 31, "default_tax_regime": "NEW"}, 200)
	for _, e := range []uuid.UUID{ravi, mina} {
		p.must("POST", base+"/employees/"+e.String()+"/structure", p.admin, map[string]any{"effective_from": "2026-01-05", "components": []any{
			map[string]any{"head_code": "BASIC", "amount_paise": 3000000}, map[string]any{"head_code": "HRA"}, map[string]any{"head_code": "SPL_ALLOW", "amount_paise": 800000}}}, 201)
		for m, last := range map[int]int{11: 30, 12: 31} {
			for d := 1; d <= last; d++ {
				day := time.Date(2026, time.Month(m), d, 0, 0, 0, 0, time.UTC)
				if day.Weekday() == time.Sunday {
					continue
				}
				status := "PRESENT"
				if m == 11 && (d == 10 || d == 11) {
					status = "ABSENT"
				}
				p.sql(`INSERT INTO att_daily (company_id, employee_id, business_date, status, worked_min) VALUES ($1,$2,$3,$4::att_day_status,480)`, p.co, e, day, status)
			}
		}
	}

	// ---- November: the existing flow, with MarkPaid called exactly as before (no body) --------------
	nov := p.must("POST", base+"/runs", p.admin, map[string]any{"month": 11, "year": 2026}, 201)
	novID := str(nov["run"].(map[string]any), "id")
	p.must("POST", base+"/runs/"+novID+"/process", p.admin, nil, 200)
	p.must("POST", base+"/runs/"+novID+"/lock", p.admin, nil, 200)
	p.must("POST", base+"/runs/"+novID+"/mark-paid", p.admin, nil, 200)
	var n int
	var mode, ref string
	if err := p.env.Owner.QueryRow(ctx, `SELECT count(*), min(payment_mode), min(payment_reference) FROM payroll_payment_records WHERE run_id=$1 AND kind='REGULAR_RUN' AND status='PAID'`, novID).Scan(&n, &mode, &ref); err != nil {
		t.Fatal(err)
	}
	if n != 2 || mode != "BANK_TRANSFER" || ref != "PAYROLL-2026-11" {
		t.Fatalf("mark-paid without a body must keep working and record the payslips: n=%d %s %s", n, mode, ref)
	}

	verifier := uuid.New()
	manual := func(emp uuid.UUID, date string) {
		t.Helper()
		day, _ := time.Parse("2006-01-02", date)
		note := "verified"
		if err := p.env.App.WithTenantTx(ctx, tenantFor(p.co), func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
			return q.UpsertManualAttDaily(ctx, db.UpsertManualAttDailyParams{CompanyID: p.co, EmployeeID: emp, BusinessDate: day,
				Status: db.AttDayStatus("PRESENT"), Source: db.AttSource("SUPERVISOR_ENTRY"), VerifiedBy: &verifier, VerificationNote: &note})
		}); err != nil {
			t.Fatal(err)
		}
	}
	manual(ravi, "2026-11-10")
	manual(mina, "2026-11-10")
	manual(mina, "2026-11-11")
	byEmp := map[uuid.UUID]map[string]any{}
	for _, a := range items(t, p.must("GET", base+"/retro-adjustments", p.admin, nil, 200), "items") {
		byEmp[uuid.MustParse(str(a, "employee_id"))] = a
	}
	rAdj, mAdj := str(byEmp[ravi], "id"), str(byEmp[mina], "id")
	if num(byEmp[ravi], "gross_paise") != 166600 || num(byEmp[mina], "gross_paise") != 333300 {
		t.Fatalf("pricing: %v %v", byEmp[ravi], byEmp[mina])
	}

	// ---- Mode B: off-cycle payout for Mina -----------------------------------------------------
	pay := base + "/retro-adjustments/" + mAdj + "/pay-off-cycle"
	p.must("POST", pay, p.admin, map[string]any{}, 422)
	p.must("POST", pay, p.admin, map[string]any{"payment_mode": "NEFT", "payment_reference": "UTR1", "paid_on": "2026-12-20"}, 422) // future
	p.must("POST", pay, p.admin, map[string]any{"payment_mode": "BARTER", "payment_reference": "UTR1", "paid_on": "2026-12-04"}, 422)
	if st := str(p.must("GET", base+"/retro-adjustments/"+mAdj, p.admin, nil, 200), "status"); st != "PENDING" {
		t.Fatalf("rejected payouts must change nothing: %s", st)
	}
	paid := p.must("POST", pay, p.admin, map[string]any{"payment_mode": "NEFT", "payment_reference": "UTR20261204", "paid_on": "2026-12-04", "note": "settled by NEFT"}, 200)
	if paid["status"] != "PAID" {
		t.Fatalf("off-cycle: %v", paid)
	}
	var kind, pmode, pref, pstatus string
	var amount int64
	var paidOn time.Time
	var payID uuid.UUID
	if err := p.env.Owner.QueryRow(ctx, `SELECT id, kind, amount_paise, payment_mode, payment_reference, paid_on, status FROM payroll_payment_records WHERE retro_adjustment_id=$1`, mAdj).
		Scan(&payID, &kind, &amount, &pmode, &pref, &paidOn, &pstatus); err != nil {
		t.Fatal(err)
	}
	if kind != "OFF_CYCLE_RETRO" || amount != num(byEmp[mina], "net_paise") || amount <= 0 || pmode != "NEFT" || pref != "UTR20261204" || paidOn.Format("2006-01-02") != "2026-12-04" || pstatus != "PAID" {
		t.Fatalf("payment record: %s %d %s %s %s %s", kind, amount, pmode, pref, paidOn, pstatus)
	}
	var linked uuid.UUID
	var paidBy *uuid.UUID
	_ = p.env.Owner.QueryRow(ctx, `SELECT payment_record_id, paid_by FROM payroll_retro_adjustments WHERE id=$1`, mAdj).Scan(&linked, &paidBy)
	if linked != payID || paidBy == nil {
		t.Fatalf("the adjustment links its payment and the payer: %v %v", linked, paidBy)
	}
	p.must("POST", pay, p.admin, map[string]any{"payment_mode": "NEFT", "payment_reference": "UTR20261204", "paid_on": "2026-12-04"}, 409) // duplicate
	p.must("POST", base+"/retro-adjustments/"+mAdj+"/reprice", p.admin, nil, 409)
	if _, err := p.env.Owner.Exec(ctx, `UPDATE payroll_payment_records SET payment_reference='X' WHERE id=$1`, payID); err == nil {
		t.Error("an off-cycle payment record is immutable")
	}
	if _, err := p.env.Owner.Exec(ctx, `UPDATE payroll_retro_adjustments SET gross_paise=1 WHERE id=$1`, mAdj); err == nil {
		t.Error("a PAID adjustment is immutable")
	}
	if n := len(p.outbox("hrms.retropay.paid")); n != 1 {
		t.Fatalf("one paid event so far: %d", n)
	}
	if p.auditCount("PAYROLL_RETRO_PAID_OFF_CYCLE") != 1 {
		t.Fatal("the payout is audited")
	}

	// ---- Mode A: queue Ravi's adjustment for the next regular run ---------------------------------
	p.must("POST", base+"/retro-adjustments/queue", p.admin, map[string]any{"ids": []string{}}, 422)
	p.must("POST", base+"/retro-adjustments/queue", p.admin, map[string]any{"ids": []string{mAdj}}, 409) // already paid
	q := p.must("POST", base+"/retro-adjustments/queue", p.admin, map[string]any{"ids": []string{rAdj}}, 200)
	if qi := items(t, q, "items"); len(qi) != 1 || qi[0]["status"] != "QUEUED_NEXT_RUN" || num(qi[0], "gross_paise") != 166600 {
		t.Fatalf("queued: %v", q)
	}
	p.must("POST", base+"/retro-adjustments/"+rAdj+"/pay-off-cycle", p.admin, map[string]any{"payment_mode": "NEFT", "payment_reference": "UTR9", "paid_on": "2026-12-04"}, 409)
	p.must("POST", base+"/retro-adjustments/queue", p.admin, map[string]any{"ids": []string{rAdj}}, 409) // twice
	if len(p.outbox("hrms.retropay.queued")) != 1 || p.auditCount("PAYROLL_RETRO_QUEUED") != 1 {
		t.Fatal("queueing writes an event and an audit row")
	}
	// it can be taken back, and queued again
	p.must("POST", base+"/retro-adjustments/"+rAdj+"/unqueue", p.admin, nil, 200)
	p.must("POST", base+"/retro-adjustments/queue", p.admin, map[string]any{"ids": []string{rAdj}}, 200)

	// ---- December regular run: the itemised line, once, however often the draft is rebuilt ----------------
	missedLines := func(runID string) (lines int, amount int64, name string, rItem, mItem map[string]any) {
		t.Helper()
		det := p.must("GET", base+"/runs/"+runID+"?lines=true", p.admin, nil, 200)
		for _, it := range items(t, det, "items") {
			if it["employee_id"] == ravi.String() {
				rItem = it
			}
			if it["employee_id"] == mina.String() {
				mItem = it
			}
		}
		for _, l := range rItem["lines"].([]any) {
			m := l.(map[string]any)
			if m["code"] == "MISSED_ATT_PAY" {
				lines++
				amount += num(m, "amount_paise")
				name = str(m, "name")
			}
		}
		return
	}
	dec := p.must("POST", base+"/runs", p.admin, map[string]any{"month": 12, "year": 2026}, 201)
	decID := str(dec["run"].(map[string]any), "id")
	for i := 0; i < 3; i++ { // recalculating the draft must neither double-apply nor lose it
		lines, amount, name, rv, mv := missedLines(decID)
		if lines != 1 || amount != 166600 || name != "Missed Attendance Pay (Nov 2026)" {
			t.Fatalf("draft #%d: %d lines, %d, %q", i, lines, amount, name)
		}
		if num(rv, "gross_paise")-num(mv, "gross_paise") != 166600 || num(rv, "net_paise")-num(mv, "net_paise") != 166600 {
			t.Fatalf("the line moves gross and net by exactly the adjustment: %v vs %v", rv["net_paise"], mv["net_paise"])
		}
		var applied *uuid.UUID
		_ = p.env.Owner.QueryRow(ctx, `SELECT applied_run_id FROM payroll_retro_adjustments WHERE id=$1`, rAdj).Scan(&applied)
		if applied == nil || applied.String() != decID {
			t.Fatalf("the adjustment is linked to the draft run: %v", applied)
		}
		if i < 2 {
			p.must("POST", base+"/runs", p.admin, map[string]any{"month": 12, "year": 2026}, 201)
		}
	}
	// heads cannot be removed under an open run
	for _, h := range items(t, p.must("GET", base+"/heads", p.admin, nil, 200), "items") {
		if str(h, "code") == "BONUS" {
			p.must("DELETE", base+"/heads/"+str(h, "id"), p.admin, nil, 409)
		}
	}
	// a DRAFT run gives the adjustment back and is recalculated without it
	p.must("POST", base+"/retro-adjustments/"+rAdj+"/unqueue", p.admin, nil, 200)
	if lines, _, _, _, _ := missedLines(decID); lines != 0 {
		t.Fatalf("the draft must be recalculated without the unqueued adjustment: %d line(s)", lines)
	}
	p.must("POST", base+"/retro-adjustments/queue", p.admin, map[string]any{"ids": []string{rAdj}}, 200)
	p.must("POST", base+"/runs", p.admin, map[string]any{"month": 12, "year": 2026}, 201)
	if lines, amount, _, _, _ := missedLines(decID); lines != 1 || amount != 166600 {
		t.Fatalf("queued again, the draft carries it again: %d %d", lines, amount)
	}
	// an edit made while it is queued is a new adjustment; the queued price does not move
	manual(ravi, "2026-11-11")
	adjs := items(t, p.must("GET", base+"/retro-adjustments", p.admin, nil, 200), "items")
	var open, queued int
	for _, a := range adjs {
		switch a["status"] {
		case "PENDING":
			open++
			if num(a, "gross_paise") != 166600 {
				t.Errorf("new edit priced on its own: %v", a)
			}
		case "QUEUED_NEXT_RUN":
			queued++
			if num(a, "gross_paise") != 166600 {
				t.Errorf("the queued price is frozen: %v", a)
			}
		}
	}
	if open != 1 || queued != 1 {
		t.Fatalf("pending=%d queued=%d: %v", open, queued, adjs)
	}

	p.must("POST", base+"/runs/"+decID+"/process", p.admin, nil, 200)
	if lines, amount, _, _, _ := missedLines(decID); lines != 1 || amount != 166600 {
		t.Fatalf("processing recalculates once more without double-applying: %d %d", lines, amount)
	}
	p.must("POST", base+"/retro-adjustments/"+rAdj+"/unqueue", p.admin, nil, 409) // a processed run holds it
	if len(p.outbox("hrms.retropay.applied")) != 1 || p.auditCount("PAYROLL_RETRO_APPLIED") != 1 {
		t.Fatal("applying to a run writes an event and an audit row")
	}
	var st string
	_ = p.env.Owner.QueryRow(ctx, `SELECT status FROM payroll_retro_adjustments WHERE id=$1`, rAdj).Scan(&st)
	if st != "QUEUED_NEXT_RUN" {
		t.Fatalf("still queued until the run is paid: %s", st)
	}
	p.must("POST", base+"/runs/"+decID+"/lock", p.admin, nil, 200)
	p.must("POST", base+"/runs/"+decID+"/mark-paid", p.admin, map[string]any{"payment_mode": "BARTER"}, 422)
	p.must("POST", base+"/runs/"+decID+"/mark-paid", p.admin, map[string]any{"payment_mode": "NEFT", "payment_reference": "SALARY-DEC-26", "paid_on": "2026-12-05"}, 200)

	var payRec uuid.UUID
	var paidAt *time.Time
	_ = p.env.Owner.QueryRow(ctx, `SELECT status, payment_record_id, paid_at FROM payroll_retro_adjustments WHERE id=$1`, rAdj).Scan(&st, &payRec, &paidAt)
	if st != "PAID" || paidAt == nil {
		t.Fatalf("marking the run paid pays the adjustment: %s", st)
	}
	var rk, rmode, rrefn string
	var ramt, ritemNet int64
	var rrun uuid.UUID
	if err := p.env.Owner.QueryRow(ctx, `SELECT kind, run_id, amount_paise, payment_mode, payment_reference FROM payroll_payment_records WHERE id=$1`, payRec).Scan(&rk, &rrun, &ramt, &rmode, &rrefn); err != nil {
		t.Fatal(err)
	}
	_ = p.env.Owner.QueryRow(ctx, `SELECT net_paise FROM payroll_items WHERE run_id=$1 AND employee_id=$2`, decID, ravi).Scan(&ritemNet)
	if rk != "REGULAR_RUN" || rrun.String() != decID || ramt != ritemNet || rmode != "NEFT" || rrefn != "SALARY-DEC-26" {
		t.Fatalf("regular-run payment record: %s %v %d/%d %s %s", rk, rrun, ramt, ritemNet, rmode, rrefn)
	}
	if err := p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM payroll_payment_records WHERE run_id=$1 AND kind='REGULAR_RUN'`, decID).Scan(&n); err != nil || n != 2 {
		t.Fatalf("one record per payslip: %d %v", n, err)
	}
	if len(p.outbox("hrms.retropay.paid")) != 2 {
		t.Fatalf("paid events: %d", len(p.outbox("hrms.retropay.paid")))
	}
	p.must("POST", base+"/runs/"+decID+"/mark-paid", p.admin, nil, 409)
	if p.auditCount("PAYROLL_RETRO_PAID_IN_RUN") != 1 {
		t.Fatal("run payment is audited")
	}
	// the new pending adjustment of the later edit is untouched by the run
	if err := p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM payroll_retro_adjustments WHERE employee_id=$1 AND status='PENDING'`, ravi).Scan(&n); err != nil || n != 1 {
		t.Fatalf("the later edit stays pending: %d %v", n, err)
	}

	// ---- a paid adjustment is never absorbed again in a later month -----------------------------
	p.clk.set(time.Date(2027, 2, 3, 10, 0, 0, 0, time.FixedZone("IST", 5*3600+1800)))
	next := p.must("POST", base+"/runs", p.admin, map[string]any{"month": 1, "year": 2027}, 201)
	jan := str(next["run"].(map[string]any), "id")
	for _, it := range items(t, p.must("GET", base+"/runs/"+jan+"?lines=true", p.admin, nil, 200), "items") {
		if num(it, "arrears_net_paise") != 0 {
			t.Fatalf("January must not pay December's arrear again: %v", it)
		}
	}
	if err := p.env.Owner.QueryRow(ctx, `SELECT status FROM payroll_retro_adjustments WHERE id=$1`, rAdj).Scan(&st); err != nil || st != "PAID" {
		t.Fatalf("the paid adjustment stays paid: %s %v", st, err)
	}
}

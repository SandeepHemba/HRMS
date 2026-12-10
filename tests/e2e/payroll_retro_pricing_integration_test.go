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

// Step 5: missed-salary pricing from the source run's frozen settings and the salary structure in force then.
func TestRetroPricingFromSourceMonth(t *testing.T) {
	p := newP2(t)
	ctx := context.Background()
	ist := time.FixedZone("IST", 5*3600+1800)
	p.clk.set(time.Date(2026, 12, 5, 10, 0, 0, 0, ist))
	const base = "/api/v1/admin/payroll"

	desg := p.must("POST", "/api/v1/org/designations", p.admin, map[string]any{"code": "ENG", "name": "Engineer", "id_prefix": "ENG"}, 201)
	shift := p.must("POST", "/api/v1/org/shifts", p.admin, map[string]any{"code": "GEN", "name": "General", "start_time": "09:00", "end_time": "18:00"}, 201)
	emp := p.hire("Ravi", "ravi@acme.co", "EMPLOYEE", "", str(shift, "id"), str(desg, "id"), "")
	empID := uuid.MustParse(str(emp, "id"))
	p.must("GET", base+"/settings", p.admin, nil, 200) // seeds the payroll defaults
	settings := func(basis string) {
		p.must("PUT", base+"/settings", p.admin, map[string]any{"days_basis": basis, "rounding_mode": "NEAREST_RUPEE", "attendance_cutoff_day": 31, "default_tax_regime": "NEW"}, 200)
	}
	settings("FIXED_30")
	p.must("POST", base+"/employees/"+empID.String()+"/structure", p.admin, map[string]any{"effective_from": "2026-01-05", "components": []any{
		map[string]any{"head_code": "BASIC", "amount_paise": 3000000}, map[string]any{"head_code": "HRA"}, map[string]any{"head_code": "SPL_ALLOW", "amount_paise": 800000}}}, 201)
	for d := 1; d <= 30; d++ {
		day := time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC)
		if day.Weekday() == time.Sunday {
			continue
		}
		status := "PRESENT"
		if d == 10 || d == 11 {
			status = "ABSENT"
		}
		p.sql(`INSERT INTO att_daily (company_id, employee_id, business_date, status, worked_min) VALUES ($1,$2,$3,$4::att_day_status,480)`, p.co, empID, day, status)
	}
	run := p.must("POST", base+"/runs", p.admin, map[string]any{"month": 11, "year": 2026}, 201)
	rid := str(run["run"].(map[string]any), "id")
	p.must("POST", base+"/runs/"+rid+"/process", p.admin, nil, 200)
	p.must("POST", base+"/runs/"+rid+"/lock", p.admin, nil, 200)
	p.must("POST", base+"/runs/"+rid+"/mark-paid", p.admin, nil, 200)
	var paidNet int64
	if err := p.env.Owner.QueryRow(ctx, `SELECT net_paise FROM payroll_items WHERE run_id=$1 AND employee_id=$2`, rid, empID).Scan(&paidNet); err != nil || paidNet <= 0 {
		t.Fatalf("source payslip: %v %d", err, paidNet)
	}

	// later: a hike to ₹80,000 from December and a change of the live days basis; neither may touch November
	p.must("POST", base+"/employees/"+empID.String()+"/structure", p.admin, map[string]any{"effective_from": "2026-12-01", "components": []any{
		map[string]any{"head_code": "BASIC", "amount_paise": 4800000}, map[string]any{"head_code": "HRA"}, map[string]any{"head_code": "SPL_ALLOW", "amount_paise": 1280000}}}, 201)
	settings("CALENDAR_DAYS")

	verifier := uuid.New()
	manual := func(date, status, source string) {
		t.Helper()
		day, _ := time.Parse("2006-01-02", date)
		note := "verified"
		if err := p.env.App.WithTenantTx(ctx, tenantFor(p.co), func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
			return q.UpsertManualAttDaily(ctx, db.UpsertManualAttDailyParams{CompanyID: p.co, EmployeeID: empID, BusinessDate: day,
				Status: db.AttDayStatus(status), Source: db.AttSource(source), VerifiedBy: &verifier, VerificationNote: &note})
		}); err != nil {
			t.Fatalf("manual %s: %v", date, err)
		}
	}
	list := func() map[string]any {
		t.Helper()
		its := items(t, p.must("GET", base+"/retro-adjustments", p.admin, nil, 200), "items")
		if len(its) != 1 {
			t.Fatalf("expected one adjustment: %v", its)
		}
		return its[0]
	}
	var adjID string

	manual("2026-11-10", "PRESENT", "SUPERVISOR_ENTRY")
	a := list()
	adjID = str(a, "id")
	// FIXED_30 on ₹50,000, not the live CALENDAR_DAYS (30 days in November would agree, so also check the hike): 100000+40000+26600 (8000*29/30 vs 28/30, each rounded to a rupee)
	if a["status"] != "PENDING" || num(a, "gross_paise") != 166600 || num(a, "net_paise") != 166600-num(a, "statutory_paise")-num(a, "tds_paise") ||
		num(a, "original_net_paise") != paidNet || num(a, "taxable_paise") != 166600 || a["stale"] != false {
		t.Fatalf("one day priced on the November structure (not the ₹80,000 hike): %v", a)
	}
	manual("2026-11-11", "PRESENT", "SUPERVISOR_ENTRY")
	if a = list(); a["status"] != "PENDING" || num(a, "gross_paise") != 333300 { // 200000 + 80000 + 53300
		t.Fatalf("second day priced together, not 2 x one day: %v", a)
	}
	manual("2026-11-11", "ABSENT", "ADMIN_OVERRIDE")
	if a = list(); num(a, "gross_paise") != 166600 {
		t.Fatalf("revert one: %v", a)
	}
	manual("2026-11-10", "ABSENT", "ADMIN_OVERRIDE")
	if a = list(); a["status"] != "VOID" || num(a, "gross_paise") != 0 || num(a, "net_paise") != 0 || num(a, "tds_paise") != 0 || num(a, "statutory_paise") != 0 {
		t.Fatalf("reverted to zero must void: %v", a)
	}
	manual("2026-11-10", "PRESENT", "ADMIN_OVERRIDE")
	if a = list(); a["status"] != "PENDING" || num(a, "gross_paise") != 166600 {
		t.Fatalf("a voided adjustment reopens: %v", a)
	}

	// explicit re-price is idempotent and audited; settled adjustments are refused
	again := p.must("POST", base+"/retro-adjustments/"+adjID+"/reprice", p.admin, nil, 200)
	if num(again, "gross_paise") != 166600 || again["stale"] != false {
		t.Fatalf("idempotent re-price: %v", again)
	}
	if p.auditCount("PAYROLL_RETRO_PRICED") < 1 {
		t.Fatal("pricing must be audited")
	}
	for _, st := range []string{"QUEUED_NEXT_RUN", "PAID"} {
		p.sql(`UPDATE payroll_retro_adjustments SET status=$1 WHERE id=$2`, st, adjID)
		p.must("POST", base+"/retro-adjustments/"+adjID+"/reprice", p.admin, nil, 409)
		if num(p.must("GET", base+"/retro-adjustments/"+adjID, p.admin, nil, 200), "gross_paise") != 166600 {
			t.Fatalf("%s pricing must stay frozen", st)
		}
	}
	p.must("GET", base+"/retro-adjustments/"+uuid.NewString(), p.admin, nil, 404)
	p.must("GET", base+"/retro-adjustments", "", nil, 401)
}

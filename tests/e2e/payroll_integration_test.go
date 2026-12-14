//go:build integration

package e2e

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/platform/postgres"
)

func (a *api) raw(method, path, tok string) (int, string, string) {
	req := httptest.NewRequest(method, path, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	req.RemoteAddr = "203.0.113.9:4444"
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, req)
	return w.Code, w.Body.String(), w.Header().Get("Content-Type")
}

func num(m map[string]any, k string) int64 { f, _ := m[k].(float64); return int64(f) }

func items(t *testing.T, m map[string]any, k string) []map[string]any {
	t.Helper()
	var out []map[string]any
	l, _ := m[k].([]any)
	for _, x := range l {
		out = append(out, x.(map[string]any))
	}
	return out
}

func lineAmt(it map[string]any, code string) int64 {
	l, _ := it["lines"].([]any)
	for _, x := range l {
		m := x.(map[string]any)
		if m["code"] == code {
			return num(m, "amount_paise")
		}
	}
	return -1
}

func TestPayrollEndToEnd(t *testing.T) {
	p := newP2(t)
	ctx := context.Background()
	ist := time.FixedZone("IST", 5*3600+1800)
	p.clk.set(time.Date(2026, 12, 5, 10, 0, 0, 0, ist))

	desg := p.must("POST", "/api/v1/org/designations", p.admin, map[string]any{"code": "ENG", "name": "Engineer", "id_prefix": "ENG"}, 201)
	shift := p.must("POST", "/api/v1/org/shifts", p.admin, map[string]any{"code": "GEN", "name": "General", "start_time": "09:00", "end_time": "18:00"}, 201)
	gID, sID := str(desg, "id"), str(shift, "id")
	sup := p.hire("Sita", "sita@acme.co", "SUPERVISOR", "", sID, gID, "")
	emp := p.hire("Ravi", "ravi@acme.co", "EMPLOYEE", str(sup, "id"), sID, gID, "")
	supTok, empTok := p.activate(sup), p.activate(emp)
	const base = "/api/v1/admin/payroll"

	// ---- access control ---------------------------------------------------------
	for _, path := range []string{"/settings", "/heads", "/statutory", "/tax-slabs", "/runs", "/tds-declarations"} {
		p.must("GET", base+path, empTok, nil, 403)
		p.must("GET", base+path, supTok, nil, 403)
		p.must("GET", base+path, "", nil, 401)
	}
	p.must("GET", "/api/v1/payroll/my-payslips", p.admin, nil, 403) // admins have no self-service permission

	// ---- settings, heads, formulas ---------------------------------------------
	set := p.must("GET", base+"/settings", p.admin, nil, 200)
	if got := items(t, set, "items"); len(got) != 1 || got[0]["days_basis"] != "CALENDAR_DAYS" || got[0]["rounding_mode"] != "NEAREST_RUPEE" || got[0]["default_tax_regime"] != "NEW" {
		t.Fatalf("default settings: %v", set)
	}
	p.must("PUT", base+"/settings", p.admin, map[string]any{"days_basis": "FIXED_31", "rounding_mode": "NEAREST_RUPEE", "attendance_cutoff_day": 31, "default_tax_regime": "NEW"}, 422)
	p.must("PUT", base+"/settings", p.admin, map[string]any{"days_basis": "FIXED_26", "rounding_mode": "ROUND_UP", "attendance_cutoff_day": 25, "default_tax_regime": "OLD"}, 200)
	p.must("PUT", base+"/settings", p.admin, map[string]any{"days_basis": "CALENDAR_DAYS", "rounding_mode": "NEAREST_RUPEE", "attendance_cutoff_day": 31, "default_tax_regime": "NEW"}, 200)

	heads := items(t, p.must("GET", base+"/heads", p.admin, nil, 200), "items")
	if len(heads) < 19 {
		t.Fatalf("expected seeded heads, got %d", len(heads))
	}
	if v := p.must("POST", base+"/heads/validate-formula", p.admin, map[string]any{"expression": "0.40 * BASIC", "sample": map[string]any{"BASIC": 3000000}}, 200); v["valid"] != true || num(v, "result_paise") != 1200000 {
		t.Fatalf("formula validate: %v", v)
	}
	if v := p.must("POST", base+"/heads/validate-formula", p.admin, map[string]any{"expression": "NOPE * 2"}, 200); v["valid"] == true {
		t.Fatalf("unknown head must be invalid: %v", v)
	}
	if v := p.must("POST", base+"/heads/validate-formula", p.admin, map[string]any{"expression": "BASIC; DROP TABLE x"}, 200); v["valid"] == true {
		t.Fatalf("injection must be invalid: %v", v)
	}
	da := p.must("POST", base+"/heads", p.admin, map[string]any{"code": "DA", "name": "Dearness Allowance", "head_type": "EARNING", "calculation_type": "FORMULA", "formula_expression": "10 / 100 * BASIC", "is_pf_wage": true}, 201)
	p.must("POST", base+"/heads", p.admin, map[string]any{"code": "DA", "name": "dup", "head_type": "EARNING", "calculation_type": "FIXED"}, 409)
	p.must("POST", base+"/heads", p.admin, map[string]any{"code": "BAD", "name": "x", "head_type": "EARNING", "calculation_type": "FORMULA", "formula_expression": "BAD * 2"}, 422) // self reference / unknown
	p.must("POST", base+"/heads", p.admin, map[string]any{"code": "BAD2", "name": "x", "head_type": "EARNING", "calculation_type": "FORMULA"}, 422)                                 // formula required
	p.must("POST", base+"/heads", p.admin, map[string]any{"code": "PF_X", "name": "x", "head_type": "DEDUCTION", "calculation_type": "STATUTORY"}, 422)                             // system only
	p.must("PUT", base+"/heads/"+str(da, "id"), p.admin, map[string]any{"name": "DA", "head_type": "EARNING", "calculation_type": "FORMULA", "formula_expression": "DA * 2"}, 422)  // cycle
	if d := p.must("DELETE", base+"/heads/"+str(da, "id"), p.admin, nil, 200); d["deleted"] != true {
		t.Fatalf("unused head should be deleted: %v", d)
	}
	for _, h := range heads {
		if h["code"] == "PF_EE" {
			p.must("DELETE", base+"/heads/"+str(h, "id"), p.admin, nil, 409)
		}
	}

	// ---- statutory masters and tax slabs ---------------------------------------
	if l := items(t, p.must("GET", base+"/statutory?config_type=PT", p.admin, nil, 200), "items"); len(l) < 3 {
		t.Fatalf("PT slabs seeded: %v", l)
	}
	p.must("POST", base+"/statutory", p.admin, map[string]any{"config_type": "ESIC", "effective_from": "2026-12-01", "rules_json": map[string]any{"ee_bp": 75, "er_bp": 325}}, 422)
	st := p.must("POST", base+"/statutory", p.admin, map[string]any{"config_type": "ESIC", "state_code": "ALL", "effective_from": "2026-12-01", "rules_json": map[string]any{"ee_bp": 75, "er_bp": 325, "ceiling_paise": 2100000}}, 201)
	p.must("PUT", base+"/statutory/"+str(st, "id"), p.admin, map[string]any{"rules_json": map[string]any{"ee_bp": 75, "er_bp": 325, "ceiling_paise": 2100000}}, 200)
	tax := p.must("GET", base+"/tax-slabs?financial_year=2026-27", p.admin, nil, 200)
	if len(items(t, tax, "slabs")) != 11 || len(items(t, tax, "params")) != 2 {
		t.Fatalf("tax masters: %v", tax)
	}
	p.must("POST", base+"/tax-slabs", p.admin, map[string]any{"financial_year": "2026-27", "regime": "NEW", "from_paise": 99, "rate_bp": 100}, 422) // breaks contiguity

	// ---- salary structures ------------------------------------------------------
	structBody := map[string]any{"effective_from": "2026-01-05", "components": []any{
		map[string]any{"head_code": "BASIC", "amount_paise": 3000000}, map[string]any{"head_code": "HRA"}, map[string]any{"head_code": "SPL_ALLOW", "amount_paise": 800000}}}
	pv := p.must("POST", base+"/employees/"+str(emp, "id")+"/structure/preview", p.admin, structBody, 200)
	if num(pv, "monthly_gross_paise") != 5000000 || num(pv, "annual_ctc_paise") <= 60000000 {
		t.Fatalf("structure preview: %v", pv)
	}
	p.must("POST", base+"/employees/"+str(emp, "id")+"/structure", p.admin, map[string]any{"effective_from": "2026-01-05", "components": []any{map[string]any{"head_code": "PF_EE", "amount_paise": 1}}}, 422) // statutory head
	p.must("POST", base+"/employees/"+str(emp, "id")+"/structure", p.admin, map[string]any{"effective_from": "2025-01-01", "components": structBody["components"]}, 422)                                       // before DOJ
	p.must("POST", base+"/employees/"+str(emp, "id")+"/structure", p.admin, structBody, 201)
	p.must("POST", base+"/employees/"+str(emp, "id")+"/structure", p.admin, structBody, 409) // not after the current one
	p.must("POST", base+"/employees/"+str(sup, "id")+"/structure", p.admin, structBody, 201)
	hist := p.must("GET", base+"/employees/"+str(emp, "id")+"/structure", p.admin, nil, 200)
	if hist["current"] == nil || len(items(t, hist, "history")) != 1 {
		t.Fatalf("history: %v", hist)
	}
	if my := p.must("GET", "/api/v1/payroll/my-structure", empTok, nil, 200); num(my["current"].(map[string]any), "monthly_gross_paise") != 5000000 {
		t.Fatalf("my-structure: %v", my)
	}
	p.must("PUT", base+"/employees/"+str(emp, "id")+"/profile", p.admin, map[string]any{"pan": "ABCDE1234F", "uan": "100200300400", "bank_name": "HDFC", "bank_account": "50100123456789", "ifsc": "HDFC0001234"}, 200)
	prof := p.must("GET", base+"/employees/"+str(emp, "id")+"/profile", p.admin, nil, 200)
	if prof["bank_account_last4"] != "6789" || strings.Contains(toJSON(prof), "50100123456789") {
		t.Fatalf("bank account must be masked: %v", prof)
	}

	// ---- attendance for November (Mon-Sat present; Ravi absent on the 10th and 11th) -------
	empID := str(emp, "id")
	for _, id := range []string{empID, str(sup, "id")} {
		for d := 1; d <= 30; d++ {
			day := time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC)
			if day.Weekday() == time.Sunday {
				continue
			}
			status := "PRESENT"
			if id == empID && (d == 10 || d == 11) {
				status = "ABSENT"
			}
			if _, err := p.env.Owner.Exec(ctx, `INSERT INTO att_daily (company_id, employee_id, business_date, status, worked_min) VALUES ($1,$2,$3,$4::att_day_status,480)`, p.co, id, day, status); err != nil {
				t.Fatal(err)
			}
		}
	}

	// ---- preview does not persist -----------------------------------------------
	p.must("POST", base+"/runs/preview", p.admin, map[string]any{"month": 1, "year": 2027}, 422) // future month
	prev := p.must("POST", base+"/runs/preview?lines=true", p.admin, map[string]any{"month": 11, "year": 2026}, 200)
	its := items(t, prev, "items")
	if len(its) != 2 {
		t.Fatalf("preview items: %v", prev)
	}
	var ravi map[string]any
	for _, it := range its {
		if it["emp_code"] == str(emp, "emp_code") {
			ravi = it
		}
	}
	// 2 LOP days of 30: BASIC 28,000 + HRA 11,200 + SPL 7,467 = 46,667
	if num(ravi, "gross_paise") != 4666700 || ravi["lop_days"].(float64) != 2 || ravi["paid_days"].(float64) != 28 {
		t.Fatalf("Ravi preview: %v", ravi)
	}
	if lineAmt(ravi, "BASIC") != 2800000 || lineAmt(ravi, "PF_EE") != 180000 || lineAmt(ravi, "TDS") != -1 {
		t.Fatalf("Ravi lines: %v", ravi["lines"])
	}
	if l := items(t, p.must("GET", base+"/runs", p.admin, nil, 200), "items"); len(l) != 0 {
		t.Fatalf("preview must not persist: %v", l)
	}

	// ---- create, regenerate, guard rails ----------------------------------------
	run := p.must("POST", base+"/runs", p.admin, map[string]any{"month": 11, "year": 2026}, 201)
	rid := str(run["run"].(map[string]any), "id")
	if run["run"].(map[string]any)["status"] != "DRAFT" {
		t.Fatalf("new run must be DRAFT: %v", run)
	}
	p.must("POST", base+"/runs", p.admin, map[string]any{"month": 11, "year": 2026}, 201) // regenerate the draft
	p.must("POST", base+"/runs", p.admin, map[string]any{"month": 10, "year": 2026}, 409) // another period is still open
	p.must("PUT", base+"/settings", p.admin, map[string]any{"days_basis": "FIXED_30", "rounding_mode": "NEAREST_RUPEE", "attendance_cutoff_day": 31, "default_tax_regime": "NEW"}, 409)
	p.must("POST", base+"/runs/"+rid+"/lock", p.admin, nil, 409) // must be processed first
	p.must("GET", base+"/runs/"+rid+"/export/register", p.admin, nil, 409)
	p.must("POST", base+"/runs/"+rid+"/process", p.admin, nil, 200)
	p.must("POST", base+"/runs/"+rid+"/process", p.admin, nil, 409)

	// ---- attendance cut-off lock: a late correction is queued as arrears -----------
	if _, err := p.env.App.Pool.Exec(ctx, `SELECT 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.env.Owner.Exec(ctx, `UPDATE att_daily SET status='PRESENT' WHERE employee_id=$1 AND business_date='2026-11-10'`, empID); err != nil {
		t.Fatal(err)
	}
	arr := items(t, p.must("GET", base+"/arrears?status=PENDING", p.admin, nil, 200), "items")
	if len(arr) != 1 || arr[0]["kind"] != "ATTENDANCE" || arr[0]["lop_delta"].(float64) != -1 {
		t.Fatalf("late attendance must queue arrears: %v", arr)
	}

	// ---- lock: payslips, status, immutability ------------------------------------
	locked := p.must("POST", base+"/runs/"+rid+"/lock", p.admin, nil, 200)
	if locked["status"] != "LOCKED" {
		t.Fatalf("lock: %v", locked)
	}
	var keys int
	if err := p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM payroll_items WHERE run_id=$1 AND payslip_minio_key LIKE $2`, rid, p.co.String()+"/payslips/2026/11/%.pdf").Scan(&keys); err != nil || keys != 2 {
		t.Fatalf("payslip keys: %d %v", keys, err)
	}
	p.must("POST", base+"/runs/"+rid+"/lock", p.admin, nil, 409)
	p.must("POST", base+"/runs", p.admin, map[string]any{"month": 11, "year": 2026}, 409)
	p.must("PUT", base+"/settings", p.admin, map[string]any{"days_basis": "FIXED_30", "rounding_mode": "NEAREST_RUPEE", "attendance_cutoff_day": 31, "default_tax_regime": "NEW"}, 200) // allowed again

	// ---- employee payslips ----------------------------------------------------------
	ps := items(t, p.must("GET", "/api/v1/payroll/my-payslips", empTok, nil, 200), "items")
	if len(ps) != 1 || num(ps[0], "gross_paise") != 4666700 || ps[0]["has_pdf"] != true {
		t.Fatalf("my payslips: %v", ps)
	}
	pid := str(ps[0], "id")
	if d := p.must("GET", "/api/v1/payroll/my-payslips/"+pid, empTok, nil, 200); len(items(t, d, "lines")) < 5 {
		t.Fatalf("payslip detail: %v", d)
	}
	if u := p.must("GET", "/api/v1/payroll/my-payslips/"+pid+"/pdf", empTok, nil, 200); !strings.HasPrefix(str(u, "url"), "https://") {
		t.Fatalf("pdf url: %v", u)
	}
	p.must("GET", "/api/v1/payroll/my-payslips/"+pid, supTok, nil, 404) // someone else's payslip
	p.must("GET", "/api/v1/payroll/my-payslips/"+pid+"/pdf", supTok, nil, 404)

	// ---- exports --------------------------------------------------------------------
	code, body, ct := p.raw("GET", base+"/runs/"+rid+"/export/register?format=csv", p.admin)
	if code != 200 || !strings.HasPrefix(ct, "text/csv") || !strings.Contains(body, "Ravi Test") || !strings.Contains(body, "TOTAL") || !strings.Contains(body, "46667.00") {
		t.Fatalf("register csv: %d %s %s", code, ct, body)
	}
	code, body, _ = p.raw("GET", base+"/runs/"+rid+"/export/register?format=xlsx", p.admin)
	if code != 200 || !strings.HasPrefix(body, "PK") {
		t.Fatalf("register xlsx: %d", code)
	}
	code, body, _ = p.raw("GET", base+"/runs/"+rid+"/export/statutory?format=csv", p.admin)
	if code != 200 || !strings.Contains(body, "EPF ECR") || !strings.Contains(body, "Professional Tax") || !strings.Contains(body, "100200300400") {
		t.Fatalf("statutory csv: %d %s", code, body)
	}
	if code, body, _ = p.raw("GET", base+"/runs/"+rid+"/export/tds-24q?format=csv", p.admin); code != 200 || !strings.Contains(body, "ABCDE1234F") {
		t.Fatalf("tds csv: %d %s", code, body)
	}
	p.must("GET", base+"/runs/"+rid+"/export/bogus", p.admin, nil, 404)
	p.must("GET", base+"/runs/"+rid+"/export/register?format=pdf", p.admin, nil, 400)
	p.must("POST", base+"/runs/"+rid+"/mark-paid", p.admin, nil, 200)

	// ---- next cycle releases the queued arrears (one reversed LOP day, priced on the new basis) ---
	dec := p.must("POST", base+"/runs", p.admin, map[string]any{"month": 12, "year": 2026}, 201)
	did := str(dec["run"].(map[string]any), "id")
	decItems := items(t, p.must("GET", base+"/runs/"+did+"?lines=true", p.admin, nil, 200), "items")
	var found bool
	for _, it := range decItems {
		if it["emp_code"] == str(emp, "emp_code") {
			found = true
			if got := lineAmt(it, "ARREARS"); got != 166700 { // settings were switched to FIXED_30 above: 50,000 / 30 = 1,666.67 -> ₹1,667
				t.Fatalf("arrears released: %d lines=%v", got, it["lines"])
			}
		}
	}
	if !found {
		t.Fatal("Ravi missing from the December run")
	}
	var pend int
	_ = p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM payroll_arrears WHERE status='PENDING' AND applied_run_id=$1`, did).Scan(&pend)
	if pend != 1 {
		t.Fatalf("arrears must be reserved for the draft: %d", pend)
	}

	// ---- TDS declarations -----------------------------------------------------------
	p.must("POST", "/api/v1/payroll/my-tax-declaration", empTok, map[string]any{"regime": "BAD"}, 422)
	d := p.must("POST", "/api/v1/payroll/my-tax-declaration", empTok, map[string]any{"regime": "OLD", "declarations": map[string]any{"sec_80c_paise": 15000000, "sec_80d_paise": 2500000, "hra_rent_annual_paise": 24000000, "hra_metro": true, "landlord_pan": "ABCPE1234F"}}, 200)
	decl := d["declaration"].(map[string]any)
	if decl["verification_status"] != "PENDING" || num(decl, "declared_total_paise") <= 17500000 || len(items(t, d, "projection")) != 2 {
		t.Fatalf("declaration: %v", d)
	}
	list := items(t, p.must("GET", base+"/tds-declarations?status=PENDING", p.admin, nil, 200), "items")
	if len(list) != 1 {
		t.Fatalf("pending declarations: %v", list)
	}
	did2 := str(list[0], "id")
	p.must("POST", base+"/tds-declarations/"+did2+"/verify", p.admin, map[string]any{"status": "REJECTED"}, 422) // reason needed
	v := p.must("POST", base+"/tds-declarations/"+did2+"/verify", p.admin, map[string]any{"status": "VERIFIED", "verified": map[string]any{"sec_80c_paise": 10000000}}, 200)
	if v["verification_status"] != "VERIFIED" || num(v, "verified_total_paise") != 10000000 {
		t.Fatalf("verify: %v", v)
	}
	p.must("POST", "/api/v1/payroll/my-tax-declaration", supTok, map[string]any{"regime": "NEW"}, 200)
	if my := p.must("GET", "/api/v1/payroll/my-tax-declaration", empTok, nil, 200); my["declaration"].(map[string]any)["verification_status"] != "VERIFIED" {
		t.Fatalf("my declaration: %v", my)
	}

	// ---- audit trail ----------------------------------------------------------------
	for action, min := range map[string]int{"SALARY_FIXED": 2, "PAYROLL_RUN_LOCKED": 1, "PAYROLL_RUN_PROCESSED": 1, "TDS_DECLARATION_VERIFIED": 1, "STATUTORY_CONFIG_CREATED": 1, "PAYROLL_SETTINGS_UPDATED": 3, "SALARY_HEAD_CREATED": 1} {
		var n int
		if err := p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE company_id=$1 AND action=$2`, p.co, action).Scan(&n); err != nil || n < min {
			t.Errorf("audit %s: %d (<%d) %v", action, n, min, err)
		}
	}

	// ---- RLS: another tenant sees none of this ----------------------------------------
	other := uuid.New()
	for _, tbl := range []string{"payroll_settings", "salary_heads", "employee_salary_structures", "employee_salary_components", "statutory_configs", "tax_slabs", "tax_regime_params",
		"employee_tax_declarations", "payroll_runs", "payroll_items", "payroll_item_lines", "payroll_arrears", "employee_payroll_profiles"} {
		var own, foreign int
		if err := p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM `+tbl).Scan(&own); err != nil || own == 0 {
			if tbl != "payroll_arrears" {
				t.Errorf("%s should have rows: %d %v", tbl, own, err)
			}
		}
		err := p.env.App.WithTenantTx(ctx, tenantFor(other), func(ctx context.Context, tx pgx.Tx, _ *db.Queries) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM `+tbl).Scan(&foreign)
		})
		if err != nil || foreign != 0 {
			t.Errorf("RLS leak on %s: %d rows visible to another tenant (%v)", tbl, foreign, err)
		}
		// writes for a foreign company are rejected by the policy's WITH CHECK
	}
	if err := p.env.App.WithTenantTx(ctx, tenantFor(other), func(ctx context.Context, tx pgx.Tx, _ *db.Queries) error {
		_, err := tx.Exec(ctx, `INSERT INTO payroll_settings (company_id) VALUES ($1)`, p.co)
		return err
	}); err == nil {
		t.Error("a tenant must not be able to insert rows for another company")
	}
}

func tenantFor(co uuid.UUID) postgres.Tenant { return postgres.TenantFor(co, nil, "COMPANY_ADMIN") }

func toJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

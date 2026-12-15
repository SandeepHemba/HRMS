//go:build integration

package e2e

import (
	"context"
	"testing"
)

// Group salary fixation: template CRUD, scoped matching, the dry-run preview, the bulk apply and the individual override afterwards.
func TestSalaryTemplatesBulkFixation(t *testing.T) {
	p := newP2(t)
	const pb = "/api/v1/admin/payroll"
	mk := func(path string, body map[string]any) string {
		return str(p.must("POST", "/api/v1/org/"+path, p.admin, body, 201), "id")
	}
	desg := mk("designations", map[string]any{"code": "OPR", "name": "Operator", "id_prefix": "OPR"})
	shift := mk("shifts", map[string]any{"code": "GEN", "name": "General", "start_time": "09:00", "end_time": "18:00"})
	projA := mk("projects", map[string]any{"code": "ALPHA", "name": "Alpha"})
	projB := mk("projects", map[string]any{"code": "BETA", "name": "Beta"})
	p.must("PUT", pb+"/settings", p.admin, map[string]any{"days_basis": "FIXED_30", "rounding_mode": "NEAREST_RUPEE", "attendance_cutoff_day": 31, "default_tax_regime": "NEW"}, 200)

	sup := p.hire("Sita", "sita@acme.co", "SUPERVISOR", "", shift, desg, "")
	supTok := p.activate(sup)
	hire := func(first, email, project string) string {
		body := map[string]any{"first_name": first, "email": email, "designation_id": desg, "shift_id": shift, "doj": "2026-01-05", "role": "EMPLOYEE", "supervisor_id": str(sup, "id")}
		if project != "" {
			body["project_id"] = project
		}
		return str(p.must("POST", "/api/v1/employees", p.admin, body, 201), "id")
	}
	e1, e2, e3, other := hire("Ravi", "ravi@acme.co", projA), hire("Mina", "mina@acme.co", projA), hire("Asha", "asha@acme.co", projA), hire("Zoya", "zoya@acme.co", projB)
	fix := func(emp, from string, basic int64) {
		p.must("POST", pb+"/employees/"+emp+"/structure", p.admin, map[string]any{"effective_from": from, "components": []any{map[string]any{"head_code": "BASIC", "amount_paise": basic}}}, 201)
	}
	fix(e3, "2026-02-01", 2500000) // already has a structure

	// ---- template CRUD ---------------------------------------------------------------
	comps := []any{map[string]any{"head_code": "BASIC", "amount_paise": 3000000}, map[string]any{"head_code": "HRA"}, map[string]any{"head_code": "SPL_ALLOW", "amount_paise": 800000}}
	tpl := p.must("POST", pb+"/templates", p.admin, map[string]any{"code": "opr-alpha", "name": "Operator on Alpha", "project_id": projA, "designation_id": desg, "components": comps}, 201)
	tid := str(tpl, "id")
	if str(tpl, "code") != "OPR-ALPHA" || str(tpl, "scope") != "SCOPED" || str(tpl, "project") != "ALPHA" || tpl["monthly_gross_paise"].(float64) <= 3800000 || len(tpl["components"].([]any)) != 3 {
		t.Fatalf("template: %v", tpl)
	}
	global := p.must("POST", pb+"/templates", p.admin, map[string]any{"code": "STD", "name": "Standard", "components": comps}, 201)
	if str(global, "scope") != "GLOBAL" {
		t.Fatalf("a template without scope is global: %v", global)
	}
	p.must("POST", pb+"/templates", p.admin, map[string]any{"code": "OPR-ALPHA", "name": "Dup", "components": comps}, 409)
	p.must("POST", pb+"/templates", p.admin, map[string]any{"code": "bad code", "name": "x", "components": comps}, 422)
	p.must("POST", pb+"/templates", p.admin, map[string]any{"code": "NOHEAD", "name": "x", "components": []any{map[string]any{"head_code": "NOPE", "amount_paise": 1}}}, 422)
	p.must("POST", pb+"/templates", p.admin, map[string]any{"code": "STATH", "name": "x", "components": []any{map[string]any{"head_code": "PF_EE"}}}, 422) // statutory heads are system-computed
	p.must("POST", pb+"/templates", supTok, map[string]any{"code": "SUP", "name": "x", "components": comps}, 403)
	upd := p.must("PUT", pb+"/templates/"+tid, p.admin, map[string]any{"code": "IGNORED", "name": "Operator on Alpha v2", "project_id": projA, "designation_id": desg, "components": comps}, 200)
	if str(upd, "code") != "OPR-ALPHA" || str(upd, "name") != "Operator on Alpha v2" {
		t.Fatalf("update (the code never changes): %v", upd)
	}
	if n := len(p.must("GET", pb+"/templates", p.admin, nil, 200)["items"].([]any)); n != 2 {
		t.Fatalf("template list: %d", n)
	}

	// ---- preview: matches by scope, flags what already has a salary ---------------------
	pvURL := pb + "/templates/" + tid + "/preview"
	p.must("POST", pvURL, p.admin, map[string]any{"effective_from": "01-07-2026"}, 422)
	pv := p.must("POST", pvURL, p.admin, map[string]any{"effective_from": "2026-07-01"}, 200)
	if pv["total"].(float64) != 3 || pv["will_apply"].(float64) != 2 || pv["skipped"].(float64) != 1 {
		t.Fatalf("preview summary (the Beta employee is out of scope): %v", pv)
	}
	byID := map[string]map[string]any{}
	for _, r := range pv["rows"].([]any) {
		m := r.(map[string]any)
		byID[str(m, "employee_id")] = m
	}
	if byID[other] != nil {
		t.Fatal("an employee on another project matched the template")
	}
	if r := byID[e3]; str(r, "action") != "SKIP" || str(r, "skip_reason") != "HAS_STRUCTURE" || r["current_gross_paise"].(float64) != 2500000 || r["proposed_gross_paise"].(float64) <= 3800000 {
		t.Fatalf("existing-structure row: %v", r)
	}
	if r := byID[e1]; str(r, "action") != "APPLY" || len(r["lines"].([]any)) < 4 || r["current_ctc_paise"] != nil {
		t.Fatalf("new row with its salary breakup: %v", r)
	}
	if narrowed := p.must("POST", pvURL, p.admin, map[string]any{"effective_from": "2026-07-01", "project_id": projB}, 200); narrowed["total"].(float64) != 0 {
		t.Fatalf("a filter that contradicts the template's scope matches nobody: %v", narrowed)
	}
	if narrowed := p.must("POST", pvURL, p.admin, map[string]any{"effective_from": "2026-07-01", "area_code": "27"}, 200); narrowed["total"].(float64) != 0 {
		t.Fatalf("area narrows: %v", narrowed)
	}
	if n := p.auditCount("SALARY_FIXED"); n != 1 {
		t.Fatalf("a preview writes nothing (only the earlier individual fixation is audited): %d", n)
	}

	// ---- apply ---------------------------------------------------------------------------------
	applyURL := pb + "/templates/" + tid + "/apply"
	p.must("POST", applyURL, supTok, map[string]any{"effective_from": "2026-07-01"}, 403)
	res := p.must("POST", applyURL, p.admin, map[string]any{"effective_from": "2026-07-01", "note": "FY27 fixation", "exclude_employee_ids": []string{e2}}, 201)
	if res["applied"].(float64) != 1 || res["skipped"].(float64) != 2 {
		t.Fatalf("apply: %v", res)
	}
	cur := p.must("GET", pb+"/employees/"+e1+"/structure", p.admin, nil, 200)["current"].(map[string]any)
	if str(cur, "effective_from") != "2026-07-01" || cur["monthly_gross_paise"].(float64) <= 3800000 || len(cur["components"].([]any)) != 3 {
		t.Fatalf("e1 structure: %v", cur)
	}
	var tplID string
	if err := p.env.Owner.QueryRow(context.Background(), `SELECT template_id::text FROM employee_salary_structures WHERE employee_id=$1 AND effective_to IS NULL`, e1).Scan(&tplID); err != nil || tplID != tid {
		t.Fatalf("provenance: %q %v", tplID, err)
	}
	if g := p.must("GET", pb+"/employees/"+e2+"/structure", p.admin, nil, 200); g["current"] != nil {
		t.Fatalf("an excluded employee got a salary: %v", g["current"])
	}
	if n := p.auditCount("SALARY_TEMPLATE_APPLIED"); n != 1 {
		t.Fatalf("bulk audit entries: %d", n)
	}
	apps := p.must("GET", pb+"/templates/"+tid+"/applications", p.admin, nil, 200)["items"].([]any)
	if len(apps) != 1 || apps[0].(map[string]any)["applied_count"].(float64) != 1 || str(apps[0].(map[string]any), "effective_from") != "2026-07-01" || str(apps[0].(map[string]any), "note") != "FY27 fixation" {
		t.Fatalf("application log: %v", apps)
	}

	// e3 keeps its own salary unless overwrite is chosen, and then needs a later start than its current one
	p.must("POST", applyURL, p.admin, map[string]any{"effective_from": "2026-07-01", "exclude_employee_ids": []string{e2}}, 422) // e1 already has one; nobody left
	over := p.must("POST", applyURL, p.admin, map[string]any{"effective_from": "2026-08-01", "overwrite_existing": true, "exclude_employee_ids": []string{e2}}, 201)
	if over["applied"].(float64) != 2 {
		t.Fatalf("overwrite revises e1 and e3: %v", over)
	}
	hist := p.must("GET", pb+"/employees/"+e3+"/structure", p.admin, nil, 200)["history"].([]any)
	if len(hist) != 2 || str(hist[1].(map[string]any), "effective_to") != "2026-07-31" {
		t.Fatalf("the old structure is closed the day before (mid-month pro-ration keeps working): %v", hist)
	}

	// ---- an individual override still works on top of a group fixation ----------------------------
	p.must("POST", pb+"/employees/"+e1+"/structure", p.admin, map[string]any{"effective_from": "2026-09-01", "components": []any{map[string]any{"head_code": "BASIC", "amount_paise": 5000000}}}, 201)
	if err := p.env.Owner.QueryRow(context.Background(), `SELECT COALESCE(template_id::text,'') FROM employee_salary_structures WHERE employee_id=$1 AND effective_to IS NULL`, e1).Scan(&tplID); err != nil || tplID != "" {
		t.Fatalf("an individual fixation is not tied to a template: %q %v", tplID, err)
	}

	// ---- inactive templates cannot be applied -------------------------------------------------------
	p.must("PUT", pb+"/templates/"+tid, p.admin, map[string]any{"name": "Operator on Alpha v2", "project_id": projA, "designation_id": desg, "components": comps, "is_active": false}, 200)
	p.must("POST", applyURL, p.admin, map[string]any{"effective_from": "2026-12-01", "overwrite_existing": true}, 409)
	p.must("GET", pb+"/templates/"+tid, supTok, nil, 403)
	_ = other
}

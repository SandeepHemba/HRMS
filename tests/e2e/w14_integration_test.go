//go:build integration

package e2e

import (
	"strings"
	"testing"
	"time"
)

// TestW14ReportsDashboardsSearch covers the statutory exports, annual statements, role-scoped KPIs and global search.
func TestW14ReportsDashboardsSearch(t *testing.T) {
	p := newP2(t)
	ist := time.FixedZone("IST", 5*3600+1800)
	p.clk.set(time.Date(2026, 12, 5, 10, 0, 0, 0, ist))
	empTok, othTok, supTok, sup2Tok, bTok, ids := p.peopleSetup()
	const pb = "/api/v1/admin/payroll"
	empID, othID := ids["emp"], ids["oth"]

	// Ravi: PF member on a 50,000 gross. Nina: low earner, ESIC member.
	p.must("POST", pb+"/employees/"+empID+"/structure", p.admin, map[string]any{"effective_from": "2026-01-05", "components": []any{
		map[string]any{"head_code": "BASIC", "amount_paise": 3000000}, map[string]any{"head_code": "HRA"}, map[string]any{"head_code": "SPL_ALLOW", "amount_paise": 800000}}}, 201)
	p.must("POST", pb+"/employees/"+othID+"/structure", p.admin, map[string]any{"effective_from": "2026-01-05", "components": []any{
		map[string]any{"head_code": "BASIC", "amount_paise": 1000000}, map[string]any{"head_code": "SPL_ALLOW", "amount_paise": 200000}}}, 201)
	p.must("PUT", pb+"/employees/"+empID+"/profile", p.admin, map[string]any{"pan": "ABCDE1234F", "uan": "100200300400"}, 200)
	p.must("PUT", pb+"/employees/"+othID+"/profile", p.admin, map[string]any{"esic_no": "1234567890"}, 200)
	for _, id := range []string{empID, othID} {
		p.sql(`INSERT INTO att_daily (company_id, employee_id, business_date, status, worked_min)
			SELECT $1, $2, d::date, 'PRESENT'::att_day_status, 480 FROM generate_series('2026-11-01'::date, '2026-11-30'::date, '1 day') d WHERE extract(dow FROM d) <> 0`, p.co, id)
	}
	// ---- no finalised payslips yet: the statement is empty, not an error ----
	empty := p.must("GET", "/api/v1/payroll/annual-statement?fy=2026-27", empTok, nil, 200)
	if len(items(t, empty, "months")) != 0 {
		t.Fatalf("no payslips yet: %v", empty)
	}

	run := p.must("POST", pb+"/runs", p.admin, map[string]any{"month": 11, "year": 2026}, 201)
	rid := str(run["run"].(map[string]any), "id")
	p.must("GET", pb+"/runs/"+rid+"/export/epf-ecr", p.admin, nil, 409) // draft runs cannot be exported
	p.must("POST", pb+"/runs/"+rid+"/process", p.admin, nil, 200)
	p.must("POST", pb+"/runs/"+rid+"/lock", p.admin, nil, 200)

	// ---- statutory exports ----
	before := p.auditCount("payroll.export")
	code, body, ct := p.raw("GET", pb+"/runs/"+rid+"/export/epf-ecr?format=csv", p.admin)
	if code != 200 || !strings.HasPrefix(ct, "text/csv") || !strings.Contains(body, "100200300400") || !strings.Contains(body, "EPF Contribution (EE 12%)") || !strings.Contains(body, "TOTAL") {
		t.Fatalf("ecr csv: %d %s", code, body)
	}
	code, body, ct = p.raw("GET", pb+"/runs/"+rid+"/export/epf-ecr?format=txt", p.admin)
	if code != 200 || !strings.HasPrefix(ct, "text/plain") || !strings.HasPrefix(body, "100200300400#~#Ravi Test#~#") || strings.Contains(body, "TOTAL") || strings.Count(body, "\n") != 2 {
		t.Fatalf("ecr txt: %d %q", code, body)
	}
	if code, body, _ = p.raw("GET", pb+"/runs/"+rid+"/export/esic?format=csv", p.admin); code != 200 || !strings.Contains(body, "1234567890") || !strings.Contains(body, "Reason Code") {
		t.Fatalf("esic csv: %d %s", code, body)
	}
	if code, body, _ = p.raw("GET", pb+"/runs/"+rid+"/export/pt-lwf?format=csv", p.admin); code != 200 || !strings.Contains(body, "State-wise PT and LWF Summary") || !strings.Contains(body, "PT Slab-wise Breakup") {
		t.Fatalf("pt-lwf csv: %d %s", code, body)
	}
	if code, body, _ = p.raw("GET", pb+"/runs/"+rid+"/export/pt-lwf?format=xlsx", p.admin); code != 200 || !strings.HasPrefix(body, "PK") {
		t.Fatalf("pt-lwf xlsx: %d", code)
	}
	p.must("GET", pb+"/runs/"+rid+"/export/esic?format=txt", p.admin, nil, 400) // txt is the ECR upload layout only
	p.must("GET", pb+"/runs/"+rid+"/export/epf-ecr", empTok, nil, 403)
	p.must("GET", pb+"/runs/"+rid+"/export/epf-ecr", bTok, nil, 404) // another company's run
	if got := p.auditCount("payroll.export") - before; got != 5 {
		t.Fatalf("every successful export must be audited, got %d new rows", got)
	}

	// ---- bonus register ----
	if code, body, _ = p.raw("GET", pb+"/reports/bonus?fy=2026-27&format=csv", p.admin); code != 200 || !strings.Contains(body, "Statutory Bonus Register FY 2026-27") && !strings.Contains(body, "Months Eligible") || !strings.Contains(body, "Nina Test") {
		t.Fatalf("bonus: %d %s", code, body)
	}
	p.must("GET", pb+"/reports/bonus?fy=2026-28", p.admin, nil, 422)
	p.must("GET", pb+"/reports/bonus?fy=2026-27", supTok, nil, 403)

	// ---- annual statements ----
	st := p.must("GET", "/api/v1/payroll/annual-statement?fy=2026-27", empTok, nil, 200)
	ms := items(t, st, "months")
	if len(ms) != 1 || ms[0]["pay_month"].(float64) != 11 || num(st["totals"].(map[string]any), "gross_paise") != num(ms[0], "gross_paise") || str(st, "emp_code") == "" {
		t.Fatalf("annual statement: %v", st)
	}
	if f := st["form16_part_b"].(map[string]any); f["months_covered"].(float64) != 1 || str(f, "regime") == "" {
		t.Fatalf("form 16 summary: %v", f)
	}
	if code, body, ct = p.raw("GET", "/api/v1/payroll/annual-statement?fy=2026-27&format=pdf", empTok); code != 200 || ct != "application/pdf" || !strings.HasPrefix(body, "%PDF-") {
		t.Fatalf("annual pdf: %d %s", code, ct)
	}
	if code, body, _ = p.raw("GET", "/api/v1/payroll/annual-statement?fy=2026-27&format=csv", empTok); code != 200 || !strings.Contains(body, "Annual Salary Statement 2026-27") || !strings.Contains(body, "Balance tax") {
		t.Fatalf("annual csv: %d %s", code, body)
	}
	p.must("GET", "/api/v1/payroll/annual-statement?fy=2026-27&format=xml", empTok, nil, 400)
	p.must("GET", "/api/v1/payroll/annual-statement?fy=bogus", empTok, nil, 422)
	if a := p.must("GET", pb+"/employees/"+othID+"/annual-statement?fy=2026-27", p.admin, nil, 200); len(items(t, a, "months")) != 1 {
		t.Fatalf("admin view of Nina: %v", a)
	}
	if code, body, _ = p.raw("GET", pb+"/employees/"+empID+"/annual-statement?fy=2026-27&format=pdf", p.admin); code != 200 || !strings.HasPrefix(body, "%PDF-") {
		t.Fatalf("admin pdf: %d", code)
	}
	p.must("GET", pb+"/employees/"+empID+"/annual-statement?fy=2026-27", empTok, nil, 403)
	p.must("GET", pb+"/employees/"+empID+"/annual-statement?fy=2026-27", bTok, nil, 404)
	p.must("GET", pb+"/employees/"+empID+"/annual-statement?fy=2026-27", p.admin, nil, 200)
	p.must("GET", "/api/v1/payroll/annual-statement?fy=2026-27", p.admin, nil, 403) // admins have no self-service
	if n := p.auditCount("payroll.export"); n < before+5+1+3 {
		t.Fatalf("downloads of the bonus register and statements must be audited: %d", n)
	}

	// ---- dashboards ----
	unp := p.must("POST", "/api/v1/leave/types", p.admin, map[string]any{"code": "UNP", "name": "Unpaid", "paid": false, "tracked": false, "accrual": "NONE"}, 201)
	p.must("POST", "/api/v1/leave/applications", empTok, map[string]any{"leave_type_id": str(unp, "id"), "from_date": "2026-12-14", "to_date": "2026-12-15", "reason": "family function"}, 201)
	p.must("POST", "/api/v1/people/tickets", empTok, map[string]any{"category": "PAYROLL", "subject": "Payslip query", "description": "Please explain the PT line."}, 201)
	p.must("POST", "/api/v1/people/tickets", othTok, map[string]any{"category": "LEAVE", "subject": "Leave balance", "description": "Please check my balance."}, 201)
	p.must("POST", "/api/v1/admin/people/announcements", p.admin, map[string]any{"title": "Payroll cutoff reminder", "body": "Submit claims by Friday.", "priority": "URGENT"}, 201)

	ad := p.must("GET", "/api/v1/dashboard/summary", p.admin, nil, 200)
	if h := ad["headcount"].(map[string]any); h["active"].(float64) != 4 {
		t.Fatalf("admin headcount: %v", ad)
	}
	if ap := ad["approvals"].(map[string]any); ap["leaves"].(float64) != 1 || ap["open_tickets"].(float64) != 2 || ap["total"].(float64) != 3 {
		t.Fatalf("admin approvals: %v", ap)
	}
	if pr, _ := ad["payroll"].(map[string]any); pr == nil || pr["status"] != "LOCKED" || pr["month"].(float64) != 11 {
		t.Fatalf("admin payroll: %v", ad["payroll"])
	}
	if a := ad["attendance"].(map[string]any); a["total_workforce"].(float64) != 4 || a["not_checked_in"].(float64) != 4 {
		t.Fatalf("admin attendance: %v", a)
	}
	sv := p.must("GET", "/api/v1/dashboard/summary", supTok, nil, 200)
	if sv["team_size"].(float64) != 1 || sv["approvals"].(map[string]any)["leaves"].(float64) != 1 || sv["headcount"] != nil || sv["payroll"] != nil {
		t.Fatalf("supervisor summary must be team-scoped: %v", sv)
	}
	if s2 := p.must("GET", "/api/v1/dashboard/summary", sup2Tok, nil, 200); s2["approvals"].(map[string]any)["leaves"].(float64) != 0 || s2["team_size"].(float64) != 1 {
		t.Fatalf("the other supervisor must not see Ravi's leave: %v", s2)
	}
	ev := p.must("GET", "/api/v1/dashboard/summary", empTok, nil, 200)
	if ev["open_tickets"].(float64) != 1 || ev["urgent_announcements"].(float64) != 1 || ev["check_in"].(map[string]any)["state"] != "NOT_CHECKED_IN" || ev["approvals"] != nil || ev["headcount"] != nil {
		t.Fatalf("employee summary: %v", ev)
	}
	p.must("POST", "/api/v1/attendance/check-in", empTok, nil, 201)
	p.clk.set(time.Date(2026, 12, 5, 12, 0, 0, 0, ist))
	if ev = p.must("GET", "/api/v1/dashboard/summary", empTok, nil, 200); ev["check_in"].(map[string]any)["state"] != "CHECKED_IN" {
		t.Fatalf("after check-in: %v", ev["check_in"])
	}
	if a := p.must("GET", "/api/v1/dashboard/summary", p.admin, nil, 200)["attendance"].(map[string]any); a["present"].(float64) != 1 || a["not_checked_in"].(float64) != 3 {
		t.Fatalf("admin attendance after check-in: %v", a)
	}
	p.must("GET", "/api/v1/dashboard/summary", "", nil, 401)
	if bd := p.must("GET", "/api/v1/dashboard/summary", bTok, nil, 200); bd["headcount"].(map[string]any)["active"].(float64) != 0 || bd["approvals"].(map[string]any)["total"].(float64) != 0 {
		t.Fatalf("company B must see none of company A: %v", bd)
	}

	// ---- global search ----
	find := func(tok, q string) []map[string]any {
		return items(t, p.must("GET", "/api/v1/search?q="+q, tok, nil, 200), "results")
	}
	has := func(hits []map[string]any, typ, titleSub string) bool {
		for _, h := range hits {
			if h["type"] == typ && strings.Contains(str(h, "title"), titleSub) {
				return true
			}
		}
		return false
	}
	if r := find(p.admin, "ravi"); !has(r, "EMPLOYEE", "Ravi") {
		t.Fatalf("admin employee search: %v", r)
	}
	if r := find(p.admin, "operator"); len(r) < 4 { // matches by designation
		t.Fatalf("designation search: %v", r)
	}
	if r := find(p.admin, "TKT-000001"); !has(r, "TICKET", "TKT-000001") {
		t.Fatalf("ticket number search: %v", r)
	}
	if r := find(p.admin, "cutoff"); !has(r, "ANNOUNCEMENT", "Payroll cutoff") {
		t.Fatalf("announcement search: %v", r)
	}
	if r := find(supTok, "test"); !has(r, "EMPLOYEE", "Ravi") || has(r, "EMPLOYEE", "Nina") || has(r, "EMPLOYEE", "Omar") {
		t.Fatalf("supervisor must only find the direct team: %v", r)
	}
	if r := find(supTok, "payslip"); has(r, "TICKET", "Payslip query") { // tickets are private to the raiser and admins
		t.Fatalf("supervisor must not see a report's ticket: %v", r)
	}
	if r := find(supTok, "balance"); has(r, "TICKET", "Leave balance") {
		t.Fatalf("supervisor must not see another team's ticket: %v", r)
	}
	if r := find(empTok, "payslip"); !has(r, "TICKET", "Payslip query") || !has(r, "MODULE", "My Payslips") {
		t.Fatalf("employee search: %v", r)
	}
	if r := find(empTok, "test"); has(r, "EMPLOYEE", "Nina") || has(r, "EMPLOYEE", "Ravi") {
		t.Fatalf("employees cannot search colleagues: %v", r)
	}
	if r := find(empTok, "balance"); has(r, "TICKET", "Leave balance") {
		t.Fatalf("employee must not see someone else's ticket: %v", r)
	}
	if r := find(bTok, "ravi"); len(r) != 0 {
		t.Fatalf("company B must find nothing: %v", r)
	}
	for _, q := range []string{"a", "", strings.Repeat("x", 65)} {
		p.must("GET", "/api/v1/search?q="+q, p.admin, nil, 422)
	}
	if r := find(p.admin, "%25%25"); len(r) != 0 { // a literal % is not a wildcard
		t.Fatalf("wildcards must be escaped: %v", r)
	}
	if r := find(p.admin, "'%3B%20DROP%20TABLE%20employees%3B--"); len(r) != 0 {
		t.Fatalf("injection must be inert: %v", r)
	}
	p.must("GET", "/api/v1/search?q=ravi", "", nil, 401)
}

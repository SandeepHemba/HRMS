//go:build integration

package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Project master: CRUD and validation, employee assignment, and the project filter on
// the employee list and the team attendance view for Admin and Supervisor.
func TestProjectMasterAndFilters(t *testing.T) {
	p := newP2(t)
	ist := time.FixedZone("IST", 5*3600+1800)

	desg := p.must("POST", "/api/v1/org/designations", p.admin, map[string]any{"code": "OPR", "name": "Operator", "id_prefix": "OPR"}, 201)
	shift := p.must("POST", "/api/v1/org/shifts", p.admin, map[string]any{"code": "GEN", "name": "General", "start_time": "09:00", "end_time": "18:00"}, 201)
	loc := p.must("POST", "/api/v1/org/locations", p.admin, map[string]any{"code": "PUN", "name": "Pune Plant"}, 201)
	g, s, l := str(desg, "id"), str(shift, "id"), str(loc, "id")

	// ---- master CRUD and validation ---------------------------------------------
	alpha := p.must("POST", "/api/v1/org/projects", p.admin, map[string]any{"code": "alpha-1", "name": "Alpha Tower", "client_name": "Acme Builders", "location_id": l, "start_date": "2026-01-01", "end_date": "2026-12-31"}, 201)
	if str(alpha, "code") != "ALPHA-1" || str(alpha, "status") != "ACTIVE" || str(alpha, "start_date") != "2026-01-01" {
		t.Fatalf("project not normalised: %v", alpha)
	}
	beta := p.must("POST", "/api/v1/org/projects", p.admin, map[string]any{"code": "BETA", "name": "Beta Bridge", "status": "PLANNED"}, 201)
	p.must("POST", "/api/v1/org/projects", p.admin, map[string]any{"code": "ALPHA-1", "name": "Dup"}, 409)
	p.must("POST", "/api/v1/org/projects", p.admin, map[string]any{"code": "bad code!", "name": "x"}, 422)
	p.must("POST", "/api/v1/org/projects", p.admin, map[string]any{"code": "BAD1", "name": "x", "start_date": "2026-05-01", "end_date": "2026-04-01"}, 422)
	p.must("POST", "/api/v1/org/projects", p.admin, map[string]any{"code": "BAD2", "name": "x", "location_id": uuid.NewString()}, 422)
	p.must("POST", "/api/v1/org/projects", p.admin, map[string]any{"code": "BAD3", "name": "x", "status": "DONE"}, 422)
	aID, bID := str(alpha, "id"), str(beta, "id")
	upd := p.must("PUT", "/api/v1/org/projects/"+bID, p.admin, map[string]any{"code": "BETA", "name": "Beta Bridge II", "status": "ACTIVE"}, 200)
	if str(upd, "name") != "Beta Bridge II" || str(upd, "status") != "ACTIVE" {
		t.Fatalf("update not applied: %v", upd)
	}

	// ---- assignment --------------------------------------------------------------
	sup := p.hire("Sita", "sita@acme.co", "SUPERVISOR", "", s, g, "")
	body := func(first, email, project string) map[string]any {
		return map[string]any{"first_name": first, "email": email, "designation_id": g, "doj": "2026-01-05", "role": "EMPLOYEE", "supervisor_id": str(sup, "id"), "shift_id": s, "project_id": project}
	}
	e1 := p.must("POST", "/api/v1/employees", p.admin, body("Ravi", "ravi@acme.co", aID), 201)
	e2 := p.must("POST", "/api/v1/employees", p.admin, body("Mina", "mina@acme.co", bID), 201)
	p.must("POST", "/api/v1/employees", p.admin, body("Zed", "zed@acme.co", uuid.NewString()), 422) // unknown project
	if got := p.must("GET", "/api/v1/employees/"+str(e1, "id"), p.admin, nil, 200); str(got, "project_code") != "ALPHA-1" {
		t.Fatalf("employee should carry its project: %v", got)
	}
	e1Tok, e2Tok := p.activate(e1), p.activate(e2)
	supTok := p.activate(sup)

	list := func(q string) []any { return p.must("GET", "/api/v1/employees?"+q, p.admin, nil, 200)["items"].([]any) }
	if n := len(list("project_id=" + aID)); n != 1 {
		t.Fatalf("employees on alpha: %d", n)
	}
	if n := len(list("")); n != 3 {
		t.Fatalf("all employees: %d", n)
	}

	// A completed project takes no new people, but its current members stay.
	p.must("PUT", "/api/v1/org/projects/"+aID, p.admin, map[string]any{"code": "ALPHA-1", "name": "Alpha Tower", "status": "COMPLETED"}, 200)
	p.must("POST", "/api/v1/employees", p.admin, body("Late", "late@acme.co", aID), 422)
	p.must("PUT", "/api/v1/employees/"+str(e1, "id"), p.admin, body("Ravi", "ravi@acme.co", aID), 200)
	if projects := p.must("GET", "/api/v1/org/projects", p.admin, nil, 200)["items"].([]any); len(projects) != 2 {
		t.Fatalf("project list: %d", len(projects))
	} else {
		for _, it := range projects {
			m := it.(map[string]any)
			if str(m, "id") == aID && m["employee_count"].(float64) != 1 {
				t.Fatalf("employee_count: %v", m)
			}
		}
	}

	// ---- attendance filter for Admin and Supervisor -------------------------------
	p.clk.set(time.Date(2026, 3, 10, 9, 0, 0, 0, ist))
	p.must("POST", "/api/v1/attendance/check-in", e1Tok, nil, 201)
	p.must("POST", "/api/v1/attendance/check-in", e2Tok, nil, 201)
	team := func(tok, q string) []any {
		return p.must("GET", "/api/v1/attendance/team?from=2026-03-10&to=2026-03-10"+q, tok, nil, 200)["items"].([]any)
	}
	for _, tok := range []string{p.admin, supTok} {
		if all := team(tok, ""); len(all) < 2 {
			t.Fatalf("unfiltered team view: %d", len(all))
		}
		only := team(tok, "&project_id="+aID)
		if len(only) != 1 || fmt.Sprint(only[0].(map[string]any)["project_code"]) != "ALPHA-1" {
			t.Fatalf("project filter: %v", only)
		}
	}
	p.must("GET", "/api/v1/attendance/team?project_id=not-a-uuid", p.admin, nil, 422)

	// ---- access control ------------------------------------------------------------
	p.must("POST", "/api/v1/org/projects", e1Tok, map[string]any{"code": "NOPE2", "name": "x"}, 403)
	p.must("POST", "/api/v1/org/projects", supTok, map[string]any{"code": "NOPE", "name": "x"}, 403)
}

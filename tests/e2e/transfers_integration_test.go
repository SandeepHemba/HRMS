//go:build integration

package e2e

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// Transfer and promotion history: recorded by the action and, automatically, by a profile edit.
func TestTransferPromotionHistory(t *testing.T) {
	p := newP2(t)
	mk := func(path string, body map[string]any) string {
		return str(p.must("POST", "/api/v1/org/"+path, p.admin, body, 201), "id")
	}
	desg := mk("designations", map[string]any{"code": "OPR", "name": "Operator", "id_prefix": "OPR"})
	senior := mk("designations", map[string]any{"code": "SNR", "name": "Senior Operator", "id_prefix": "SNR"})
	shift := mk("shifts", map[string]any{"code": "GEN", "name": "General", "start_time": "09:00", "end_time": "18:00"})
	deptA := mk("departments", map[string]any{"code": "OPS", "name": "Operations"})
	deptB := mk("departments", map[string]any{"code": "QA", "name": "Quality"})
	locA := mk("locations", map[string]any{"code": "PUN", "name": "Pune Plant"})
	locB := mk("locations", map[string]any{"code": "MUM", "name": "Mumbai Plant"})
	live := mk("projects", map[string]any{"code": "LIVE", "name": "Live"})
	closed := mk("projects", map[string]any{"code": "OLD", "name": "Old", "status": "COMPLETED"})

	sup := p.hire("Sita", "sita@acme.co", "SUPERVISOR", "", shift, desg, locA)
	emp := p.must("POST", "/api/v1/employees", p.admin, map[string]any{"first_name": "Ravi", "email": "ravi@acme.co", "designation_id": desg, "department_id": deptA, "location_id": locA,
		"shift_id": shift, "supervisor_id": str(sup, "id"), "doj": "2026-01-05", "role": "EMPLOYEE"}, 201)
	id := str(emp, "id")
	path := "/api/v1/employees/" + id + "/transfers"
	supTok, empTok := p.activate(sup), p.activate(emp)
	items := func(tok, path string) []any { return p.must("GET", path, tok, nil, 200)["items"].([]any) }
	if n := len(items(p.admin, path)); n != 0 {
		t.Fatalf("a new hire has no history, got %d", n)
	}
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")

	// ---- the action ------------------------------------------------------------------
	p.must("POST", path, p.admin, map[string]any{"effective_date": "2026-02-01", "remarks": "x"}, 422)                                              // nothing changes
	p.must("POST", path, p.admin, map[string]any{"effective_date": "2026-02-01", "department_id": deptB}, 422)                                      // remarks required
	p.must("POST", path, p.admin, map[string]any{"effective_date": "2099-01-01", "remarks": "x", "department_id": deptB}, 422)                      // future
	p.must("POST", path, p.admin, map[string]any{"effective_date": "2025-12-31", "remarks": "x", "department_id": deptB}, 422)                      // before joining
	p.must("POST", path, p.admin, map[string]any{"effective_date": "2026-02-01", "remarks": "x", "project_id": closed}, 422)                        // completed project
	p.must("POST", path, p.admin, map[string]any{"effective_date": "2026-02-01", "remarks": "x", "project_id": uuid.NewString()}, 422)              // unknown
	p.must("POST", path, p.admin, map[string]any{"type": "PROMOTION", "effective_date": "2026-02-01", "remarks": "x", "department_id": deptB}, 422) // wrong type
	p.must("POST", path, supTok, map[string]any{"effective_date": "2026-02-01", "remarks": "x", "department_id": deptB}, 403)
	p.must("POST", path, "", map[string]any{}, 401)
	if n := len(items(p.admin, path)); n != 0 {
		t.Fatalf("rejected requests must leave no history, got %d", n)
	}

	got := p.must("POST", path, p.admin, map[string]any{"effective_date": "2026-02-01", "remarks": "Moved to quality", "department_id": deptB, "project_id": live}, 201)
	if str(got, "department") != "Quality" || str(got, "project_code") != "LIVE" {
		t.Fatalf("transfer not applied: %v", got)
	}
	p.must("POST", path, p.admin, map[string]any{"type": "PROMOTION", "effective_date": "2026-04-01", "remarks": "Annual promotion", "designation_id": senior}, 201)
	// ---- a profile edit records itself --------------------------------------------------
	upd := map[string]any{"first_name": "Ravi", "email": "ravi@acme.co", "designation_id": senior, "department_id": deptB, "location_id": locB, "project_id": live,
		"shift_id": shift, "supervisor_id": str(sup, "id"), "doj": "2026-01-05", "role": "EMPLOYEE"}
	p.must("PUT", "/api/v1/employees/"+id, p.admin, upd, 200)
	upd["first_name"] = "Ravindra" // a rename moves nobody
	p.must("PUT", "/api/v1/employees/"+id, p.admin, upd, 200)

	hist := items(p.admin, path)
	if len(hist) != 3 {
		t.Fatalf("want 3 movements, got %d: %v", len(hist), hist)
	}
	first := hist[0].(map[string]any) // newest effective date first: the profile edit (today)
	if str(first, "type") != "TRANSFER" || str(first, "source") != "PROFILE_UPDATE" || str(first, "effective_date") != today || first["location"] == nil || first["designation"] != nil {
		t.Fatalf("profile-edit movement: %v", first)
	}
	if loc := first["location"].(map[string]any); loc["from"] != "Pune Plant" || loc["to"] != "Mumbai Plant" {
		t.Fatalf("location change: %v", loc)
	}
	promo := hist[1].(map[string]any)
	if str(promo, "type") != "PROMOTION" || str(promo, "remarks") != "Annual promotion" || str(promo, "approved_by") == "" || promo["department"] != nil {
		t.Fatalf("promotion: %v", promo)
	}
	if d := promo["designation"].(map[string]any); d["from"] != "Operator" || d["to"] != "Senior Operator" {
		t.Fatalf("designation change: %v", d)
	}
	move := hist[2].(map[string]any)
	if str(move, "type") != "TRANSFER" || str(move, "effective_date") != "2026-02-01" || move["project"].(map[string]any)["to"] != "LIVE" {
		t.Fatalf("transfer: %v", move)
	}

	// a combined change is typed as such
	p.must("POST", path, p.admin, map[string]any{"effective_date": today, "remarks": "Both", "department_id": deptA, "designation_id": desg}, 201)
	if top := items(p.admin, path)[0].(map[string]any); str(top, "type") != "TRANSFER_AND_PROMOTION" {
		t.Fatalf("combined type: %v", top)
	}

	// ---- audit trail with previous and new values --------------------------------------------
	if n := p.auditCount("EMPLOYEE_TRANSFERRED"); n < 2 {
		t.Fatalf("transfer audit entries: %d", n)
	}
	if n := p.auditCount("EMPLOYEE_PROMOTED"); n != 1 {
		t.Fatalf("promotion audit entries: %d", n)
	}
	// ---- who can read it ------------------------------------------------------------------------
	if n := len(items(supTok, path)); n != 4 { // the supervisor's own report
		t.Fatalf("supervisor view: %d", n)
	}
	if n := len(items(empTok, "/api/v1/employees/me/transfers")); n != 4 {
		t.Fatalf("own history: %d", n)
	}
	p.must("GET", path, empTok, nil, 403)
	p.must("POST", path, empTok, map[string]any{"effective_date": today, "remarks": "x", "department_id": deptB}, 403)
	p.must("GET", "/api/v1/employees/"+str(sup, "id")+"/transfers", supTok, nil, 200)
	other := p.hire("Other", "other@acme.co", "SUPERVISOR", "", shift, desg, locA)
	p.must("GET", "/api/v1/employees/"+str(other, "id")+"/transfers", supTok, nil, 404) // not a report
}

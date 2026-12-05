//go:build integration

package e2e

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestBulkImportUsersRolesAndAuditViewer(t *testing.T) {
	p := newP2(t)
	ctx := context.Background()
	p.clk.set(time.Date(2026, 12, 5, 10, 0, 0, 0, time.FixedZone("IST", 5*3600+1800)))

	desg := p.must("POST", "/api/v1/org/designations", p.admin, map[string]any{"code": "OPR", "name": "Operator", "id_prefix": "OPR"}, 201)
	shift := p.must("POST", "/api/v1/org/shifts", p.admin, map[string]any{"code": "GEN", "name": "General", "start_time": "09:00", "end_time": "18:00"}, 201)
	gID, sID := str(desg, "id"), str(shift, "id")
	p.hire("Sita", "sita@acme.co", "SUPERVISOR", "", sID, gID, "")

	upload := func(path, tok, csv string) (int, map[string]any) { return p.upload(path, tok, "import.csv", []byte(csv)) }

	hdr := "first_name,last_name,gender,dob,email,mobile,designation_code,department_code,location_code,shift_code,supervisor_emp_code,doj,role\n"
	good := hdr +
		"Asha,Verma,FEMALE,1995-04-12,asha@acme.co,9876543210,OPR,,,GEN,,2026-12-01,EMPLOYEE\n" +
		"Bad,Row,,,not-an-email,12,NOPE,,,,,2026-12-01,\n" +
		"Dup,Email,,,asha@acme.co,,OPR,,,,,2026-12-01,\n" +
		"Ravi,Kumar,MALE,,ravi@acme.co,9123456789,OPR,,,,,2026-12-02,EMPLOYEE\n"

	empTok := p.activate(p.hire("Emp", "emp@acme.co", "EMPLOYEE", "", sID, gID, ""))
	if code, _ := upload("/api/v1/employees/bulk-import?mode=preview", empTok, good); code != 403 {
		t.Fatalf("employees must not import: %d", code)
	}
	if code, _ := upload("/api/v1/employees/bulk-import?mode=preview", p.admin, "first_name\nx\n"); code != 422 {
		t.Fatalf("missing columns must be rejected: %d", code)
	}
	code, prev := upload("/api/v1/employees/bulk-import?mode=preview", p.admin, good)
	if code != 200 || num(prev, "total") != 4 || num(prev, "valid") != 2 || num(prev, "invalid") != 2 || num(prev, "created") != 0 {
		t.Fatalf("preview: %d %v", code, prev)
	}
	rows := items(t, prev, "rows")
	if rows[1]["status"] != "ERROR" || rows[1]["errors"].(map[string]any)["designation_code"] == nil || rows[1]["errors"].(map[string]any)["email"] == nil {
		t.Fatalf("row errors: %v", rows[1])
	}
	if rows[2]["errors"].(map[string]any)["email"] != "already used" {
		t.Fatalf("in-file duplicate: %v", rows[2])
	}
	var n int
	if err := p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM employees WHERE email IN ('asha@acme.co','ravi@acme.co')`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("preview must not write: %d %v", n, err)
	}
	code, done := upload("/api/v1/employees/bulk-import?mode=commit", p.admin, good)
	if code != 200 || num(done, "created") != 2 || num(done, "invalid") != 2 {
		t.Fatalf("commit: %d %v", code, done)
	}
	for _, r := range items(t, done, "rows") {
		if r["status"] == "CREATED" && (str(r, "emp_code") == "" || len(str(r, "temporary_password")) < 10) {
			t.Fatalf("created row needs an ID and a temporary password: %v", r)
		}
	}
	_, again := upload("/api/v1/employees/bulk-import?mode=preview", p.admin, good)
	if num(again, "valid") != 0 {
		t.Fatalf("re-import must flag duplicates: %v", again)
	}

	// ---- users, roles ----
	list := p.must("GET", "/api/v1/admin/users?q=asha", p.admin, nil, 200)
	us := items(t, list, "items")
	if len(us) != 1 || us[0]["role"] != "EMPLOYEE" || us[0]["must_change_password"] != true {
		t.Fatalf("users: %v", list)
	}
	uid := str(us[0], "id")
	p.must("GET", "/api/v1/admin/users", empTok, nil, 403)
	p.must("PUT", "/api/v1/admin/users/"+uid+"/role", p.admin, map[string]any{"role": "PLATFORM_ADMIN"}, 422)
	p.must("PUT", "/api/v1/admin/users/"+uid+"/role", p.admin, map[string]any{"role": "EMPLOYEE"}, 409)
	up := p.must("PUT", "/api/v1/admin/users/"+uid+"/role", p.admin, map[string]any{"role": "SUPERVISOR", "reason": "promoted"}, 200)
	if up["role"] != "SUPERVISOR" {
		t.Fatalf("role change: %v", up)
	}
	var adminID string
	if err := p.env.Owner.QueryRow(ctx, `SELECT id::text FROM users WHERE company_id=$1 AND role='COMPANY_ADMIN'`, p.co).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	p.must("PUT", "/api/v1/admin/users/"+adminID+"/role", p.admin, map[string]any{"role": "EMPLOYEE"}, 409) // own role
	rp := p.must("POST", "/api/v1/admin/users/"+uid+"/reset-password", p.admin, nil, 200)
	if len(str(rp, "temporary_password")) < 10 || rp["must_change_password"] != true {
		t.Fatalf("reset: %v", rp)
	}
	if _, err := p.env.Owner.Exec(ctx, `UPDATE users SET failed_attempts=5, locked_until=now()+interval '1 hour' WHERE id=$1`, uid); err != nil {
		t.Fatal(err)
	}
	if l := items(t, p.must("GET", "/api/v1/admin/users?locked=true", p.admin, nil, 200), "items"); len(l) != 1 {
		t.Fatalf("locked filter: %v", l)
	}
	if ul := p.must("POST", "/api/v1/admin/users/"+uid+"/unlock", p.admin, nil, 200); ul["locked"] != false || num(ul, "failed_attempts") != 0 {
		t.Fatalf("unlock: %v", ul)
	}
	p.must("POST", "/api/v1/admin/users/"+uid+"/totp/disable", p.admin, map[string]any{"reason": "lost phone"}, 409) // not enabled
	p.must("POST", "/api/v1/admin/users/00000000-0000-0000-0000-000000000000/unlock", p.admin, nil, 404)

	roles := items(t, p.must("GET", "/api/v1/admin/roles", p.admin, nil, 200), "items")
	if len(roles) != 3 || roles[0]["role"] != "COMPANY_ADMIN" || len(roles[0]["permissions"].([]any)) < 5 {
		t.Fatalf("roles: %v", roles)
	}

	// ---- audit viewer ----
	all := p.must("GET", "/api/v1/admin/audit-logs?from_date=2026-12-01&to_date=2026-12-31&page_size=100", p.admin, nil, 200)
	if num(all, "total") < 6 {
		t.Fatalf("audit total: %v", all["total"])
	}
	byAction := p.must("GET", "/api/v1/admin/audit-logs?action=USER_ROLE_CHANGED", p.admin, nil, 200)
	ai := items(t, byAction, "items")
	if len(ai) != 1 || ai[0]["entity_type"] != "user" || ai[0]["reason"] != "promoted" || ai[0]["actor_name"] == nil {
		t.Fatalf("filter by action: %v", byAction)
	}
	if et := items(t, p.must("GET", "/api/v1/admin/audit-logs?entity_type=employee&action=EMPLOYEE_BULK_IMPORT", p.admin, nil, 200), "items"); len(et) != 1 {
		t.Fatalf("filter by entity type: %v", et)
	}
	if byActor := items(t, p.must("GET", "/api/v1/admin/audit-logs?actor_user_id="+adminID+"&action=USER_PASSWORD_RESET", p.admin, nil, 200), "items"); len(byActor) != 1 {
		t.Fatalf("filter by actor: %v", byActor)
	}
	if none := items(t, p.must("GET", "/api/v1/admin/audit-logs?from_date=2027-01-01", p.admin, nil, 200), "items"); len(none) != 0 {
		t.Fatalf("date range: %v", none)
	}
	p.must("GET", "/api/v1/admin/audit-logs?from_date=bad", p.admin, nil, 422)
	p.must("GET", "/api/v1/admin/audit-logs?from_date=2026-12-10&to_date=2026-12-01", p.admin, nil, 422)
	p.must("GET", "/api/v1/admin/audit-logs", empTok, nil, 403)
	fc := p.must("GET", "/api/v1/admin/audit-logs/facets", p.admin, nil, 200)
	if !strings.Contains(strings.Join(strs(fc["actions"]), ","), "USER_ROLE_CHANGED") {
		t.Fatalf("facets: %v", fc)
	}
}

func strs(v any) (out []string) {
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return
}

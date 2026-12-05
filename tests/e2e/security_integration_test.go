//go:build integration

package e2e

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// hidden asserts a request is refused for authorization reasons: 403 or 404 (never 200, never a 5xx).
func (p *p2) hidden(what, method, path, tok string, body any) {
	p.t.Helper()
	code, out := p.do(method, path, tok, body)
	if code != 403 && code != 404 {
		p.t.Errorf("%s: %s %s -> %d (want 403/404) %v", what, method, path, code, out["error"])
	}
}

// TestSecurityAuthorizationRegression exercises tenant isolation, reporting-chain scoping,
// horizontal and vertical privilege escalation, token replay and malformed payloads.
func TestSecurityAuthorizationRegression(t *testing.T) {
	p := newP2(t)
	ist := time.FixedZone("IST", 5*3600+1800)
	p.clk.set(time.Date(2026, 12, 5, 10, 0, 0, 0, ist))
	const fa, fm, fe = "/api/v1/admin/finance", "/api/v1/finance", "/api/v1/finance/team"
	const inv, pay = "/api/v1/admin/inventory", "/api/v1/admin/payroll"

	// ---- company A: org, people --------------------------------------------------
	desg := p.must("POST", "/api/v1/org/designations", p.admin, map[string]any{"code": "OPR", "name": "Operator", "id_prefix": "OPR"}, 201)
	shift := p.must("POST", "/api/v1/org/shifts", p.admin, map[string]any{"code": "GEN", "name": "General", "start_time": "09:00", "end_time": "18:00"}, 201)
	gID, sID := str(desg, "id"), str(shift, "id")
	sup := p.hire("Sita", "sita@acme.co", "SUPERVISOR", "", sID, gID, "")
	sup2 := p.hire("Omar", "omar@acme.co", "SUPERVISOR", "", sID, gID, "")
	emp := p.hire("Ravi", "ravi@acme.co", "EMPLOYEE", str(sup, "id"), sID, gID, "")
	oth := p.hire("Nina", "nina@acme.co", "EMPLOYEE", str(sup2, "id"), sID, gID, "")
	supTok, sup2Tok, empTok, othTok := p.activate(sup), p.activate(sup2), p.activate(emp), p.activate(oth)
	empID, othID := str(emp, "id"), str(oth, "id")

	// ---- company B: its own admin -------------------------------------------------
	coB := "00000000-0000-4000-8000-00000000beef"
	p.sql(`INSERT INTO companies (id, code, legal_name, trade_name, gstin, pan, gst_state_code, registered_address, contact_email, contact_mobile, status)
		VALUES ($1,'BETA001','Beta','Beta','29AAGFF2194N1Z5','AAGFF2194N','29','2 Lake Road, Bengaluru','b@beta.co','+919876543211','ACTIVE')`, coB)
	p.sql(`INSERT INTO users (company_id, role, full_name, email, password_hash) SELECT $1,'COMPANY_ADMIN','B Admin','adm@beta.co',password_hash FROM users WHERE email='adm@acme.co'`, coB)
	bTok := p.login(map[string]any{"company_code": "BETA001", "identifier": "adm@beta.co", "password": p.pw})

	// ---- company A: records owned by Ravi (and one of Nina's) ----------------------
	lt := p.must("POST", "/api/v1/leave/types", p.admin, map[string]any{"code": "LWP", "name": "Leave Without Pay", "paid": false, "tracked": false, "accrual": "NONE"}, 201)
	leave := p.must("POST", "/api/v1/leave/applications", empTok, map[string]any{"leave_type_id": str(lt, "id"), "from_date": "2026-12-14", "to_date": "2026-12-15", "reason": "family function"}, 201)
	leaveID := str(leave, "id")
	in, out := time.Date(2026, 12, 3, 9, 0, 0, 0, ist).UTC().Format(time.RFC3339), time.Date(2026, 12, 3, 18, 0, 0, 0, ist).UTC().Format(time.RFC3339)
	reg := p.must("POST", "/api/v1/attendance/regularizations", empTok, map[string]any{"business_date": "2026-12-03", "req_in": in, "req_out": out, "reason": "forgot to check out"}, 201)
	regID := str(reg, "id")

	p.must("POST", fa+"/loan-heads", p.admin, map[string]any{"code": "PL", "name": "Personal loan", "category": "LOAN", "max_amount_paise": 10000000, "max_tenure_months": 12}, 201)
	pl := items(t, p.must("GET", fa+"/loan-heads", p.admin, nil, 200), "items")[0]
	loan := p.must("POST", fm+"/my-loans", empTok, map[string]any{"head_id": str(pl, "id"), "principal_paise": 1000000, "tenure_months": 4, "reason": "medical"}, 201)
	loanID := str(loan, "id")
	adv := p.must("POST", fm+"/my-advances", empTok, map[string]any{"program_name": "Field camp", "purpose": "travel", "requested_paise": 500000}, 201)
	advID := str(adv, "id")
	tkt := p.must("POST", fa+"/expense-heads", p.admin, map[string]any{"code": "TKT", "name": "Tickets", "expense_type": "TRAVEL_ACTUAL"}, 201)
	claim := p.must("POST", fm+"/my-claims", empTok, map[string]any{"title": "Trip", "lines": []any{map[string]any{"expense_head_id": str(tkt, "id"), "expense_date": "2026-11-20", "description": "bus", "amount_paise": 30000}}}, 201)
	claimID := str(claim, "id")
	lineID := str(items(t, claim, "lines")[0], "id")

	store := p.must("POST", inv+"/stores", p.admin, map[string]any{"code": "MAIN", "name": "Main store"}, 201)
	cap := p.must("POST", inv+"/items", p.admin, map[string]any{"code": "CAP", "name": "Cap", "item_type": "ACCESSORY", "unit_cost_paise": 10000}, 201)
	p.must("POST", inv+"/stock/receipts", p.admin, map[string]any{"store_id": str(store, "id"), "item_id": str(cap, "id"), "size": "", "qty": 10, "unit_cost_paise": 10000, "supplier": "Acme", "invoice_no": "I-1"}, 201)
	al := p.must("POST", inv+"/allocations", p.admin, map[string]any{"employee_id": empID, "item_id": str(cap, "id"), "store_id": str(store, "id"), "size": "", "qty": 1, "issue_date": "2026-12-05"}, 201)
	allocID := str(al, "id")
	vouchers := items(t, p.must("GET", inv+"/vouchers", p.admin, nil, 200), "items")
	if len(vouchers) == 0 {
		t.Fatal("expected vouchers")
	}
	voucherID := str(vouchers[0], "id")

	// payroll: a locked November run gives each employee a payslip
	structure := map[string]any{"effective_from": "2026-01-05", "components": []any{map[string]any{"head_code": "BASIC", "amount_paise": 3000000}, map[string]any{"head_code": "HRA"}}}
	for _, id := range []string{empID, othID, str(sup, "id")} {
		p.must("POST", pay+"/employees/"+id+"/structure", p.admin, structure, 201)
		for d := 1; d <= 30; d++ {
			day := time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC)
			if day.Weekday() == time.Sunday {
				continue
			}
			p.sql(`INSERT INTO att_daily (company_id, employee_id, business_date, status, worked_min) VALUES ($1,$2,$3,'PRESENT'::att_day_status,480)`, p.co, id, day)
		}
	}
	run := p.must("POST", pay+"/runs", p.admin, map[string]any{"month": 11, "year": 2026}, 201)
	runID := str(run["run"].(map[string]any), "id")
	p.must("POST", pay+"/runs/"+runID+"/process", p.admin, nil, 200)
	p.must("POST", pay+"/runs/"+runID+"/lock", p.admin, nil, 200)
	empSlips := items(t, p.must("GET", "/api/v1/payroll/my-payslips", empTok, nil, 200), "items")
	othSlips := items(t, p.must("GET", "/api/v1/payroll/my-payslips", othTok, nil, 200), "items")
	if len(empSlips) != 1 || len(othSlips) != 1 {
		t.Fatalf("payslips: %d %d", len(empSlips), len(othSlips))
	}
	empSlip, othSlip := str(empSlips[0], "id"), str(othSlips[0], "id")
	decl := p.must("POST", "/api/v1/payroll/my-tax-declaration", empTok, map[string]any{"regime": "OLD", "declarations": map[string]any{"sec_80c_paise": 15000000}}, 200)
	declID := str(decl["declaration"].(map[string]any), "id")

	// ============ 1. cross-tenant: company B's admin against company A's ids ============
	t.Run("cross-tenant IDOR", func(t *testing.T) {
		for _, c := range []struct{ what, method, path string }{
			{"employee", "GET", "/api/v1/employees/" + empID},
			{"employee update", "PUT", "/api/v1/employees/" + empID},
			{"leave approve", "POST", "/api/v1/leave/applications/" + leaveID + "/approve"},
			{"leave cancel", "POST", "/api/v1/leave/applications/" + leaveID + "/cancel"},
			{"regularization approve", "POST", "/api/v1/attendance/regularizations/" + regID + "/approve"},
			{"loan", "GET", fa + "/loans/" + loanID},
			{"loan decide", "POST", fa + "/loans/" + loanID + "/decide"},
			{"loan disburse", "POST", fa + "/loans/" + loanID + "/disburse"},
			{"program advance decide", "POST", fa + "/program-advances/" + advID + "/decide"},
			{"expense claim", "GET", fa + "/expense-claims/" + claimID},
			{"expense claim decide", "POST", fa + "/expense-claims/" + claimID + "/decide"},
			{"receipt", "GET", fa + "/receipts/" + lineID},
			{"payroll run", "GET", pay + "/runs/" + runID},
			{"payroll lock", "POST", pay + "/runs/" + runID + "/lock"},
			{"salary structure", "GET", pay + "/employees/" + empID + "/structure"},
			{"employee payroll profile", "GET", pay + "/employees/" + empID + "/profile"},
			{"tax declaration verify", "POST", pay + "/tds-declarations/" + declID + "/verify"},
			{"allocation", "POST", inv + "/allocations/" + allocID + "/return"},
			{"allocation damage", "POST", inv + "/allocations/" + allocID + "/damage-loss"},
			{"voucher", "GET", inv + "/vouchers/" + voucherID},
			{"employee sizes", "GET", inv + "/employees/" + empID + "/sizes"},
			{"user role", "PUT", "/api/v1/admin/users/" + empID + "/role"},
		} {
			var body any
			if c.method != "GET" {
				body = map[string]any{"approve": true, "remarks": "x", "role": "SUPERVISOR", "kind": "LOST", "qty": 1, "status": "VERIFIED", "first_name": "x"}
			}
			code, _ := p.do(c.method, c.path, bTok, body)
			if code == 200 || code == 201 || code >= 500 {
				t.Errorf("%s: company B reached company A data: %s %s -> %d", c.what, c.method, c.path, code)
			}
		}
		// lists never leak the other tenant's rows
		for _, path := range []string{fa + "/loans", fa + "/expense-claims", pay + "/runs", inv + "/vouchers", inv + "/allocations", "/api/v1/employees", "/api/v1/leave/applications", "/api/v1/admin/audit-logs"} {
			code, out := p.do("GET", path, bTok, nil)
			if code != 200 {
				t.Errorf("%s -> %d", path, code)
				continue
			}
			if rows, _ := out["items"].([]any); path != "/api/v1/admin/audit-logs" && path != "/api/v1/employees" && len(rows) != 0 {
				t.Errorf("%s leaked %d rows to company B", path, len(rows))
			}
			if strings.Contains(toJSON(out), empID) || strings.Contains(toJSON(out), loanID) {
				t.Errorf("%s leaked company A identifiers", path)
			}
		}
	})

	// ============ 2. supervisor boundary: Omar supervises Nina, not Ravi ============
	t.Run("supervisor outside the reporting chain", func(t *testing.T) {
		p.hidden("leave approve", "POST", "/api/v1/leave/applications/"+leaveID+"/approve", sup2Tok, map[string]any{"remarks": "ok"})
		p.hidden("leave reject", "POST", "/api/v1/leave/applications/"+leaveID+"/reject", sup2Tok, map[string]any{"remarks": "not approved"})
		p.hidden("regularization approve", "POST", "/api/v1/attendance/regularizations/"+regID+"/approve", sup2Tok, nil)
		p.hidden("loan view", "GET", fe+"/loans/"+loanID, sup2Tok, nil)
		p.hidden("loan review", "POST", fe+"/loans/"+loanID+"/review", sup2Tok, map[string]any{"approve": true})
		p.hidden("advance review", "POST", fe+"/program-advances/"+advID+"/review", sup2Tok, map[string]any{"approve": true})
		p.hidden("claim view", "GET", fe+"/expense-claims/"+claimID, sup2Tok, nil)
		p.hidden("claim review", "POST", fe+"/expense-claims/"+claimID+"/review", sup2Tok, map[string]any{"approve": true})
		p.hidden("leave balances", "GET", "/api/v1/leave/balances?employee_id="+empID, sup2Tok, nil)
		if code, out := p.do("GET", "/api/v1/leave/applications", sup2Tok, nil); code != 200 || strings.Contains(toJSON(out), leaveID) {
			t.Errorf("supervisor list leaked a stranger's leave: %d", code)
		}
		if code, out := p.do("GET", "/api/v1/attendance/regularizations", sup2Tok, nil); code != 200 || strings.Contains(toJSON(out), regID) {
			t.Errorf("supervisor regularization list leaked a stranger: %d", code)
		}
		// the rightful supervisor still can
		p.must("GET", fe+"/loans/"+loanID, supTok, nil, 200)
	})

	// ============ 3. employee: horizontal and vertical escalation =====================
	t.Run("employee privilege escalation", func(t *testing.T) {
		// horizontal: Nina against Ravi's records
		p.hidden("loan", "GET", fm+"/my-loans/"+loanID, othTok, nil)
		p.hidden("claim", "GET", fm+"/my-claims/"+claimID, othTok, nil)
		p.hidden("claim submit", "POST", fm+"/my-claims/"+claimID+"/submit", othTok, nil)
		p.hidden("receipt", "GET", fm+"/receipts/"+lineID, othTok, nil)
		p.hidden("payslip", "GET", "/api/v1/payroll/my-payslips/"+empSlip, othTok, nil)
		p.hidden("payslip pdf", "GET", "/api/v1/payroll/my-payslips/"+empSlip+"/pdf", othTok, nil)
		p.hidden("uniform confirm", "POST", "/api/v1/inventory/my-allocations/"+allocID+"/confirm", othTok, nil)
		p.hidden("leave cancel", "POST", "/api/v1/leave/applications/"+leaveID+"/cancel", othTok, map[string]any{"reason": "x"})
		p.hidden("regularization cancel", "POST", "/api/v1/attendance/regularizations/"+regID+"/cancel", othTok, nil)
		if code, out := p.do("GET", "/api/v1/leave/applications", othTok, nil); code != 200 || strings.Contains(toJSON(out), leaveID) {
			t.Errorf("employee leave list leaked: %d", code)
		}
		if code, out := p.do("GET", "/api/v1/inventory/my-allocations", othTok, nil); code != 200 || strings.Contains(toJSON(out), allocID) {
			t.Errorf("employee allocation list leaked: %d", code)
		}
		p.must("GET", "/api/v1/payroll/my-payslips/"+othSlip, othTok, nil, 200) // own slip is fine
		// vertical: admin and supervisor routes
		for _, path := range []string{"/api/v1/admin/users", "/api/v1/admin/audit-logs", "/api/v1/admin/roles", fa + "/loans", fa + "/expense-claims", pay + "/runs",
			pay + "/tds-declarations", inv + "/vouchers", inv + "/stock", "/api/v1/employees/bulk-import/template", fe + "/loans", "/api/v1/attendance/team"} {
			p.hidden("employee on "+path, "GET", path, empTok, nil)
		}
		p.hidden("employee approves leave", "POST", "/api/v1/leave/applications/"+leaveID+"/approve", empTok, nil)
		p.hidden("employee decides loan", "POST", fa+"/loans/"+loanID+"/decide", empTok, map[string]any{"approve": true})
		p.hidden("employee posts voucher", "POST", inv+"/vouchers", empTok, map[string]any{"voucher_type": "PAYMENT"})
		p.hidden("employee locks run", "POST", pay+"/runs/"+runID+"/lock", empTok, nil)
		p.hidden("employee changes role", "PUT", "/api/v1/admin/users/"+othID+"/role", empTok, map[string]any{"role": "COMPANY_ADMIN"})
		p.hidden("supervisor on admin payroll", "GET", pay+"/runs", supTok, nil)
		p.hidden("supervisor changes role", "PUT", "/api/v1/admin/users/"+empID+"/role", supTok, map[string]any{"role": "COMPANY_ADMIN"})
		p.hidden("supervisor on platform", "GET", "/api/v1/platform/companies", supTok, nil)
		p.hidden("admin on platform", "GET", "/api/v1/platform/companies", p.admin, nil)
	})

	// ============ 4. tokens ===========================================================
	t.Run("token replay and expiry", func(t *testing.T) {
		code, s1 := p.do("POST", "/api/v1/auth/login", "", map[string]any{"company_code": "ACME001", "identifier": "adm@acme.co", "password": p.pw})
		if code != 200 {
			t.Fatalf("login %d", code)
		}
		r1 := s1["refresh_token"].(string)
		code, s2 := p.do("POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": r1})
		if code != 200 {
			t.Fatalf("refresh %d", code)
		}
		p.must("GET", "/api/v1/auth/me", s2["access_token"].(string), nil, 200)
		if code, _ := p.do("POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": r1}); code != 401 { // replay of a rotated token
			t.Errorf("rotated refresh token replay -> %d", code)
		}
		// replay revoked the whole family, so the newer pair is dead too
		if code, _ := p.do("POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": s2["refresh_token"].(string)}); code != 401 {
			t.Errorf("family not revoked: %d", code)
		}
		if code, _ := p.do("GET", "/api/v1/auth/me", s2["access_token"].(string), nil); code != 401 {
			t.Errorf("access token of a revoked family still valid: %d", code)
		}
		// forged / unsigned tokens
		for name, bad := range map[string]string{
			"alg none":  "eyJhbGciOiJub25lIiwidHlwIjoiSldUIn0.eyJzdWIiOiIxIiwicm9sZSI6IkNPTVBBTllfQURNSU4ifQ.",
			"tampered":  empTok + "x",
			"empty":     "",
			"truncated": empTok[:len(empTok)/2],
		} {
			if code, _ := p.do("GET", "/api/v1/auth/me", bad, nil); code != 401 {
				t.Errorf("%s token -> %d", name, code)
			}
		}
	})

	// ============ 5. payloads =========================================================
	t.Run("malformed and oversized payloads", func(t *testing.T) {
		big := bytes.Repeat([]byte("a"), (1<<20)+1024)
		req := httptest.NewRequest("POST", fm+"/my-loans", bytes.NewReader(append(append([]byte(`{"reason":"`), big...), []byte(`"}`)...)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+empTok)
		req.RemoteAddr = "203.0.113.9:4444"
		w := httptest.NewRecorder()
		p.h.ServeHTTP(w, req)
		if w.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("1 MB+ JSON body -> %d (want 413)", w.Code)
		}
		// unknown field is rejected, not silently ignored
		if code, _ := p.do("POST", fm+"/my-loans", empTok, map[string]any{"head_id": str(pl, "id"), "principal_paise": 1000000, "tenure_months": 4, "reason": "medical", "status": "DISBURSED"}); code != 400 {
			t.Errorf("unknown JSON field -> %d (want 400)", code)
		}
		if code, _ := p.do("PUT", "/api/v1/admin/users/"+othID+"/role", p.admin, map[string]any{"role": "EMPLOYEE", "is_admin": true}); code != 400 {
			t.Errorf("unknown JSON field on role change -> %d (want 400)", code)
		}
		// pagination: negative and huge values
		for _, q := range []string{"page=-1", "page_size=-5", "page_size=0", "page=abc"} {
			if code, _ := p.do("GET", "/api/v1/admin/users?"+q, p.admin, nil); code != 400 {
				t.Errorf("users?%s -> %d (want 400)", q, code)
			}
		}
		_, big2 := p.do("GET", "/api/v1/admin/users?page_size=100000", p.admin, nil)
		if n, _ := big2["page_size"].(float64); n != 100 {
			t.Errorf("page_size must be capped at 100, got %v", big2["page_size"])
		}
		// receipts are checked by content, not by name
		recLine := p.must("POST", fa+"/expense-heads", p.admin, map[string]any{"code": "FOOD", "name": "Meals", "expense_type": "FOOD", "requires_receipt": true}, 201)
		c2 := p.must("POST", fm+"/my-claims", empTok, map[string]any{"title": "Meals", "lines": []any{map[string]any{"expense_head_id": str(recLine, "id"), "expense_date": "2026-11-20", "description": "lunch", "amount_paise": 20000}}}, 201)
		path := fm + "/my-claims/" + str(c2, "id") + "/lines/" + str(items(t, c2, "lines")[0], "id") + "/receipt"
		if code, _ := p.upload(path, empTok, "receipt.pdf", []byte("MZ\x90\x00 this is really an executable")); code != 400 {
			t.Errorf("exe renamed to pdf -> %d (want 400)", code)
		}
		if code, _ := p.upload(path, empTok, "receipt.png", []byte("%PDF-1.4 receipt")); code != 400 {
			t.Errorf("pdf named png -> %d (want 400)", code)
		}
		if code, _ := p.upload(path, empTok, "receipt.exe", []byte("%PDF-1.4 receipt")); code != 400 {
			t.Errorf("unsupported extension -> %d (want 400)", code)
		}
		if code, _ := p.upload(path, empTok, "receipt.pdf", append([]byte("%PDF-1.4 "), bytes.Repeat([]byte("x"), 5<<20)...)); code != 400 && code != 413 {
			t.Errorf("over 5 MB receipt -> %d (want 400/413)", code)
		}
		if code, out := p.upload(path, empTok, "receipt.pdf", []byte("%PDF-1.4 receipt")); code != 201 {
			t.Errorf("genuine pdf -> %d %v", code, out)
		}
	})

}

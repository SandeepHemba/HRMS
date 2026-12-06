//go:build integration

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"testing"
	"time"
)

var (
	pdfBytes = []byte("%PDF-1.4\n1 0 obj\n<< /Type /Catalog >>\nendobj\ntrailer\n<< /Root 1 0 R >>\n%%EOF\n")
	pngBytes = append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), make([]byte, 40)...)
)

func (p *p2) peopleSetup() (empTok, othTok, supTok, sup2Tok, bTok string, ids map[string]string) {
	desg := p.must("POST", "/api/v1/org/designations", p.admin, map[string]any{"code": "OPR", "name": "Operator", "id_prefix": "OPR"}, 201)
	shift := p.must("POST", "/api/v1/org/shifts", p.admin, map[string]any{"code": "GEN", "name": "General", "start_time": "09:00", "end_time": "18:00"}, 201)
	gID, sID := str(desg, "id"), str(shift, "id")
	sup := p.hire("Sita", "sita@acme.co", "SUPERVISOR", "", sID, gID, "")
	sup2 := p.hire("Omar", "omar@acme.co", "SUPERVISOR", "", sID, gID, "")
	emp := p.hire("Ravi", "ravi@acme.co", "EMPLOYEE", str(sup, "id"), sID, gID, "")
	oth := p.hire("Nina", "nina@acme.co", "EMPLOYEE", str(sup2, "id"), sID, gID, "")
	supTok, sup2Tok, empTok, othTok = p.activate(sup), p.activate(sup2), p.activate(emp), p.activate(oth)
	coB := "00000000-0000-4000-8000-00000000beef"
	p.sql(`INSERT INTO companies (id, code, legal_name, trade_name, gstin, pan, gst_state_code, registered_address, contact_email, contact_mobile, status)
		VALUES ($1,'BETA001','Beta','Beta','29AAGFF2194N1Z5','AAGFF2194N','29','2 Lake Road, Bengaluru','b@beta.co','+919876543211','ACTIVE')`, coB)
	p.sql(`INSERT INTO users (company_id, role, full_name, email, password_hash) SELECT $1,'COMPANY_ADMIN','B Admin','adm@beta.co',password_hash FROM users WHERE email='adm@acme.co'`, coB)
	bTok = p.login(map[string]any{"company_code": "BETA001", "identifier": "adm@beta.co", "password": p.pw})
	return empTok, othTok, supTok, sup2Tok, bTok, map[string]string{"emp": str(emp, "id"), "oth": str(oth, "id"), "sup": str(sup, "id"), "sup2": str(sup2, "id"), "desg": gID, "shift": sID}
}

func TestPeopleAnnouncementsTicketsDocuments(t *testing.T) {
	p := newP2(t)
	ist := time.FixedZone("IST", 5*3600+1800)
	p.clk.set(time.Date(2026, 12, 5, 10, 0, 0, 0, ist))
	empTok, othTok, _, _, bTok, ids := p.peopleSetup()
	const a, m = "/api/v1/admin/people", "/api/v1/people"

	// ---- announcements ----
	dept := p.must("POST", "/api/v1/org/departments", p.admin, map[string]any{"code": "OPS", "name": "Operations"}, 201)
	all := p.must("POST", a+"/announcements", p.admin, map[string]any{"title": "Diwali holiday", "body": "Office closed on 12 Nov.", "priority": "URGENT"}, 201)
	p.must("POST", a+"/announcements", p.admin, map[string]any{"title": "Ops only", "body": "Shift roster change.", "target_department_id": str(dept, "id")}, 201)
	p.must("POST", a+"/announcements", p.admin, map[string]any{"title": "Old", "body": "x", "expires_at": "2020-01-01T00:00:00Z"}, 422)
	p.must("POST", a+"/announcements", p.admin, map[string]any{"title": "Extra", "body": "x", "published_by": "someone"}, 400) // unknown field
	p.must("POST", a+"/announcements", empTok, map[string]any{"title": "Mine", "body": "x"}, 403)
	feed := items(t, p.must("GET", m+"/announcements", empTok, nil, 200), "items")
	if len(feed) != 1 || str(feed[0], "title") != "Diwali holiday" {
		t.Fatalf("employee outside the department must see only the company-wide post: %v", feed)
	}
	p.must("POST", a+"/announcements/"+str(all, "id")+"/withdraw", p.admin, nil, 200)
	if f := items(t, p.must("GET", m+"/announcements", othTok, nil, 200), "items"); len(f) != 0 {
		t.Fatalf("withdrawn post still visible: %v", f)
	}
	if f := items(t, p.must("GET", a+"/announcements", bTok, nil, 200), "items"); len(f) != 0 {
		t.Fatalf("company B sees company A announcements: %v", f)
	}
	p.hidden("B withdraws A's post", "POST", a+"/announcements/"+str(all, "id")+"/withdraw", bTok, nil)

	// ---- tickets ----
	tk := p.must("POST", m+"/tickets", empTok, map[string]any{"category": "PAYROLL", "subject": "Wrong deduction", "description": "Loan EMI deducted twice."}, 201)
	if str(tk, "ticket_number") != "TKT-000001" || str(tk, "status") != "OPEN" {
		t.Fatalf("ticket: %v", tk)
	}
	tk2 := p.must("POST", m+"/tickets", othTok, map[string]any{"category": "LEAVE", "subject": "Balance", "description": "Please check my balance."}, 201)
	if str(tk2, "ticket_number") != "TKT-000002" {
		t.Fatalf("ticket 2: %v", tk2)
	}
	tid := str(tk, "id")
	p.must("POST", m+"/tickets", empTok, map[string]any{"category": "BOGUS", "subject": "x", "description": "y"}, 422)
	p.hidden("employee reads another's ticket", "GET", m+"/tickets/"+str(tk2, "id"), empTok, nil)
	p.hidden("employee replies on another's ticket", "POST", m+"/tickets/"+str(tk2, "id")+"/messages", empTok, map[string]any{"message": "hi"})
	p.hidden("employee uses admin inbox", "GET", a+"/tickets", empTok, nil)
	if l := items(t, p.must("GET", m+"/tickets", empTok, nil, 200), "items"); len(l) != 1 {
		t.Fatalf("employee should see only own ticket: %v", l)
	}
	if c, _ := p.upload(m+"/tickets/"+tid+"/attachment", empTok, "proof.pdf", []byte("not really a pdf")); c != 400 {
		t.Fatalf("spoofed attachment must be refused, got %d", c)
	}
	if c, out := p.upload(m+"/tickets/"+tid+"/attachment", empTok, "proof.pdf", pdfBytes); c != 201 || out["has_attachment"] != true {
		t.Fatalf("attachment: %d %v", c, out)
	}
	if c, _ := p.upload(m+"/tickets/"+str(tk2, "id")+"/attachment", empTok, "proof.pdf", pdfBytes); c != 404 && c != 403 {
		t.Fatalf("attaching to another's ticket: %d", c)
	}
	p.hidden("other employee reads attachment", "GET", m+"/tickets/"+tid+"/attachment", othTok, nil)
	p.must("GET", a+"/tickets/"+tid+"/attachment", p.admin, nil, 200)
	r := p.must("POST", a+"/tickets/"+tid+"/messages", p.admin, map[string]any{"message": "Checking with finance."}, 201)
	if str(r, "status") != "IN_PROGRESS" {
		t.Fatalf("admin reply should open work: %v", r)
	}
	p.must("PUT", a+"/tickets/"+tid, p.admin, map[string]any{"status": "RESOLVED"}, 200)
	r = p.must("POST", m+"/tickets/"+tid+"/messages", empTok, map[string]any{"message": "Still wrong"}, 201)
	if str(r, "status") != "OPEN" || len(r["messages"].([]any)) != 2 {
		t.Fatalf("employee reply should reopen: %v", r)
	}
	p.must("PUT", a+"/tickets/"+tid, p.admin, map[string]any{"status": "CLOSED"}, 200)
	p.must("POST", m+"/tickets/"+tid+"/messages", empTok, map[string]any{"message": "later"}, 409)
	p.must("PUT", a+"/tickets/"+tid, p.admin, map[string]any{"status": "BOGUS"}, 422)
	p.hidden("company B reads ticket", "GET", a+"/tickets/"+tid, bTok, nil)
	if l := items(t, p.must("GET", a+"/tickets", bTok, nil, 200), "items"); len(l) != 0 {
		t.Fatalf("company B sees tickets: %v", l)
	}
	if l := items(t, p.must("GET", a+"/tickets?status=CLOSED", p.admin, nil, 200), "items"); len(l) != 1 {
		t.Fatalf("status filter: %v", l)
	}

	// ---- documents ----
	if c, _ := p.uploadForm(m+"/documents", empTok, map[string]string{"doc_type": "PAN", "title": "PAN"}, "pan.pdf", []byte("MZ\x90\x00 executable")); c != 400 {
		t.Fatalf("non-document bytes accepted: %d", c)
	}
	if c, _ := p.uploadForm(m+"/documents", empTok, map[string]string{"doc_type": "PAN", "title": "PAN"}, "pan.png", pdfBytes); c != 400 {
		t.Fatalf("extension/content mismatch accepted: %d", c)
	}
	if c, _ := p.uploadForm(m+"/documents", empTok, map[string]string{"doc_type": "PAN", "title": "PAN"}, "pan.exe", pdfBytes); c != 400 {
		t.Fatalf("exe extension accepted: %d", c)
	}
	if c, out := p.upload(m+"/documents", empTok, "pan.pdf", pdfBytes); c != 422 {
		t.Fatalf("missing doc_type/title must be 422: %d %v", c, out)
	}
	up := func(path, tok, docType, title, name string, data []byte) (int, map[string]any) {
		return p.uploadForm(path, tok, map[string]string{"doc_type": docType, "title": title}, name, data)
	}
	c, d := up(m+"/documents", empTok, "PAN", "PAN card", "pan.pdf", pdfBytes)
	if c != 201 || d["is_verified"] != false {
		t.Fatalf("upload: %d %v", c, d)
	}
	if c, _ := up(m+"/documents", empTok, "NOPE", "x", "pan.pdf", pdfBytes); c != 422 {
		t.Fatalf("bad doc_type: %d", c)
	}
	if c, _ := up(m+"/documents", empTok, "PAN", "big", "pan.pdf", append(append([]byte{}, pdfBytes...), make([]byte, 5<<20)...)); c != 400 && c != 413 {
		t.Fatalf("oversize accepted: %d", c)
	}
	did := str(d, "id")
	p.must("GET", m+"/documents/"+did+"/url", empTok, nil, 200)
	p.hidden("other employee reads document", "GET", m+"/documents/"+did+"/url", othTok, nil)
	p.hidden("other employee deletes document", "DELETE", m+"/documents/"+did, othTok, nil)
	p.hidden("employee uses admin vault", "GET", a+"/documents", empTok, nil)
	p.hidden("company B reads document", "GET", a+"/documents/"+did+"/url", bTok, nil)
	p.hidden("company B verifies document", "POST", a+"/documents/"+did+"/verify", bTok, nil)
	p.hidden("employee verifies own document", "POST", a+"/documents/"+did+"/verify", empTok, nil)
	if l := items(t, p.must("GET", m+"/documents", othTok, nil, 200), "items"); len(l) != 0 {
		t.Fatalf("other employee lists vault: %v", l)
	}
	p.must("GET", a+"/documents/"+did+"/url", p.admin, nil, 200)
	v := p.must("POST", a+"/documents/"+did+"/verify", p.admin, nil, 200)
	if v["is_verified"] != true {
		t.Fatalf("verify: %v", v)
	}
	p.must("DELETE", m+"/documents/"+did, empTok, nil, 409)
	// administrator uploads an offer letter on behalf of the employee; employees and other tenants cannot
	if c, out := up("/api/v1/admin/people/employee-documents/"+ids["emp"], p.admin, "OFFER_LETTER", "Offer letter", "offer.png", pngBytes); c != 201 {
		t.Fatalf("admin upload: %d %v", c, out)
	}
	if c, _ := up("/api/v1/admin/people/employee-documents/"+ids["emp"], empTok, "OFFER_LETTER", "Offer", "offer.png", pngBytes); c != 403 {
		t.Fatalf("employee used admin upload: %d", c)
	}
	if c, _ := up("/api/v1/admin/people/employee-documents/"+ids["emp"], bTok, "OFFER_LETTER", "Offer", "offer.png", pngBytes); c != 404 {
		t.Fatalf("company B uploaded for A's employee: %d", c)
	}
	mine := items(t, p.must("GET", m+"/documents", empTok, nil, 200), "items")
	if len(mine) != 2 {
		t.Fatalf("vault should hold both documents: %v", mine)
	}
	if l := items(t, p.must("GET", a+"/documents?verified=true", p.admin, nil, 200), "items"); len(l) != 1 {
		t.Fatalf("verified filter: %v", l)
	}
	p.must("GET", a+"/documents?verified=maybe", p.admin, nil, 422)
	var unv string
	for _, x := range mine {
		if x["is_verified"] == false {
			unv = str(x, "id")
		}
	}
	p.must("DELETE", m+"/documents/"+unv, empTok, nil, 204)
	if n := p.auditCount("document.verify"); n != 1 {
		t.Fatalf("verification must be audited, got %d", n)
	}
}

func (p *p2) auditCount(action string) (n int) {
	if err := p.env.Owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_logs WHERE company_id=$1 AND action=$2`, p.co, action).Scan(&n); err != nil {
		p.t.Fatal(err)
	}
	return n
}

// uploadForm posts a multipart form with text fields and one file, as the browser does.
func (p *p2) uploadForm(path, tok string, fields map[string]string, filename string, data []byte) (int, map[string]any) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	fw, _ := mw.CreateFormFile("file", filename)
	_, _ = fw.Write(data)
	_ = mw.Close()
	req := httptest.NewRequest("POST", path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+tok)
	req.RemoteAddr = "203.0.113.9:4444"
	w := httptest.NewRecorder()
	p.h.ServeHTTP(w, req)
	out := map[string]any{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestPeoplePerformanceReviews(t *testing.T) {
	p := newP2(t)
	ist := time.FixedZone("IST", 5*3600+1800)
	p.clk.set(time.Date(2026, 12, 5, 10, 0, 0, 0, ist))
	empTok, othTok, supTok, sup2Tok, bTok, ids := p.peopleSetup()
	const a, m, tm = "/api/v1/admin/people/performance", "/api/v1/people/performance", "/api/v1/people/team/performance"

	cy := map[string]any{"name": "FY26 H1", "period_start": "2026-10-01", "period_end": "2026-12-31", "self_review_deadline": "2026-12-20", "manager_review_deadline": "2026-12-31"}
	p.must("POST", a+"/cycles", empTok, cy, 403)
	p.must("POST", a+"/cycles", p.admin, map[string]any{"name": "Bad", "period_start": "2026-10-01", "period_end": "2026-09-01", "self_review_deadline": "2026-12-20", "manager_review_deadline": "2026-12-31"}, 422)
	p.must("POST", a+"/cycles", p.admin, map[string]any{"name": "Bad", "period_start": "2026-10-01", "period_end": "2026-12-31", "self_review_deadline": "2026-12-20", "manager_review_deadline": "2026-12-01"}, 422)
	c := p.must("POST", a+"/cycles", p.admin, cy, 201)
	cid := str(c, "id")
	p.must("POST", a+"/cycles", p.admin, cy, 409)
	p.must("PUT", a+"/cycles/"+cid, p.admin, map[string]any{"name": "FY26 H1", "period_start": "2026-10-01", "period_end": "2026-12-31", "self_review_deadline": "2026-12-22", "manager_review_deadline": "2026-12-31"}, 200)

	goal := func(tok, emp string, w int) (int, map[string]any) {
		return p.do("POST", tm+"/goals", tok, map[string]any{"cycle_id": cid, "employee_id": emp, "title": "Reduce rework", "target_metric": "<2%", "weightage_pct": w})
	}
	if code, _ := goal(supTok, ids["emp"], 50); code != 409 {
		t.Fatalf("goals need an active cycle, got %d", code)
	}
	p.must("POST", a+"/cycles/"+cid+"/close", p.admin, nil, 409) // DRAFT cannot close
	act := p.must("POST", a+"/cycles/"+cid+"/activate", p.admin, nil, 200)
	if num(act, "reviews") != 4 {
		t.Fatalf("one review per working employee: %v", act)
	}
	p.must("POST", a+"/cycles/"+cid+"/activate", p.admin, nil, 409)
	p.must("PUT", a+"/cycles/"+cid, bTok, cy, 404)

	// goals: reporting chain only, weightage <= 100
	code, g := goal(supTok, ids["emp"], 60)
	if code != 201 {
		t.Fatalf("assign goal: %d %v", code, g)
	}
	gid := str(g, "id")
	if code, _ := goal(supTok, ids["emp"], 50); code != 422 {
		t.Fatalf("weightage over 100 accepted: %d", code)
	}
	for who, tok := range map[string]string{"another supervisor": sup2Tok, "employee": empTok} {
		if code, _ := goal(tok, ids["emp"], 10); code != 403 && code != 404 {
			t.Fatalf("%s assigned a goal: %d", who, code)
		}
	}
	if code, _ := goal(supTok, ids["oth"], 10); code != 404 {
		t.Fatalf("supervisor assigned a goal outside the team: %d", code)
	}
	p.hidden("another supervisor edits goal", "PUT", tm+"/goals/"+gid, sup2Tok, map[string]any{"progress_pct": 90})
	p.hidden("another employee updates progress", "PUT", m+"/goals/"+gid+"/progress", othTok, map[string]any{"progress_pct": 90})
	p.must("PUT", m+"/goals/"+gid+"/progress", empTok, map[string]any{"progress_pct": 101}, 422)
	p.must("PUT", m+"/goals/"+gid+"/progress", empTok, map[string]any{"progress_pct": 40, "status": "COMPLETED"}, 400) // unknown field
	r := p.must("PUT", m+"/goals/"+gid+"/progress", empTok, map[string]any{"progress_pct": 40}, 200)
	if num(r, "progress_pct") != 40 || str(r, "status") != "IN_PROGRESS" {
		t.Fatalf("progress: %v", r)
	}
	if r = p.must("PUT", tm+"/goals/"+gid, supTok, map[string]any{"progress_pct": 100}, 200); str(r, "status") != "COMPLETED" {
		t.Fatalf("100%% should complete: %v", r)
	}
	team := items(t, p.must("GET", tm+"?cycle_id="+cid, supTok, nil, 200), "items")
	if len(team) != 1 || str(team[0], "employee_id") != ids["emp"] || len(team[0]["goals"].([]any)) != 1 {
		t.Fatalf("team view must hold only direct reports: %v", team)
	}
	p.must("GET", tm+"?cycle_id="+cid, empTok, nil, 403)
	p.must("GET", tm, supTok, nil, 422)

	// review: self first, then manager, within the chain
	reviewID := str(team[0], "id")
	p.must("POST", tm+"/reviews/"+reviewID+"/score", supTok, map[string]any{"manager_rating": 4}, 409) // no self-appraisal yet
	p.must("POST", m+"/cycles/"+cid+"/self-review", empTok, map[string]any{"self_rating": 6}, 422)
	p.must("POST", m+"/cycles/"+cid+"/self-review", empTok, map[string]any{"self_rating": 5, "self_comments": "Met every target", "manager_rating": 5}, 400)
	r = p.must("POST", m+"/cycles/"+cid+"/self-review", empTok, map[string]any{"self_rating": 5, "self_comments": "Met every target"}, 200)
	if str(r, "status") != "PENDING_MANAGER" {
		t.Fatalf("self-review: %v", r)
	}
	p.must("POST", m+"/cycles/"+cid+"/self-review", empTok, map[string]any{"self_rating": 5}, 409)
	mine := items(t, p.must("GET", m, empTok, nil, 200), "items")
	if len(mine) != 1 || mine[0]["manager_rating"] != nil {
		t.Fatalf("manager feedback must stay hidden until complete: %v", mine)
	}
	p.hidden("another supervisor scores", "POST", tm+"/reviews/"+reviewID+"/score", sup2Tok, map[string]any{"manager_rating": 1})
	p.hidden("employee scores own review", "POST", tm+"/reviews/"+reviewID+"/score", empTok, map[string]any{"manager_rating": 5})
	p.hidden("admin scores", "POST", tm+"/reviews/"+reviewID+"/score", p.admin, map[string]any{"manager_rating": 5})
	p.hidden("company B scores", "POST", tm+"/reviews/"+reviewID+"/score", bTok, map[string]any{"manager_rating": 5})
	p.must("POST", tm+"/reviews/"+reviewID+"/score", supTok, map[string]any{"manager_rating": 0}, 422)
	r = p.must("POST", tm+"/reviews/"+reviewID+"/score", supTok, map[string]any{"manager_rating": 3, "manager_comments": "Strong but rework is high"}, 200)
	if str(r, "status") != "COMPLETED" || num(r, "final_rating") != 3 {
		t.Fatalf("score: %v", r)
	}
	p.must("POST", tm+"/reviews/"+reviewID+"/score", supTok, map[string]any{"manager_rating": 4}, 409)
	mine = items(t, p.must("GET", m, empTok, nil, 200), "items")
	if num(mine[0], "final_rating") != 3 || str(mine[0], "manager_comments") == "" {
		t.Fatalf("completed review must be visible to the employee: %v", mine[0])
	}
	if l := items(t, p.must("GET", m, othTok, nil, 200), "items"); len(l) != 1 || l[0]["final_rating"] != nil {
		t.Fatalf("other employee sees their own review only: %v", l)
	}

	// admin overview and deadlines
	ov := p.must("GET", a+"/cycles/"+cid+"/overview", p.admin, nil, 200)
	if len(items(t, ov, "items")) != 4 || num(ov["cycle"].(map[string]any), "completed") != 1 {
		t.Fatalf("overview: %v", ov)
	}
	p.hidden("company B overview", "GET", a+"/cycles/"+cid+"/overview", bTok, nil)
	p.hidden("employee overview", "GET", a+"/cycles/"+cid+"/overview", empTok, nil)
	p.clk.set(time.Date(2026, 12, 23, 10, 0, 0, 0, ist))
	p.must("POST", m+"/cycles/"+cid+"/self-review", othTok, map[string]any{"self_rating": 4}, 409) // self deadline (22 Dec) passed
	p.must("POST", a+"/cycles/"+cid+"/close", p.admin, nil, 200)
	p.must("PUT", m+"/goals/"+gid+"/progress", empTok, map[string]any{"progress_pct": 10}, 409)
	p.must("PUT", a+"/cycles/"+cid, p.admin, cy, 409)
	if p.auditCount("performance.review.score") != 1 || p.auditCount("performance.cycle.activate") != 1 {
		t.Fatal("performance actions must be audited")
	}
}

func TestPeopleInsurance(t *testing.T) {
	p := newP2(t)
	ist := time.FixedZone("IST", 5*3600+1800)
	p.clk.set(time.Date(2026, 12, 5, 10, 0, 0, 0, ist))
	empTok, othTok, _, _, bTok, ids := p.peopleSetup()
	const a, m = "/api/v1/admin/people/insurance", "/api/v1/people/insurance"

	pol := map[string]any{"policy_number": "GHI-001", "provider_name": "Star Health", "policy_type": "GROUP_HEALTH", "sum_insured_paise": 50000000, "employee_premium_paise": 25000, "employer_premium_paise": 75000, "valid_from": "2026-04-01", "valid_to": "2027-03-31"}
	p.must("POST", a+"/policies", empTok, pol, 403)
	p.must("POST", a+"/policies", p.admin, map[string]any{"policy_number": "X", "provider_name": "Y", "policy_type": "PET", "valid_from": "2026-04-01", "valid_to": "2027-03-31"}, 422)
	p.must("POST", a+"/policies", p.admin, map[string]any{"policy_number": "X", "provider_name": "Y", "policy_type": "CUSTOM", "valid_from": "2027-04-01", "valid_to": "2027-03-31"}, 422)
	p.must("POST", a+"/policies", p.admin, map[string]any{"policy_number": "X", "provider_name": "Y", "policy_type": "CUSTOM", "valid_from": "2026-04-01", "valid_to": "2027-03-31", "employee_premium_paise": -1}, 422)
	po := p.must("POST", a+"/policies", p.admin, pol, 201)
	p.must("POST", a+"/policies", p.admin, pol, 409)
	pid := str(po, "id")

	en := map[string]any{"policy_id": pid, "employee_id": ids["emp"], "member_card_number": "HC-1", "nominee_name": "Asha", "nominee_relation": "Spouse", "dependents": []map[string]any{{"name": "Kiran", "relation": "Child", "dob": "2020-01-01"}}}
	p.must("POST", a+"/enrollments", empTok, en, 403)
	p.must("POST", a+"/enrollments", bTok, en, 404)
	e := p.must("POST", a+"/enrollments", p.admin, en, 201)
	eid := str(e, "id")
	p.must("POST", a+"/enrollments", p.admin, en, 409)
	p.must("POST", a+"/enrollments", p.admin, map[string]any{"policy_id": pid, "employee_id": ids["oth"], "dependents": []map[string]any{{"name": "", "relation": "x"}}}, 422)
	if l := items(t, p.must("GET", a+"/enrollments?policy_id="+pid, p.admin, nil, 200), "items"); len(l) != 1 {
		t.Fatalf("enrollments: %v", l)
	}
	if n := num(p.must("GET", a+"/policies", p.admin, nil, 200)["items"].([]any)[0].(map[string]any), "enrolled"); n != 1 {
		t.Fatalf("enrolled count %d", n)
	}
	mine := items(t, p.must("GET", m, empTok, nil, 200), "items")
	if len(mine) != 1 || str(mine[0], "nominee_name") != "Asha" {
		t.Fatalf("my insurance: %v", mine)
	}
	if l := items(t, p.must("GET", m, othTok, nil, 200), "items"); len(l) != 0 {
		t.Fatalf("other employee sees another's cover: %v", l)
	}
	p.hidden("other employee edits nominee", "PUT", m+"/"+eid+"/nominee", othTok, map[string]any{"nominee_name": "Mallory", "nominee_relation": "Friend"})
	p.hidden("employee uses admin list", "GET", a+"/enrollments", empTok, nil)
	p.hidden("company B cancels enrollment", "POST", a+"/enrollments/"+eid+"/cancel", bTok, nil)
	p.must("PUT", m+"/"+eid+"/nominee", empTok, map[string]any{"nominee_name": "Asha Rao", "nominee_relation": "Spouse", "premium": 0}, 400)
	r := p.must("PUT", m+"/"+eid+"/nominee", empTok, map[string]any{"nominee_name": "Asha Rao", "nominee_relation": "Spouse"}, 200)
	if str(r, "nominee_name") != "Asha Rao" {
		t.Fatalf("nominee: %v", r)
	}
	p.must("POST", a+"/enrollments/"+eid+"/cancel", p.admin, nil, 200)
	p.must("POST", a+"/enrollments/"+eid+"/cancel", p.admin, nil, 404)
	p.must("PUT", m+"/"+eid+"/nominee", empTok, map[string]any{"nominee_name": "Z", "nominee_relation": "Spouse"}, 404)
	// re-enrol after cancel is allowed; an inactive or lapsed policy is not
	p.must("POST", a+"/enrollments", p.admin, en, 201)
	p.must("PUT", a+"/policies/"+pid, p.admin, map[string]any{"policy_number": "GHI-001", "provider_name": "Star Health", "policy_type": "GROUP_HEALTH", "valid_from": "2026-04-01", "valid_to": "2027-03-31", "is_active": false}, 200)
	p.must("POST", a+"/enrollments", p.admin, map[string]any{"policy_id": pid, "employee_id": ids["oth"]}, 409)
}

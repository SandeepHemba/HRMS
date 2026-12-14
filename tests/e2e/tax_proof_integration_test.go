//go:build integration

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
)

const myDecl = "/api/v1/payroll/my-tax-declaration"

var (
	pdfProof = []byte("%PDF-1.4\n% 80C receipt\n")
	pngProof = []byte("\x89PNG\r\n\x1a\n rent receipt")
)

// proof uploads one file against a section.
func (p *p2) proof(tok, section, filename string, data []byte, want int) map[string]any {
	p.t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	_ = w.WriteField("section", section)
	f, _ := w.CreateFormFile("file", filename)
	_, _ = f.Write(data)
	_ = w.Close()
	req := httptest.NewRequest(http.MethodPost, myDecl+"/proofs", &b)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+tok)
	req.RemoteAddr = "203.0.113.9:4444"
	rec := httptest.NewRecorder()
	p.h.ServeHTTP(rec, req)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != want {
		p.t.Fatalf("upload %s %s -> %d (want %d): %v", section, filename, rec.Code, want, out)
	}
	return out
}

func declLine(t *testing.T, decl map[string]any, section string) map[string]any {
	t.Helper()
	for _, l := range items(t, decl, "lines") {
		if str(l, "section") == section {
			return l
		}
	}
	t.Fatalf("no %s line: %v", section, decl)
	return nil
}

func TestTaxProofReviewDrivesTDS(t *testing.T) {
	s := newHardSetup(t)
	p := s.p
	ctx := context.Background()
	// a salary high enough to pay tax under the old regime
	p.must("POST", revPB+"/employees/"+s.empID+"/structure", p.admin, map[string]any{"effective_from": "2026-02-01", "components": []any{
		map[string]any{"head_code": "BASIC", "amount_paise": 20000000}, map[string]any{"head_code": "HRA"}, map[string]any{"head_code": "SPL_ALLOW", "amount_paise": 5000000}}}, 201)
	s.present(2026, 10)

	p.proof(s.empTok, "80C", "lic.pdf", pdfProof, 409) // nothing declared yet
	doc := map[string]any{"sec_80c_paise": 15000000, "sec_80d_paise": 2500000, "hra_rent_annual_paise": 48000000, "hra_metro": true, "landlord_pan": "ABCPE1234F"}
	submit := func() map[string]any {
		return p.must("POST", myDecl, s.empTok, map[string]any{"regime": "OLD", "declarations": doc}, 200)["declaration"].(map[string]any)
	}
	// above ₹1,00,000 a year the landlord's PAN is compulsory; up to it, it is not
	rent := func(paise int64, pan string, want int) {
		t.Helper()
		p.must("POST", myDecl, s.empTok, map[string]any{"regime": "OLD", "declarations": map[string]any{"hra_rent_annual_paise": paise, "landlord_pan": pan}}, want)
	}
	rent(10000001, "", 422)
	rent(48000000, "1234567890", 422)
	rent(10000000, "", 200)
	rent(10000001, "ABCPE1234F", 200)
	d := submit()
	id := str(d, "id")
	if len(items(t, d, "lines")) != 3 || str(declLine(t, d, "80C"), "status") != "PENDING" {
		t.Fatalf("lines: %v", d)
	}

	p.proof(s.empTok, "80C", "lic.exe", pdfProof, 422)
	p.proof(s.empTok, "80C", "lic.pdf", []byte("MZ not a pdf"), 422)
	p.proof(s.empTok, "OTHER", "x.pdf", pdfProof, 422) // nothing declared there
	d = p.proof(s.empTok, "80C", "lic.pdf", pdfProof, 201)
	d = p.proof(s.empTok, "HRA", "rent.png", pngProof, 201)
	pid := str(items(t, declLine(t, d, "80C"), "proofs")[0], "id")

	// the employee and HR can read the file back; nobody else
	for _, c := range []struct {
		path, tok string
	}{{myDecl + "/proofs/" + pid, s.empTok}, {revPB + "/tds-proofs/" + pid, p.admin}} {
		code, body, ct := p.raw("GET", c.path, c.tok)
		if code != 200 || ct != "application/pdf" || body != string(pdfProof) {
			t.Fatalf("%s -> %d %s", c.path, code, ct)
		}
	}
	if code, _, _ := p.raw("GET", myDecl+"/proofs/"+pid, s.supTok); code != 404 {
		t.Fatalf("another employee read the proof: %d", code)
	}
	if code, _, _ := p.raw("GET", revPB+"/tds-proofs/"+pid, s.empTok); code != 403 {
		t.Fatalf("employee on the review route: %d", code)
	}

	run := p.must("POST", revPB+"/runs", p.admin, map[string]any{"month": 10, "year": 2026}, 201)
	rid := str(run["run"].(map[string]any), "id")
	tds := func() int64 {
		t.Helper()
		for _, it := range items(t, p.must("GET", revPB+"/runs/"+rid, p.admin, nil, 200), "items") {
			if str(it, "employee_id") == s.empID {
				return num(it, "tds_paise")
			}
		}
		t.Fatal("no payslip")
		return 0
	}
	mode := func(m string) {
		t.Helper()
		p.must("PUT", revPB+"/tds-proof-settings", p.admin, map[string]any{"financial_year": "2026-27", "mode": m}, 200)
	}
	provisional := tds()
	if provisional <= 0 {
		t.Fatal("setup: the salary must be taxable")
	}
	// actual-proof mode: nothing counts until approved
	mode("ON")
	unproven := tds()
	if unproven <= provisional {
		t.Fatalf("proof mode must raise TDS while nothing is approved: %d -> %d", provisional, unproven)
	}
	mode("Q4") // October is not in the last quarter
	if tds() != provisional {
		t.Fatalf("Q4 mode must not touch October: %d", tds())
	}
	mode("OFF")

	review := func(section string, body map[string]any, want int) map[string]any {
		t.Helper()
		return p.must("POST", revPB+"/tds-declarations/"+id+"/lines/"+section+"/review", p.admin, body, want)
	}
	p.must("POST", revPB+"/tds-declarations/"+id+"/lines/80C/review", s.empTok, map[string]any{"status": "APPROVED", "verified_paise": 1}, 403)
	review("80C", map[string]any{"status": "APPROVED"}, 422)                             // amount needed
	review("80C", map[string]any{"status": "APPROVED", "verified_paise": 15000001}, 422) // more than declared
	review("80D", map[string]any{"status": "REJECTED"}, 422)                             // reason needed
	review("OTHER", map[string]any{"status": "APPROVED", "verified_paise": 1}, 404)

	d = review("80C", map[string]any{"status": "APPROVED", "verified_paise": 5000000}, 200)
	afterApprove := tds() // the draft run was recalculated
	if afterApprove <= provisional || str(d, "verification_status") != "PENDING" {
		t.Fatalf("approving less than declared must raise TDS: %d -> %d (%v)", provisional, afterApprove, d["verification_status"])
	}
	line := declLine(t, d, "80C")
	if num(line, "verified_paise") != 5000000 || str(line, "reviewed_by_name") == "" || str(line, "reviewed_at") == "" {
		t.Fatalf("review not recorded: %v", line)
	}
	p.proof(s.empTok, "80C", "more.pdf", pdfProof, 409)
	p.must("DELETE", myDecl+"/proofs/"+pid, s.empTok, nil, 409)

	d = review("80D", map[string]any{"status": "REJECTED", "remarks": "receipt is for the wrong year"}, 200)
	afterReject := tds()
	if afterReject <= afterApprove {
		t.Fatalf("a rejection must raise TDS: %d -> %d", afterApprove, afterReject)
	}
	// a new proof sends the rejected section back for review
	d = p.proof(s.empTok, "80D", "mediclaim.pdf", pdfProof, 201)
	if l := declLine(t, d, "80D"); str(l, "status") != "PENDING" || tds() != afterApprove {
		t.Fatalf("after a new proof: %v, TDS %d want %d", l, tds(), afterApprove)
	}
	added := str(items(t, declLine(t, d, "80D"), "proofs")[0], "id")
	p.must("DELETE", myDecl+"/proofs/"+added, s.empTok, nil, 200)
	review("80D", map[string]any{"status": "APPROVED", "verified_paise": 2500000}, 200)

	// the exemption follows the approved rent
	d = review("HRA", map[string]any{"status": "APPROVED", "verified_paise": 24000000}, 200)
	hra := declLine(t, d, "HRA")
	if num(hra, "verified_eligible_paise") >= num(hra, "declared_eligible_paise") || str(d, "verification_status") != "VERIFIED" {
		t.Fatalf("HRA review: %v %v", hra, d["verification_status"])
	}
	final := tds()

	// resubmitting keeps the reviews of unchanged sections and reopens the changed one
	doc["sec_80d_paise"] = 3000000
	d = submit()
	if str(declLine(t, d, "80C"), "status") != "APPROVED" || str(declLine(t, d, "80D"), "status") != "PENDING" || str(d, "verification_status") != "PENDING" {
		t.Fatalf("after resubmitting: %v", d["lines"])
	}

	// locking deducts what the reviews left
	review("80D", map[string]any{"status": "APPROVED", "verified_paise": 2500000}, 200)
	if tds() != final {
		t.Fatalf("TDS %d, want %d", tds(), final)
	}
	var n int
	if err := p.env.Owner.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE company_id=$1 AND action IN ('TAX_PROOF_UPLOADED','TAX_PROOF_APPROVED','TAX_PROOF_REJECTED','TAX_PROOF_REMOVED','TAX_PROOF_MODE_SET')`, p.co).Scan(&n); err != nil || n < 12 {
		t.Errorf("audit entries: %d %v", n, err)
	}
}

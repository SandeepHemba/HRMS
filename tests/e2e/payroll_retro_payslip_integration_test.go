//go:build integration

package e2e

import (
	"bytes"
	"compress/zlib"
	"context"
	"io"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
)

// pdfText returns the text of a PDF's compressed streams.
func pdfText(b []byte) string {
	var out strings.Builder
	for _, m := range regexp.MustCompile(`(?s)stream\r?\n(.*?)\r?\nendstream`).FindAllSubmatch(b, -1) {
		if r, err := zlib.NewReader(bytes.NewReader(m[1])); err == nil {
			d, _ := io.ReadAll(r)
			out.Write(d)
		}
	}
	return strings.NewReplacer(`\(`, "(", `\)`, ")").Replace(out.String()) // PDF strings escape parentheses
}

func storedPDF(t *testing.T, key string) []byte {
	t.Helper()
	v, ok := stored.Load(key)
	if !ok {
		t.Fatalf("nothing stored under %s", key)
	}
	return v.([]byte)
}

func sortedKeys(m map[string]any) []string {
	var k []string
	for key := range m {
		if key == "_headers" { // added by the test helper
			continue
		}
		k = append(k, key)
	}
	sort.Strings(k)
	return k
}

// Step 7: payment history, missed-attendance provenance and PDFs on payslips, plus the off-cycle receipt.
func TestRetroPayslipsAndReceipts(t *testing.T) {
	p := newP2(t)
	ctx := context.Background()
	ist := time.FixedZone("IST", 5*3600+1800)
	p.clk.set(time.Date(2026, 12, 5, 10, 0, 0, 0, ist))
	const base = "/api/v1/admin/payroll"
	const self = "/api/v1/payroll"

	desg := p.must("POST", "/api/v1/org/designations", p.admin, map[string]any{"code": "ENG", "name": "Engineer", "id_prefix": "ENG"}, 201)
	shift := p.must("POST", "/api/v1/org/shifts", p.admin, map[string]any{"code": "GEN", "name": "General", "start_time": "09:00", "end_time": "18:00"}, 201)
	hire := func(name, email string) (uuid.UUID, string) {
		h := p.hire(name, email, "EMPLOYEE", "", str(shift, "id"), str(desg, "id"), "")
		return uuid.MustParse(str(h, "id")), p.activate(h)
	}
	ravi, raviTok := hire("Ravi", "ravi@acme.co")
	mina, minaTok := hire("Mina", "mina@acme.co")
	anil, anilTok := hire("Anil", "anil@acme.co")
	p.must("GET", base+"/settings", p.admin, nil, 200)
	p.must("PUT", base+"/settings", p.admin, map[string]any{"days_basis": "FIXED_30", "rounding_mode": "NEAREST_RUPEE", "attendance_cutoff_day": 31, "default_tax_regime": "NEW"}, 200)
	for _, e := range []uuid.UUID{ravi, mina, anil} {
		p.must("POST", base+"/employees/"+e.String()+"/structure", p.admin, map[string]any{"effective_from": "2026-01-05", "components": []any{
			map[string]any{"head_code": "BASIC", "amount_paise": 3000000}, map[string]any{"head_code": "HRA"}, map[string]any{"head_code": "SPL_ALLOW", "amount_paise": 800000}}}, 201)
		for m, last := range map[int]int{11: 30, 12: 31} {
			for d := 1; d <= last; d++ {
				day := time.Date(2026, time.Month(m), d, 0, 0, 0, 0, time.UTC)
				if day.Weekday() == time.Sunday {
					continue
				}
				status := "PRESENT"
				if m == 11 && (d == 10 || d == 11) && e != anil {
					status = "ABSENT"
				}
				p.sql(`INSERT INTO att_daily (company_id, employee_id, business_date, status, worked_min) VALUES ($1,$2,$3,$4::att_day_status,480)`, p.co, e, day, status)
			}
		}
	}
	var verifier uuid.UUID
	var verifierName string
	if err := p.env.Owner.QueryRow(ctx, `SELECT id, full_name FROM users WHERE company_id=$1 AND role='COMPANY_ADMIN' ORDER BY created_at LIMIT 1`, p.co).Scan(&verifier, &verifierName); err != nil {
		t.Fatal(err)
	}

	runMonth := func(month int) (string, func()) {
		run := p.must("POST", base+"/runs", p.admin, map[string]any{"month": month, "year": 2026}, 201)
		id := str(run["run"].(map[string]any), "id")
		return id, func() {
			p.must("POST", base+"/runs/"+id+"/process", p.admin, nil, 200)
			p.must("POST", base+"/runs/"+id+"/lock", p.admin, nil, 200)
		}
	}
	novID, finishNov := runMonth(11)
	finishNov()
	p.must("POST", base+"/runs/"+novID+"/mark-paid", p.admin, nil, 200)
	slipID := func(tok string) string {
		ps := items(t, p.must("GET", self+"/my-payslips", tok, nil, 200), "items")
		return str(ps[0], "id") // newest first
	}
	novSlip := map[uuid.UUID]string{}
	for e, tok := range map[uuid.UUID]string{ravi: raviTok, mina: minaTok, anil: anilTok} {
		novSlip[e] = slipID(tok)
	}

	// ---- existing payslip fields are untouched; a payslip with nothing extra gains no keys --------------------
	d := p.must("GET", self+"/my-payslips/"+novSlip[anil], anilTok, nil, 200)
	for _, k := range []string{"id", "pay_month", "pay_year", "paid_days", "lop_days", "gross_paise", "total_deductions_paise", "net_paise", "has_pdf", "lines"} {
		if _, ok := d[k]; !ok {
			t.Fatalf("existing field %s disappeared: %v", k, sortedKeys(d))
		}
	}
	if _, ok := d["retro_adjustments"]; ok {
		t.Fatalf("no missed attendance, no retro key: %v", sortedKeys(d))
	}
	if pays := items(t, d, "payments"); len(pays) != 1 || pays[0]["kind"] != "REGULAR_RUN" || pays[0]["payment_mode"] != "BANK_TRANSFER" || pays[0]["payment_reference"] != "PAYROLL-2026-11" || pays[0]["status"] != "PAID" {
		t.Fatalf("regular payment: %v", d["payments"])
	}

	manual := func(emp uuid.UUID, date string) {
		t.Helper()
		day, _ := time.Parse("2006-01-02", date)
		note := "worked, register missed"
		src := db.AttSource("SUPERVISOR_ENTRY")
		if err := p.env.App.WithTenantTx(ctx, tenantFor(p.co), func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
			return q.UpsertManualAttDaily(ctx, db.UpsertManualAttDailyParams{CompanyID: p.co, EmployeeID: emp, BusinessDate: day, Status: db.AttDayStatus("PRESENT"), Source: src, VerifiedBy: &verifier, VerificationNote: &note})
		}); err != nil {
			t.Fatal(err)
		}
	}
	manual(ravi, "2026-11-10")
	manual(mina, "2026-11-10")
	manual(mina, "2026-11-11")
	adj := map[uuid.UUID]string{}
	for _, a := range items(t, p.must("GET", base+"/retro-adjustments", p.admin, nil, 200), "items") {
		adj[uuid.MustParse(str(a, "employee_id"))] = str(a, "id")
	}

	// ---- off-cycle: Mina's November payslip shows the payout, and she can download a receipt -----------------------------
	p.must("GET", self+"/my-retro-adjustments/"+adj[mina]+"/pdf", minaTok, nil, 404) // not paid yet: nothing to receipt
	p.must("POST", base+"/retro-adjustments/"+adj[mina]+"/pay-off-cycle", p.admin, map[string]any{"payment_mode": "NEFT", "payment_reference": "UTR20261204", "paid_on": "2026-12-04"}, 200)
	ms := p.must("GET", self+"/my-payslips/"+novSlip[mina], minaTok, nil, 200)
	ra := items(t, ms, "retro_adjustments")
	if len(ra) != 1 || ra[0]["role"] != "SOURCE_OF_THIS_PAYSLIP" || ra[0]["source_period"] != "Nov 2026" || ra[0]["settlement"] != "OFF_CYCLE_RETRO" || ra[0]["status"] != "PAID" ||
		num(ra[0], "gross_paise") != 333300 || num(ra[0], "original_net_paise") <= 0 || ra[0]["payable_days_delta"].(float64) != 2 {
		t.Fatalf("source-month breakdown: %v", ra)
	}
	pay := ra[0]["payment"].(map[string]any)
	if pay["kind"] != "OFF_CYCLE_RETRO" || pay["payment_reference"] != "UTR20261204" || pay["payment_mode"] != "NEFT" || pay["paid_on"] != "2026-12-04" || pay["paid_by"] != verifierName {
		t.Fatalf("payout detail: %v", pay)
	}
	days := items(t, ra[0], "days")
	if len(days) != 2 || days[0]["business_date"] != "2026-11-10" || days[0]["old_status"] != "ABSENT" || days[0]["new_status"] != "PRESENT" || days[0]["source"] != "SUPERVISOR_ENTRY" ||
		days[0]["verified_by_name"] != verifierName || days[0]["verification_note"] != "worked, register missed" || days[0]["verified_at"] == nil || days[0]["payable_days_delta"].(float64) != 1 {
		t.Fatalf("recovered dates: %v", days)
	}
	if pays := items(t, ms, "payments"); len(pays) != 2 || pays[0]["kind"] != "REGULAR_RUN" || pays[1]["kind"] != "OFF_CYCLE_RETRO" {
		t.Fatalf("payments of the source payslip: %v", ms["payments"])
	}
	var key string
	if err := p.env.Owner.QueryRow(ctx, `SELECT payslip_minio_key FROM payroll_items WHERE id=$1`, novSlip[mina]).Scan(&key); err != nil {
		t.Fatal(err)
	}
	txt := pdfText(storedPDF(t, key))
	for _, want := range []string{"Payment Details & Retroactive Attendance Recovery", "UTR20261204", "Missed attendance of Nov 2026", "10-11-2026", "ABSENT -> PRESENT", verifierName} {
		if !strings.Contains(txt, want) {
			t.Errorf("Mina's stored November payslip is missing %q", want)
		}
	}
	if strings.Contains(pdfText(storedPDF(t, func() string {
		var k string
		_ = p.env.Owner.QueryRow(ctx, `SELECT payslip_minio_key FROM payroll_items WHERE id=$1`, novSlip[anil]).Scan(&k)
		return k
	}())), "Retroactive Attendance Recovery") {
		t.Error("a payslip with no missed attendance stays clean")
	}

	code, body, ct := p.raw("GET", self+"/my-retro-adjustments/"+adj[mina]+"/pdf", minaTok)
	if code != 200 || !strings.HasPrefix(ct, "application/pdf") || !strings.HasPrefix(body, "%PDF-") || len(body) < 2000 {
		t.Fatalf("receipt: %d %s len=%d", code, ct, len(body))
	}
	rt := pdfText([]byte(body))
	for _, want := range []string{"Missed Salary Payment Receipt", "UTR20261204", "Nov 2026", "Mina"} {
		if !strings.Contains(rt, want) {
			t.Errorf("receipt is missing %q", want)
		}
	}
	if code, body, _ = p.raw("GET", base+"/retro-adjustments/"+adj[mina]+"/pdf", p.admin); code != 200 || !strings.HasPrefix(body, "%PDF-") {
		t.Fatalf("HR receipt: %d", code)
	}

	// ---- access control ---------------------------------------------------------------------------------------------
	p.must("GET", self+"/my-payslips/"+novSlip[mina], raviTok, nil, 404)             // someone else's payslip, with its payments and retro detail
	p.must("GET", self+"/my-retro-adjustments/"+adj[mina]+"/pdf", raviTok, nil, 404) // someone else's receipt
	p.must("GET", self+"/my-retro-adjustments/"+uuid.NewString()+"/pdf", minaTok, nil, 404)
	p.must("GET", base+"/retro-adjustments/"+adj[mina]+"/pdf", minaTok, nil, 403) // HR endpoint needs HR
	p.must("GET", base+"/payments?employee_id="+mina.String(), minaTok, nil, 403)
	p.must("GET", base+"/payments", p.admin, nil, 422)
	if mine := items(t, p.must("GET", self+"/my-payments", minaTok, nil, 200), "items"); len(mine) != 2 {
		t.Fatalf("Mina's history is her own two payments: %v", mine)
	}
	if hr := items(t, p.must("GET", base+"/payments?employee_id="+ravi.String(), p.admin, nil, 200), "items"); len(hr) != 1 || hr[0]["kind"] != "REGULAR_RUN" {
		t.Fatalf("HR sees Ravi's payments: %v", hr)
	}
	p.must("GET", self+"/my-payments", p.admin, nil, 403) // admins have no self-service history

	// ---- regular run: Ravi's December payslip carries the line and its provenance --------------------------------------
	p.must("POST", base+"/retro-adjustments/queue", p.admin, map[string]any{"ids": []string{adj[ravi]}}, 200)
	p.must("GET", self+"/my-retro-adjustments/"+adj[ravi]+"/pdf", raviTok, nil, 404) // queued, not paid
	decID, finishDec := runMonth(12)
	finishDec()
	ravDec, anilDec := slipID(raviTok), slipID(anilTok)
	rd := p.must("GET", self+"/my-payslips/"+ravDec, raviTok, nil, 200)
	rr := items(t, rd, "retro_adjustments")
	if len(rr) != 1 || rr[0]["role"] != "INCLUDED_IN_THIS_PAYSLIP" || rr[0]["status"] != "QUEUED_NEXT_RUN" || rr[0]["source_period"] != "Nov 2026" || num(rr[0], "gross_paise") != 166600 || rr[0]["payment"] != nil {
		t.Fatalf("included, not yet paid: %v", rr)
	}
	if _, ok := rd["payments"]; ok {
		t.Fatalf("nothing paid yet, so no payments key: %v", sortedKeys(rd))
	}
	ad := p.must("GET", self+"/my-payslips/"+anilDec, anilTok, nil, 200)
	if got := sortedKeys(ad); strings.Join(got, ",") != "gross_paise,has_pdf,id,lines,lop_days,net_paise,paid_days,pay_month,pay_year,total_deductions_paise" {
		t.Fatalf("a payslip with nothing extra is byte-compatible with before: %v", got)
	}
	var rKey, aKey string
	_ = p.env.Owner.QueryRow(ctx, `SELECT payslip_minio_key FROM payroll_items WHERE id=$1`, ravDec).Scan(&rKey)
	_ = p.env.Owner.QueryRow(ctx, `SELECT payslip_minio_key FROM payroll_items WHERE id=$1`, anilDec).Scan(&aKey)
	for _, want := range []string{"Missed Attendance Pay (Nov 2026)", "Retroactive Attendance Recovery", "SUPERVISOR_ENTRY"} {
		if !strings.Contains(pdfText(storedPDF(t, rKey)), want) {
			t.Errorf("Ravi's locked payslip is missing %q", want)
		}
	}
	if strings.Contains(pdfText(storedPDF(t, aKey)), "Retroactive Attendance Recovery") {
		t.Error("Anil's payslip stays clean")
	}

	p.must("POST", base+"/runs/"+decID+"/mark-paid", p.admin, map[string]any{"payment_mode": "NEFT", "payment_reference": "SALARY-DEC-26", "paid_on": "2026-12-05"}, 200)
	rd = p.must("GET", self+"/my-payslips/"+ravDec, raviTok, nil, 200)
	rr = items(t, rd, "retro_adjustments")
	if rr[0]["status"] != "PAID" || rr[0]["settlement"] != "REGULAR_RUN" || rr[0]["payment"].(map[string]any)["payment_reference"] != "SALARY-DEC-26" {
		t.Fatalf("paid in the run: %v", rr)
	}
	if pays := items(t, rd, "payments"); len(pays) != 1 || pays[0]["kind"] != "REGULAR_RUN" || pays[0]["payment_reference"] != "SALARY-DEC-26" || pays[0]["paid_on"] != "2026-12-05" {
		t.Fatalf("payments: %v", rd["payments"])
	}
	if rt := pdfText(storedPDF(t, rKey)); !strings.Contains(rt, "SALARY-DEC-26") {
		t.Error("marking the run paid redraws the payslip that carries missed pay, now with its payment")
	}
	if strings.Contains(pdfText(storedPDF(t, aKey)), "SALARY-DEC-26") {
		t.Error("payslips without missed pay are not redrawn")
	}
	p.must("GET", self+"/my-retro-adjustments/"+adj[ravi]+"/pdf", raviTok, nil, 409) // paid with a payslip: that payslip is the proof

	// the HR view of the same payslip
	var itemID string
	for _, it := range items(t, p.must("GET", base+"/runs/"+decID, p.admin, nil, 200), "items") {
		if it["employee_id"] == ravi.String() {
			itemID = str(it, "id")
		}
	}
	hi := p.must("GET", base+"/runs/"+decID+"/items/"+itemID, p.admin, nil, 200)
	if hr := items(t, hi, "retro_adjustments"); len(hr) != 1 || hr[0]["role"] != "INCLUDED_IN_THIS_PAYSLIP" || len(items(t, hi, "payments")) != 1 {
		t.Fatalf("HR item view: %v", hi)
	}
}

package render

import (
	"bytes"
	"compress/zlib"
	"io"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
)

// pdfText returns the text of every compressed stream of a PDF, enough to find what a page says.
func pdfText(t *testing.T, b []byte) string {
	t.Helper()
	var out strings.Builder
	for _, m := range regexp.MustCompile(`(?s)stream\r?\n(.*?)\r?\nendstream`).FindAllSubmatch(b, -1) {
		if r, err := zlib.NewReader(bytes.NewReader(m[1])); err == nil {
			d, _ := io.ReadAll(r)
			out.Write(d)
		}
	}
	return strings.NewReplacer(`\(`, "(", `\)`, ")").Replace(out.String()) // PDF strings escape parentheses
}

func i64(v int64) *int64 { return &v }

func sampleBreakdown(role string) payroll.RetroBreakdown {
	ver := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	return payroll.RetroBreakdown{AdjustmentID: uuid.New(), Role: role, SourceMonth: 11, SourceYear: 2026, SourcePeriod: "Nov 2026", Status: "PAID", Settlement: "OFF_CYCLE_RETRO",
		PayableDaysDelta: 2, OriginalNet: i64(4486700), Gross: i64(333300), Statutory: i64(0), TDS: i64(0), Net: i64(333300),
		Payment: &payroll.PaymentView{ID: uuid.New(), Kind: "OFF_CYCLE_RETRO", AmountPaise: 333300, PaymentMode: "NEFT", PaymentReference: "UTR20261204", PaidOn: "2026-12-04", Status: "PAID", PaidBy: "Asha Admin"},
		Days: []payroll.RetroDayView{
			{Date: "2026-11-10", OldStatus: "ABSENT", NewStatus: "PRESENT", PayableDelta: 1, Source: "SUPERVISOR_ENTRY", VerifiedByName: "Sita Supervisor", VerifiedAt: &ver, Note: "worked, register missed"},
			{Date: "2026-11-11", OldStatus: "MISSING", NewStatus: "PRESENT", PayableDelta: 1, Source: "CLIENT_IMPORT", VerifiedByName: "Asha Admin", ClientRef: "CL-77"}}}
}

func slip(d *payroll.Disbursement) payroll.PayslipData {
	return payroll.PayslipData{Company: payroll.CompanyInfo{Name: "Acme Pvt Ltd"}, Month: 11, Year: 2026, EmployeeName: "Ravi Test", EmpCode: "ENG1", PaidDays: 28, LOPDays: 2, BasisDays: 30,
		Gross: 4666700, Deductions: 180000, Net: 4486700, Disbursement: d,
		Lines: []payroll.LineView{{Code: "BASIC", Name: "Basic Salary", Type: "EARNING", AmountPaise: 2800000}, {Code: "PF_EE", Name: "Provident Fund (Employee)", Type: "DEDUCTION", AmountPaise: 180000}}}
}

func TestPayslipShowsPaymentsAndRecoveryOnlyWhenThereAreAny(t *testing.T) {
	plain, err := Renderer{}.Payslip(slip(nil))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(pdfText(t, plain), "Retroactive Attendance Recovery") {
		t.Fatal("a payslip without payments or missed attendance must stay as it was")
	}
	b := sampleBreakdown(payroll.RetroSourceOfThis)
	rich, err := Renderer{}.Payslip(slip(&payroll.Disbursement{Payments: []payroll.PaymentView{*b.Payment}, Retro: []payroll.RetroBreakdown{b}}))
	if err != nil || !bytes.HasPrefix(rich, []byte("%PDF-")) || len(rich) <= len(plain) {
		t.Fatalf("pdf: %d vs %d %v", len(rich), len(plain), err)
	}
	txt := pdfText(t, rich)
	for _, want := range []string{"Payment Details & Retroactive Attendance Recovery", "UTR20261204", "NEFT", "10-11-2026", "ABSENT -> PRESENT", "no record -> PRESENT",
		"Sita Supervisor", "Asha Admin", "Missed attendance of Nov 2026", "off-cycle", "CL-77", "worked, register missed"} {
		if !strings.Contains(txt, want) {
			t.Errorf("payslip is missing %q", want)
		}
	}
}

func TestRetroReceiptPDF(t *testing.T) {
	b := sampleBreakdown("")
	pdf, err := Renderer{}.RetroReceipt(payroll.RetroReceipt{Company: payroll.CompanyInfo{Name: "Acme Pvt Ltd", GSTIN: "29AABCP1234C1ZW"}, EmployeeName: "Mina Test", EmpCode: "ENG2",
		Adjustment: b, Payment: *b.Payment, IssuedAt: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)})
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) || len(pdf) < 2000 || !bytes.Contains(pdf[len(pdf)-32:], []byte("%%EOF")) {
		t.Fatalf("receipt: len=%d %v", len(pdf), err)
	}
	txt := pdfText(t, pdf)
	for _, want := range []string{"Missed Salary Payment Receipt", "Mina Test", "UTR20261204", "Nov 2026", "Rupees Three Thousand Three Hundred Thirty Three Only", "10-11-2026"} {
		if !strings.Contains(txt, want) {
			t.Errorf("receipt is missing %q", want)
		}
	}
}

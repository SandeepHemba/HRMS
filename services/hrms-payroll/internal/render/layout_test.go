package render

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/finance"
	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
	"github.com/SandeepHemba/HRMS/shared/pdftext"
)

func pages(b []byte) int { return len(regexp.MustCompile(`/Type /Page\b`).FindAll(b, -1)) }

// ok checks a rendered document is a valid, non-empty PDF and returns it.
func ok(t *testing.T) func([]byte, error) []byte {
	return func(b []byte, err error) []byte { return mustPDF(t, b, err) }
}

func mustPDF(t *testing.T, b []byte, err error) []byte {
	t.Helper()
	if err != nil || !bytes.HasPrefix(b, []byte("%PDF-")) || !bytes.Contains(b[len(b)-32:], []byte("%%EOF")) || len(b) < 2000 {
		t.Fatalf("not a valid pdf: len=%d err=%v", len(b), err)
	}
	return b
}

func lines(n int, typ string) (out []payroll.LineView) {
	for i := 0; i < n; i++ {
		out = append(out, payroll.LineView{Code: fmt.Sprint("C", i), Name: fmt.Sprintf("Component %d with a rather long descriptive name (employee contribution, monthly, as per policy)", i), Type: typ, AmountPaise: 123456789 + int64(i)})
	}
	return out
}

func TestMoneyAndLabels(t *testing.T) {
	for in, want := range map[int64]string{0: "₹0.00", 4486700: "₹44,867.00", 123456789: "₹12,34,567.89", -150000: "-₹1,500.00"} {
		if got := money(in); got != want {
			t.Errorf("money(%d) = %q want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"BANK_TRANSFER": "Bank transfer", "NEFT": "NEFT", "UPI": "UPI", "SUPERVISOR_ENTRY": "Supervisor entry", "PAID": "Paid", "": ""} {
		if got := label(in); got != want {
			t.Errorf("label(%q) = %q want %q", in, got, want)
		}
	}
	if got := amountInWords(-150000); got != "Minus Rupees One Thousand Five Hundred Only" {
		t.Errorf("negative amount in words: %q", got)
	}
}

// Every document shows ₹ and none falls back to the "Rs." the old Latin-1 font forced.
func TestEveryDocumentUsesTheRupeeSign(t *testing.T) {
	b := sampleBreakdown(payroll.RetroSourceOfThis)
	co := payroll.CompanyInfo{Name: "Acme Pvt Ltd"}
	slipPDF, err := Renderer{}.Payslip(slip(&payroll.Disbursement{Payments: []payroll.PaymentView{*b.Payment}, Retro: []payroll.RetroBreakdown{b}}))
	receipt, err2 := Renderer{}.RetroReceipt(payroll.RetroReceipt{Company: co, EmployeeName: "Mina", EmpCode: "E2", Adjustment: b, Payment: *b.Payment, IssuedAt: time.Now()})
	annual, err3 := Renderer{}.AnnualStatement(payroll.AnnualStatement{FinancialYear: "2026-27", EmpCode: "E1", Name: "Asha", Company: co, Totals: payroll.AnnualMonth{Gross: 100}})
	paid, mode, ref := "2026-12-15", "BANK_TRANSFER", "UTR1"
	fnf, err4 := Renderer{}.Fnf("Acme", finance.FnfView{EmpCode: "E1", EmployeeName: "Asha", NetPayablePaise: 123456789, PaidOn: &paid, PaymentMode: &mode, PaymentReference: &ref}, finance.FnfBreakdown{}, time.Now())
	for name, c := range map[string]struct {
		b   []byte
		err error
	}{"payslip": {slipPDF, err}, "receipt": {receipt, err2}, "annual": {annual, err3}, "fnf": {fnf, err4}} {
		txt := pdftext.Extract(mustPDF(t, c.b, c.err))
		if !strings.Contains(txt, "₹") {
			t.Errorf("%s has no ₹", name)
		}
		if strings.Contains(txt, "Rs.") {
			t.Errorf("%s still prints Rs.", name)
		}
	}
	if txt := pdftext.Extract(fnf); !strings.Contains(txt, "₹12,34,567.89") || !strings.Contains(txt, "by Bank transfer") || strings.Contains(txt, "BANK_TRANSFER") {
		t.Errorf("fnf amount or payment mode wrong:\n%s", txt)
	}
}

// A moment is shown as the date it is in India: 20:30 UTC on the 2nd is 2:00 AM on the 3rd there.
func TestInstantsShowTheIndianDate(t *testing.T) {
	at := time.Date(2026, 12, 2, 20, 30, 0, 0, time.UTC)
	b := sampleBreakdown(payroll.RetroSourceOfThis)
	b.Days[0].VerifiedAt = &at
	txt := pdftext.Extract(ok(t)(Renderer{}.Payslip(slip(&payroll.Disbursement{Retro: []payroll.RetroBreakdown{b}}))))
	if !strings.Contains(txt, "03-12-2026") || strings.Contains(txt, "02-12-2026") {
		t.Errorf("verified on must be the Indian date 03-12-2026:\n%s", txt)
	}
	rc := ok(t)(Renderer{}.RetroReceipt(payroll.RetroReceipt{Company: payroll.CompanyInfo{Name: "Acme"}, EmployeeName: "Mina", EmpCode: "E2", Adjustment: b, Payment: *b.Payment, IssuedAt: at}))
	rt := pdftext.Extract(rc)
	if !strings.Contains(rt, "03-12-2026") || !strings.Contains(rt, "03-12-2026 02:00 AM IST") {
		t.Errorf("receipt issue date and footer must be Indian time:\n%s", rt)
	}
}

// Long names, addresses and references wrap inside their column and are never cut.
func TestLongTextWrapsAndIsKept(t *testing.T) {
	name := "Venkata Subramanian Raghunathan Iyer-Krishnamurthy"
	p := payroll.PayslipData{Company: payroll.CompanyInfo{Name: "Betatex Garments and Apparel Manufacturing Private Limited", GSTIN: "29AABCP1234C1ZW",
		Address: "Plot 14-B, Peenya Industrial Estate, Phase 2, Tumakuru Road, Bengaluru, Karnataka 560058, India"}, Month: 4, Year: 2026, EmployeeName: name, EmpCode: "OPR1",
		Designation: "Senior Manager - Strategic Sourcing and Vendor Development", BankName: "The Karnataka State Co-operative Apex Bank Limited", BankLast4: "9876",
		BasisDays: 30, PaidDays: 30, Gross: 1, Deductions: 1, Net: 1, Lines: append(lines(30, "EARNING"), lines(30, "DEDUCTION")...)}
	pdf := ok(t)(Renderer{}.Payslip(p))
	txt := pdftext.Extract(pdf)
	for _, want := range []string{"Raghunathan", "Iyer-Krishnamurthy", "Vendor Development", "Apex", "Bank Limited", "A/c XXXX9876", "GSTIN: 29AABCP1234C1ZW", "Bengaluru, Karnataka 560058, India", "Component 29 with"} {
		if !strings.Contains(txt, want) {
			t.Errorf("long text lost %q", want)
		}
	}
	n := pages(pdf)
	if n < 2 {
		t.Fatalf("60 lines must run over to a second page, got %d page(s)", n)
	}
	for i := 1; i <= n; i++ {
		if want := fmt.Sprintf("Page %d of %d", i, n); !strings.Contains(txt, want) {
			t.Errorf("missing footer %q", want)
		}
	}
	if !strings.Contains(txt, "Payslip for April 2026 - "+name) {
		t.Error("continuation pages carry a running header")
	}
	if c := strings.Count(txt, "Earnings\n"); c != n {
		t.Errorf("the earnings/deductions heading repeats on every page: %d heading(s), %d page(s)", c, n)
	}
}

// A settlement note is printed in full, wrapped, not cut with a dot.
func TestFnfKeepsTheWholeNoteAndDashesEmptyFields(t *testing.T) {
	note := "Recovery of the company laptop damaged beyond repair as per the asset policy section 14"
	v := finance.FnfView{EmpCode: "E1", EmployeeName: "Asha", DOJ: "2020-01-05", LastWorkingDay: "2026-12-31", TotalEarningsPaise: 100, TotalRecoveriesPaise: 100,
		ManualAdjustmentPaise: -100, ManualAdjustmentReason: note}
	txt := pdftext.Extract(ok(t)(Renderer{}.Fnf("Acme", v, finance.FnfBreakdown{}, time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))))
	for _, want := range []string{"section 14", "05-01-2020", "31-12-2026", "15-12-2026 02:30 PM IST", "Page 1 of 1"} {
		if !strings.Contains(txt, want) {
			t.Errorf("settlement is missing %q:\n%s", want, txt)
		}
	}
	if !strings.Contains(txt, "Designation\n-\n") {
		t.Errorf("an empty designation is shown as a dash:\n%s", txt)
	}
}

func TestNegativeNetPayReadsMinus(t *testing.T) {
	p := slip(nil)
	p.Net = -150000
	txt := pdftext.Extract(ok(t)(Renderer{}.Payslip(p)))
	if !strings.Contains(txt, "-₹1,500.00") || !strings.Contains(txt, "Minus Rupees One Thousand Five Hundred Only") {
		t.Errorf("negative net pay:\n%s", txt)
	}
}

// Payments never break away from the line naming who recorded them, and a long reference wraps in its column.
func TestPaymentsTableKeepsRowsTogether(t *testing.T) {
	var pays []payroll.PaymentView
	for i := 0; i < 14; i++ {
		pays = append(pays, payroll.PaymentView{ID: uuid.New(), Kind: "REGULAR_RUN", AmountPaise: 100000, PaymentMode: "BANK_TRANSFER", PaidBy: "Anjali Verma",
			PaymentReference: "BULK-2026-04-SALARY-RUN-000123456789", PaidOn: "2026-05-01", Status: "PAID"})
	}
	pdf := ok(t)(Renderer{}.Payslip(slip(&payroll.Disbursement{Payments: pays})))
	txt := pdftext.Extract(pdf)
	if strings.Contains(txt, "BANK_TRANSFER") || !strings.Contains(txt, "Bank transfer") || !strings.Contains(txt, "SALARY-RUN-000123\n") || !strings.Contains(txt, "456789\n") {
		t.Errorf("mode is a label and the whole reference is kept (wrapped over two lines):\n%s", txt)
	}
	// The first line after a page's running header is never a "recorded by" note on its own.
	if regexp.MustCompile(`(?m)^Payslip for November 2026 - .*\n\s*recorded by`).MatchString(txt) {
		t.Error("a recorded-by note was left alone at the top of a page")
	}
	if got := strings.Count(txt, "recorded by Anjali Verma"); got != 14 {
		t.Errorf("14 payments, 14 notes, got %d", got)
	}
}

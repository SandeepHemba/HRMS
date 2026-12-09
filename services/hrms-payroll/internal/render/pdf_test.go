package render

import (
	"bytes"
	"strings"
	"testing"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
)

func TestInrGrouping(t *testing.T) {
	for in, want := range map[int64]string{0: "0.00", 5: "0.05", 123456: "1,234.56", 1234567: "12,345.67", 123456789: "12,34,567.89", 1000000000: "1,00,00,000.00", -150000: "-1,500.00"} {
		if got := inr(in); got != want {
			t.Errorf("inr(%d) = %q want %q", in, got, want)
		}
	}
}

func TestAmountInWords(t *testing.T) {
	for in, want := range map[int64]string{
		0:          "Rupees Zero Only",
		4666700:    "Rupees Forty Six Thousand Six Hundred Sixty Seven Only",
		10000000:   "Rupees One Lakh Only",
		12345050:   "Rupees One Lakh Twenty Three Thousand Four Hundred Fifty and Fifty Paise Only",
		1050000000: "Rupees One Crore Five Lakh Only",
		50:         "Rupees Zero and Fifty Paise Only",
	} {
		if got := amountInWords(in); got != want {
			t.Errorf("amountInWords(%d) = %q want %q", in, got, want)
		}
	}
}

func TestRenderPayslipIsPDF(t *testing.T) {
	b, err := Renderer{}.Payslip(payroll.PayslipData{Company: payroll.CompanyInfo{Name: "Acme Pvt Ltd", GSTIN: "29AABCP1234C1ZW", Address: "1 Main Road"}, Month: 11, Year: 2026,
		EmployeeName: "Ravi Test", EmpCode: "ENG2600002", Designation: "Engineer", PaidDays: 28, LOPDays: 2, BasisDays: 30, Gross: 4666700, Deductions: 180000, Net: 4486700,
		Lines: []payroll.LineView{{Code: "BASIC", Name: "Basic Salary", Type: "EARNING", AmountPaise: 2800000}, {Code: "PF_EE", Name: "Provident Fund (Employee)", Type: "DEDUCTION", AmountPaise: 180000},
			{Code: "PF_ER", Name: "Provident Fund (Employer)", Type: "EMPLOYER_CONTRIBUTION", AmountPaise: 180000}}})
	if err != nil || !bytes.HasPrefix(b, []byte("%PDF-")) || !bytes.Contains(b[len(b)-32:], []byte("%%EOF")) || len(b) < 1500 {
		t.Fatalf("not a valid pdf: len=%d err=%v", len(b), err)
	}
}

func TestAnnualStatementRender(t *testing.T) {
	a := payroll.AnnualStatement{FinancialYear: "2026-27", EmpCode: "E1", Name: "Asha", Company: payroll.CompanyInfo{Name: "Acme"},
		Heads:      []payroll.AnnualHead{{Code: "BASIC", Name: "Basic", Type: "EARNING"}, {Code: "TDS", Name: "TDS", Type: "DEDUCTION"}},
		HeadTotals: map[string]int64{"BASIC": 6000000, "TDS": 100000},
		Months: []payroll.AnnualMonth{{PayMonth: 4, PayYear: 2026, PaidDays: 30, Gross: 3000000, Deductions: 50000, Net: 2950000, TDS: 50000, Lines: []payroll.LineView{{Code: "BASIC", Type: "EARNING", AmountPaise: 3000000}, {Code: "TDS", Type: "DEDUCTION", AmountPaise: 50000}}},
			{PayMonth: 5, PayYear: 2026, PaidDays: 31, Gross: 3000000, Deductions: 50000, Net: 2950000, TDS: 50000, Lines: []payroll.LineView{{Code: "BASIC", Type: "EARNING", AmountPaise: 3000000}, {Code: "TDS", Type: "DEDUCTION", AmountPaise: 50000}}}},
		Totals: payroll.AnnualMonth{PaidDays: 61, Gross: 6000000, Deductions: 100000, Net: 5900000, TDS: 100000},
		Form16: payroll.Form16Summary{Regime: "NEW", TaxPayable: 120000, TDSDeducted: 100000, BalanceTax: 20000, MonthsCovered: 2}}
	pdf, err := Renderer{}.AnnualStatement(a)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) || len(pdf) < 1000 {
		t.Fatalf("pdf: %v len=%d", err, len(pdf))
	}
	tb := a.Table()
	if len(tb.Rows) != 3 || tb.Rows[2][0].S != "TOTAL" || tb.Header[len(tb.Header)-1] != "TDS" || tb.Rows[0][0].S != "Apr 2026" {
		t.Fatalf("table: %+v", tb)
	}
	var csv bytes.Buffer
	_ = payroll.WriteCSV(&csv, []payroll.Table{tb, a.SummaryTable()})
	if !strings.Contains(csv.String(), "Balance tax,200.00") {
		t.Fatalf("csv: %s", csv.String())
	}
}

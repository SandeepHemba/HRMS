package payroll

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
	"time"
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
	b, err := RenderPayslip(PayslipData{Company: CompanyInfo{Name: "Acme Pvt Ltd", GSTIN: "29AABCP1234C1ZW", Address: "1 Main Road"}, Month: 11, Year: 2026,
		EmployeeName: "Ravi Test", EmpCode: "ENG2600002", Designation: "Engineer", PaidDays: 28, LOPDays: 2, BasisDays: 30, Gross: 4666700, Deductions: 180000, Net: 4486700,
		Lines: []LineView{{Code: "BASIC", Name: "Basic Salary", Type: "EARNING", AmountPaise: 2800000}, {Code: "PF_EE", Name: "Provident Fund (Employee)", Type: "DEDUCTION", AmountPaise: 180000},
			{Code: "PF_ER", Name: "Provident Fund (Employer)", Type: "EMPLOYER_CONTRIBUTION", AmountPaise: 180000}}})
	if err != nil || !bytes.HasPrefix(b, []byte("%PDF-")) || !bytes.Contains(b[len(b)-32:], []byte("%%EOF")) || len(b) < 1500 {
		t.Fatalf("not a valid pdf: len=%d err=%v", len(b), err)
	}
}

func TestXLSXAndCSV(t *testing.T) {
	tb := []Table{{Name: "Register: Q/1", Header: []string{"Name", "Net"}, Rows: [][]Cell{{T("=cmd|' /C calc'!A0"), NR(4486700)}, {T("A & B <x>"), NR(-5)}}}}
	var buf bytes.Buffer
	if err := WriteXLSX(&buf, tb); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var sheet string
	for _, f := range zr.File {
		if f.Name == "xl/worksheets/sheet1.xml" {
			rc, _ := f.Open()
			var b bytes.Buffer
			_, _ = b.ReadFrom(rc)
			sheet = b.String()
		}
	}
	if !strings.Contains(sheet, "<v>44867.00</v>") || !strings.Contains(sheet, "A &amp; B &lt;x&gt;") || !strings.Contains(sheet, "<v>-0.05</v>") {
		t.Errorf("sheet xml: %s", sheet)
	}
	var csvb bytes.Buffer
	if err := WriteCSV(&csvb, tb); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(csvb.String(), "'=cmd") || !strings.Contains(csvb.String(), "44867.00") {
		t.Errorf("csv must neutralise formulas: %s", csvb.String())
	}
}

func TestPeriodAndFinancialYear(t *testing.T) {
	s, e := period(SettingsView{AttendanceCutoffDay: 31}, 2026, 11)
	if s.Format("2006-01-02") != "2026-11-01" || e.Format("2006-01-02") != "2026-11-30" {
		t.Errorf("month-end cutoff: %v %v", s, e)
	}
	s, e = period(SettingsView{AttendanceCutoffDay: 25}, 2027, 1)
	if s.Format("2006-01-02") != "2026-12-26" || e.Format("2006-01-02") != "2027-01-25" {
		t.Errorf("25th cutoff: %v %v", s, e)
	}
	s, e = period(SettingsView{AttendanceCutoffDay: 30}, 2027, 3)
	if s.Format("2006-01-02") != "2027-03-01" || e.Format("2006-01-02") != "2027-03-30" { // Feb has 28 days: previous cutoff is Feb 28
		t.Errorf("clamped: %v %v", s, e)
	}
	if fy, st := financialYear(2027, 3); fy != "2026-27" || st != time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC) {
		t.Errorf("fy %s %v", fy, st)
	}
	if fy, _ := financialYear(2026, 4); fy != "2026-27" {
		t.Errorf("april starts the year: %s", fy)
	}
}

func TestHRAExemption(t *testing.T) {
	d := DeclDoc{HRARentAnnual: 60000000, HRAMetro: true}
	// annual HRA 4.8L, basic 12L, rent 6L: min(4.8L, 6L-1.2L=4.8L, 50%·12L=6L) = 4.8L
	if got := hraExemption(d, 48000000, 120000000); got != 48000000 {
		t.Errorf("hra exemption %d", got)
	}
	d.HRARentAnnual = 10000000 // rent 1L, basic 12L: 1L - 1.2L < 0
	if got := hraExemption(d, 48000000, 120000000); got != 0 {
		t.Errorf("negative must floor at zero: %d", got)
	}
}

func TestRulesValidation(t *testing.T) {
	ok := map[string]string{"EPF": `{"ee_bp":1200,"er_bp":1200,"eps_bp":833,"admin_bp":50,"edli_bp":50,"wage_ceiling_paise":1500000,"cap_on_ceiling":true}`,
		"ESIC": `{"ee_bp":75,"er_bp":325,"ceiling_paise":2100000}`, "LWF": `{"ee_paise":2000,"er_paise":4000,"months":[6,12]}`, "BONUS": `{"pct_bp":833}`,
		"PT": `{"months":[],"slabs":[{"min_paise":0,"max_paise":0,"amount_paise":20000,"gender":"","month":0}]}`}
	for typ, doc := range ok {
		if err := validateRules(typ, []byte(doc)); err != nil {
			t.Errorf("%s should be valid: %v", typ, err)
		}
	}
	bad := map[string]string{"EPF": `{"ee_bp":20000}`, "ESIC": `{"ee_bp":75,"er_bp":325}`, "LWF": `{"ee_paise":1,"er_paise":1,"months":[13]}`, "BONUS": `{"pct_bp":100}`,
		"PT": `{"slabs":[]}`, "XXX": `{}`}
	for typ, doc := range bad {
		if err := validateRules(typ, []byte(doc)); err == nil {
			t.Errorf("%s should be rejected: %s", typ, doc)
		}
	}
	if err := validateRules("ESIC", []byte(`{"ee_bp":75,"er_bp":325,"ceiling_paise":1,"surprise":1}`)); err == nil {
		t.Error("unknown fields must be rejected")
	}
}

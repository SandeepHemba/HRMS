// Package render draws the PDF documents payroll stores (payslips and annual salary
// statements) with a pure-Go writer: no browser and no CGO.
package render

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"

	"github.com/SandeepHemba/HRMS/shared/timeutil"
)

// Renderer implements payroll.Renderer.
type Renderer struct{}

var _ payroll.Renderer = Renderer{}

func inr(p int64) string {
	neg := p < 0
	if neg {
		p = -p
	}
	r, ps := p/100, p%100
	s := fmt.Sprintf("%d", r)
	if len(s) > 3 {
		head, tail := s[:len(s)-3], s[len(s)-3:]
		var parts []string
		for len(head) > 2 {
			parts = append([]string{head[len(head)-2:]}, parts...)
			head = head[:len(head)-2]
		}
		if head != "" {
			parts = append([]string{head}, parts...)
		}
		s = strings.Join(parts, ",") + "," + tail
	}
	s = fmt.Sprintf("%s.%02d", s, ps)
	if neg {
		return "-" + s
	}
	return s
}

var ones = []string{"", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine", "Ten", "Eleven", "Twelve", "Thirteen", "Fourteen", "Fifteen", "Sixteen", "Seventeen", "Eighteen", "Nineteen"}
var tens = []string{"", "", "Twenty", "Thirty", "Forty", "Fifty", "Sixty", "Seventy", "Eighty", "Ninety"}

func below100(n int64) string {
	if n < 20 {
		return ones[n]
	}
	s := tens[n/10]
	if n%10 > 0 {
		s += " " + ones[n%10]
	}
	return s
}

func below1000(n int64) string {
	switch {
	case n >= 100 && n%100 == 0:
		return ones[n/100] + " Hundred"
	case n >= 100:
		return ones[n/100] + " Hundred " + below100(n%100)
	}
	return below100(n)
}

// amountInWords writes paise in the Indian system: "Rupees Forty Two Thousand ... and Fifty Paise Only".
func amountInWords(p int64) string {
	if p == 0 {
		return "Rupees Zero Only"
	}
	r, ps := p/100, p%100
	var parts []string
	for _, u := range []struct {
		div  int64
		name string
	}{{10000000, "Crore"}, {100000, "Lakh"}, {1000, "Thousand"}} {
		if q := r / u.div; q > 0 {
			parts = append(parts, below1000(q)+" "+u.name)
			r %= u.div
		}
	}
	if r > 0 {
		parts = append(parts, below1000(r))
	}
	out := "Rupees"
	if len(parts) > 0 {
		out += " " + strings.Join(parts, " ")
	} else {
		out += " Zero"
	}
	if ps > 0 {
		out += " and " + below100(ps) + " Paise"
	}
	return out + " Only"
}

// Payslip draws an A4 payslip with a pure-Go PDF writer (no browser, no CGO).
func (Renderer) Payslip(d payroll.PayslipData) ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(14, 14, 14)
	pdf.SetAutoPageBreak(true, 14)
	pdf.SetTitle("Payslip "+d.EmpCode, false)
	pdf.AddPage()
	tr := pdf.UnicodeTranslatorFromDescriptor("") // cp1252: ₹ is not available, Rs. is used
	period := time.Date(d.Year, time.Month(d.Month), 1, 0, 0, 0, 0, time.UTC).Format("January 2006")

	pdf.SetFillColor(30, 64, 175)
	pdf.SetTextColor(255, 255, 255)
	pdf.SetFont("Helvetica", "B", 15)
	pdf.CellFormat(182, 10, tr(d.Company.Name), "", 1, "L", true, 0, "")
	pdf.SetFont("Helvetica", "", 8.5)
	addr := strings.TrimSpace(d.Company.Address)
	pdf.CellFormat(182, 5, tr(addr+"   GSTIN: "+d.Company.GSTIN), "", 1, "L", true, 0, "")
	pdf.SetTextColor(20, 20, 20)
	pdf.Ln(3)
	pdf.SetFont("Helvetica", "B", 12)
	pdf.CellFormat(182, 8, "Payslip for "+period, "", 1, "C", false, 0, "")

	field := func(label, val string, w1, w2 float64, nl bool) {
		pdf.SetFont("Helvetica", "", 8.5)
		pdf.SetTextColor(100, 100, 100)
		pdf.CellFormat(w1, 5.5, label, "", 0, "L", false, 0, "")
		pdf.SetTextColor(20, 20, 20)
		pdf.SetFont("Helvetica", "B", 9)
		ln := 0
		if nl {
			ln = 1
		}
		pdf.CellFormat(w2, 5.5, tr(val), "", ln, "L", false, 0, "")
	}
	dash := func(s string) string {
		if s == "" {
			return "-"
		}
		return s
	}
	pdf.SetDrawColor(210, 210, 210)
	pdf.Line(14, pdf.GetY(), 196, pdf.GetY())
	pdf.Ln(1.5)
	field("Employee", d.EmployeeName, 24, 67, false)
	field("Employee ID", d.EmpCode, 26, 65, true)
	field("Designation", dash(d.Designation), 24, 67, false)
	field("Department", dash(d.Department), 26, 65, true)
	field("Date of joining", dash(timeutil.DisplayISODate(d.DOJ)), 24, 67, false)
	field("PAN", dash(d.PAN), 26, 65, true)
	field("UAN", dash(d.UAN), 24, 67, false)
	field("ESIC No.", dash(d.ESIC), 26, 65, true)
	bank := dash(d.BankName)
	if d.BankLast4 != "" {
		bank += "  A/c XXXX" + d.BankLast4
	}
	field("Bank", bank, 24, 67, false)
	field("IFSC", dash(d.IFSC), 26, 65, true)
	pdf.Ln(1.5)
	pdf.Line(14, pdf.GetY(), 196, pdf.GetY())
	pdf.Ln(2)
	ot := ""
	if d.OTMinutes > 0 {
		ot = fmt.Sprintf("   Overtime: %dh %02dm", d.OTMinutes/60, d.OTMinutes%60)
	}
	pdf.SetFont("Helvetica", "", 9)
	pdf.CellFormat(182, 6, fmt.Sprintf("Days in month basis: %d    Paid days: %.1f    Loss of pay: %.1f%s", d.BasisDays, d.PaidDays, d.LOPDays, ot), "", 1, "L", false, 0, "")
	pdf.Ln(1)
	if len(d.Segments) > 1 {
		pdf.SetFont("Helvetica", "B", 9)
		pdf.CellFormat(182, 6, "Salary revised mid-month, pro-rated", "", 1, "L", false, 0, "")
		pdf.SetFont("Helvetica", "", 8.5)
		for i, s := range d.Segments {
			which := "old"
			if i > 0 {
				which = "revised"
			}
			pdf.CellFormat(182, 4.8, fmt.Sprintf("%s to %s: %s salary effective %s, monthly gross Rs. %s, paid days %.1f", timeutil.DisplayISODate(s.From), timeutil.DisplayISODate(s.To),
				which, timeutil.DisplayISODate(s.EffectiveFrom), inr(s.MonthlyGross), s.PaidDays), "", 1, "L", false, 0, "")
		}
		pdf.Ln(1.5)
	}

	var earn, ded, emp []payroll.LineView
	for _, l := range d.Lines {
		switch l.Type {
		case "EARNING":
			earn = append(earn, l)
		case "DEDUCTION":
			ded = append(ded, l)
		default:
			emp = append(emp, l)
		}
	}
	head := func(a, b string) {
		pdf.SetFillColor(238, 242, 255)
		pdf.SetFont("Helvetica", "B", 9)
		pdf.CellFormat(66, 7, a, "B", 0, "L", true, 0, "")
		pdf.CellFormat(25, 7, "Amount (Rs.)", "B", 0, "R", true, 0, "")
		pdf.CellFormat(66, 7, b, "B", 0, "L", true, 0, "")
		pdf.CellFormat(25, 7, "Amount (Rs.)", "B", 1, "R", true, 0, "")
	}
	head("Earnings", "Deductions")
	n := len(earn)
	if len(ded) > n {
		n = len(ded)
	}
	pdf.SetFont("Helvetica", "", 9)
	for i := 0; i < n; i++ {
		var a, av, b, bv string
		if i < len(earn) {
			a, av = earn[i].Name, inr(earn[i].AmountPaise)
		}
		if i < len(ded) {
			b, bv = ded[i].Name, inr(ded[i].AmountPaise)
		}
		pdf.CellFormat(66, 6, tr(a), "", 0, "L", false, 0, "")
		pdf.CellFormat(25, 6, av, "", 0, "R", false, 0, "")
		pdf.CellFormat(66, 6, tr(b), "", 0, "L", false, 0, "")
		pdf.CellFormat(25, 6, bv, "", 1, "R", false, 0, "")
	}
	pdf.SetFont("Helvetica", "B", 9)
	pdf.SetDrawColor(120, 120, 120)
	pdf.CellFormat(66, 7, "Gross earnings", "T", 0, "L", false, 0, "")
	pdf.CellFormat(25, 7, inr(d.Gross), "T", 0, "R", false, 0, "")
	pdf.CellFormat(66, 7, "Total deductions", "T", 0, "L", false, 0, "")
	pdf.CellFormat(25, 7, inr(d.Deductions), "T", 1, "R", false, 0, "")

	pdf.Ln(2)
	pdf.SetFillColor(30, 64, 175)
	pdf.SetTextColor(255, 255, 255)
	pdf.SetFont("Helvetica", "B", 11)
	pdf.CellFormat(91, 9, "Net pay", "", 0, "L", true, 0, "")
	pdf.CellFormat(91, 9, "Rs. "+inr(d.Net), "", 1, "R", true, 0, "")
	pdf.SetTextColor(20, 20, 20)
	pdf.SetFont("Helvetica", "I", 9)
	pdf.CellFormat(182, 7, amountInWords(d.Net), "", 1, "L", false, 0, "")

	if len(emp) > 0 {
		pdf.Ln(2)
		pdf.SetFont("Helvetica", "B", 8.5)
		pdf.CellFormat(182, 5.5, "Employer contributions (not part of take-home)", "", 1, "L", false, 0, "")
		pdf.SetFont("Helvetica", "", 8.5)
		for _, l := range emp {
			pdf.CellFormat(66, 5, tr(l.Name), "", 0, "L", false, 0, "")
			pdf.CellFormat(25, 5, inr(l.AmountPaise), "", 1, "R", false, 0, "")
		}
	}

	pdf.Ln(3)
	pdf.SetFont("Helvetica", "B", 8.5)
	pdf.CellFormat(182, 5.5, "Tax summary (financial year to date, excluding this month)", "", 1, "L", false, 0, "")
	pdf.SetFont("Helvetica", "", 8.5)
	reg := dash(d.Regime)
	pdf.CellFormat(182, 5, fmt.Sprintf("Tax regime: %s   Taxable gross YTD: Rs. %s   TDS deducted YTD: Rs. %s", reg, inr(d.YTDGross), inr(d.YTDTDS)), "", 1, "L", false, 0, "")

	if d.Disbursement != nil {
		pen{pdf, tr}.disbursementSection(d.Disbursement)
	}

	pdf.SetY(-22)
	pdf.SetFont("Helvetica", "I", 7.5)
	pdf.SetTextColor(120, 120, 120)
	pdf.CellFormat(182, 4, "This is a computer-generated payslip and does not require a signature.", "", 1, "C", false, 0, "")

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// AnnualStatement draws the statement as an A4 landscape PDF.
func (Renderer) AnnualStatement(a payroll.AnnualStatement) ([]byte, error) {
	pdf := fpdf.New("L", "mm", "A4", "")
	pdf.SetMargins(10, 10, 10)
	pdf.SetAutoPageBreak(true, 10)
	pdf.SetTitle("Annual statement "+a.EmpCode+" "+a.FinancialYear, false)
	pdf.AddPage()
	tr := pdf.UnicodeTranslatorFromDescriptor("")
	pdf.SetFillColor(30, 64, 175)
	pdf.SetTextColor(255, 255, 255)
	pdf.SetFont("Helvetica", "B", 14)
	pdf.CellFormat(277, 9, tr(a.Company.Name+" - Annual Salary Statement FY "+a.FinancialYear), "", 1, "L", true, 0, "")
	pdf.SetTextColor(20, 20, 20)
	pdf.SetFont("Helvetica", "", 9)
	pdf.Ln(2)
	pdf.CellFormat(140, 5, tr(fmt.Sprintf("Employee: %s (%s)   Designation: %s", a.Name, a.EmpCode, a.Designation)), "", 0, "L", false, 0, "")
	pdf.CellFormat(137, 5, tr(fmt.Sprintf("PAN: %s   Regime: %s   Joined: %s", dash(a.PAN), dash(a.Form16.Regime), timeutil.DisplayISODate(a.DOJ))), "", 1, "L", false, 0, "")
	pdf.Ln(2)

	cols := []struct {
		h string
		w float64
	}{{"Month", 24}, {"Paid days", 20}, {"LOP days", 20}, {"Gross", 45}, {"Deductions", 45}, {"Net pay", 45}, {"TDS", 45}}
	pdf.SetFont("Helvetica", "B", 9)
	pdf.SetFillColor(226, 232, 240)
	for _, c := range cols {
		pdf.CellFormat(c.w, 6.5, c.h, "1", 0, "C", true, 0, "")
	}
	pdf.Ln(-1)
	pdf.SetFont("Helvetica", "", 9)
	row := func(vals []string, bold bool) {
		if bold {
			pdf.SetFont("Helvetica", "B", 9)
		}
		for i, c := range cols {
			al := "R"
			if i == 0 {
				al = "L"
			}
			pdf.CellFormat(c.w, 6, vals[i], "1", 0, al, false, 0, "")
		}
		pdf.Ln(-1)
		pdf.SetFont("Helvetica", "", 9)
	}
	for _, m := range a.Months {
		row([]string{time.Date(m.PayYear, time.Month(m.PayMonth), 1, 0, 0, 0, 0, time.UTC).Format("Jan 2006"), fmt.Sprintf("%.1f", m.PaidDays), fmt.Sprintf("%.1f", m.LOPDays), inr(m.Gross), inr(m.Deductions), inr(m.Net), inr(m.TDS)}, false)
	}
	row([]string{"Total", fmt.Sprintf("%.1f", a.Totals.PaidDays), fmt.Sprintf("%.1f", a.Totals.LOPDays), inr(a.Totals.Gross), inr(a.Totals.Deductions), inr(a.Totals.Net), inr(a.Totals.TDS)}, true)
	if len(a.Months) == 0 {
		pdf.Ln(2)
		pdf.CellFormat(277, 6, "No finalised payslips exist for this financial year.", "", 1, "L", false, 0, "")
	}

	pdf.Ln(5)
	pdf.SetFont("Helvetica", "B", 10)
	pdf.CellFormat(277, 6, "Earnings and deductions by head (financial year total)", "", 1, "L", false, 0, "")
	pdf.SetFont("Helvetica", "", 9)
	for _, h := range a.Heads {
		pdf.CellFormat(90, 5.5, tr(h.Name), "B", 0, "L", false, 0, "")
		pdf.CellFormat(40, 5.5, "Rs. "+inr(a.HeadTotals[h.Code]), "B", 0, "R", false, 0, "")
		pdf.CellFormat(10, 5.5, "", "", 0, "L", false, 0, "")
		pdf.CellFormat(40, 5.5, map[string]string{"EARNING": "Earning", "DEDUCTION": "Deduction"}[h.Type], "", 1, "L", false, 0, "")
	}

	f := a.Form16
	pdf.Ln(5)
	pdf.SetFont("Helvetica", "B", 10)
	pdf.CellFormat(277, 6, tr("Form 16 Part B - tax computation summary"), "", 1, "L", false, 0, "")
	pdf.SetFont("Helvetica", "", 9)
	for _, kv := range [][2]string{{"Gross salary (actual, financial year to date)", inr(f.GrossSalary)}, {"Taxable gross salary", inr(f.TaxableGross)},
		{"Projected annual gross", inr(f.ProjectedGross)}, {"Taxable income", inr(f.TaxableIncome)}, {"Tax payable including cess", inr(f.TaxPayable)},
		{"TDS deducted", inr(f.TDSDeducted)}, {"Balance tax", inr(f.BalanceTax)}} {
		pdf.CellFormat(90, 5.5, tr(kv[0]), "B", 0, "L", false, 0, "")
		pdf.CellFormat(40, 5.5, "Rs. "+kv[1], "B", 1, "R", false, 0, "")
	}
	pdf.SetFont("Helvetica", "I", 8)
	pdf.Ln(3)
	pdf.MultiCell(277, 4, tr(fmt.Sprintf("Computed by payroll after %s using the %s regime. This is a summary of payroll figures, not the TRACES-issued Form 16; it covers %d finalised month(s).", dash(f.ComputedAfterMonth), dash(f.Regime), f.MonthsCovered)), "", "L", false)
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// Package render draws the PDF documents payroll stores (payslips, settlement statements, receipts and annual
// salary statements) with a pure-Go writer: no browser and no CGO. Dates are DD-MM-YYYY, amounts carry ₹ with
// Indian grouping, and text wraps inside its column instead of running over the next one.
package render

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"

	"github.com/SandeepHemba/HRMS/shared/timeutil"
)

// Renderer implements payroll.Renderer.
type Renderer struct{}

var _ payroll.Renderer = Renderer{}

// companyLine is the small print under the company name: address and GSTIN, whichever exist.
func companyLine(c payroll.CompanyInfo) string {
	var parts []string
	if a := strings.TrimSpace(c.Address); a != "" {
		parts = append(parts, a)
	}
	if g := strings.TrimSpace(c.GSTIN); g != "" {
		parts = append(parts, "GSTIN: "+g)
	}
	return strings.Join(parts, "   ")
}

func (d *doc) bytes() ([]byte, error) {
	var buf bytes.Buffer
	if err := d.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Payslip draws an A4 payslip.
func (Renderer) Payslip(p payroll.PayslipData) ([]byte, error) {
	period := time.Date(p.Year, time.Month(p.Month), 1, 0, 0, 0, 0, time.UTC).Format("January 2006")
	d := newDoc("P", "Payslip "+p.EmpCode+" "+period, p.Company.Name,
		fmt.Sprintf("Payslip for %s - %s (%s)", period, p.EmployeeName, p.EmpCode),
		"This is a computer-generated payslip and does not require a signature.")

	d.band(blue, p.Company.Name, 15, companyLine(p.Company))
	d.font("B", 12, ink)
	d.CellFormat(d.w, 8, "Payslip for "+period, "", 1, "C", false, 0, "")

	d.SetDrawColor(210, 210, 210)
	d.Line(d.left, d.GetY(), d.left+d.w, d.GetY())
	d.Ln(1.5)
	field := func(l1, v1, l2, v2 string) {
		d.row(5.5, false,
			cell{w: 24, text: l1, size: 8.5, rgb: grey}, cell{w: 67, text: v1, style: "B"},
			cell{w: 26, text: l2, size: 8.5, rgb: grey}, cell{w: 65, text: v2, style: "B"})
	}
	bank := orDash(p.BankName)
	if p.BankLast4 != "" {
		bank += "  A/c XXXX" + p.BankLast4
	}
	field("Employee", p.EmployeeName, "Employee ID", p.EmpCode)
	field("Designation", orDash(p.Designation), "Department", orDash(p.Department))
	field("Date of joining", orDash(timeutil.DisplayISODate(p.DOJ)), "PAN", orDash(p.PAN))
	field("UAN", orDash(p.UAN), "ESIC No.", orDash(p.ESIC))
	field("Bank", bank, "IFSC", orDash(p.IFSC))
	d.Ln(1.5)
	d.Line(d.left, d.GetY(), d.left+d.w, d.GetY())
	d.Ln(2)

	ot := ""
	if p.OTMinutes > 0 {
		ot = fmt.Sprintf("   Overtime: %dh %02dm", p.OTMinutes/60, p.OTMinutes%60)
	}
	d.row(6, false, cell{w: d.w, text: fmt.Sprintf("Days in month basis: %d    Paid days: %.1f    Loss of pay: %.1f%s", p.BasisDays, p.PaidDays, p.LOPDays, ot)})
	d.Ln(1)
	if len(p.Segments) > 1 {
		d.row(6, false, cell{w: d.w, text: "Salary revised mid-month, pro-rated", style: "B"})
		for i, s := range p.Segments {
			which := "old"
			if i > 0 {
				which = "revised"
			}
			d.row(4.8, false, cell{w: d.w, size: 8.5, text: fmt.Sprintf("%s to %s: %s salary effective %s, monthly gross %s, paid days %.1f",
				timeutil.DisplayISODate(s.From), timeutil.DisplayISODate(s.To), which, timeutil.DisplayISODate(s.EffectiveFrom), money(s.MonthlyGross), s.PaidDays)})
		}
		d.Ln(1.5)
	}

	var earn, ded, emp []payroll.LineView
	for _, l := range p.Lines {
		switch l.Type {
		case "EARNING":
			earn = append(earn, l)
		case "DEDUCTION":
			ded = append(ded, l)
		default:
			emp = append(emp, l)
		}
	}
	head := func() {
		d.fill(wash)
		d.font("B", 9, ink)
		d.SetDrawColor(180, 180, 180)
		d.CellFormat(65, 7, "Earnings", "B", 0, "L", true, 0, "")
		d.CellFormat(24, 7, "Amount (₹)", "B", 0, "R", true, 0, "")
		d.CellFormat(4, 7, "", "B", 0, "L", true, 0, "")
		d.CellFormat(65, 7, "Deductions", "B", 0, "L", true, 0, "")
		d.CellFormat(24, 7, "Amount (₹)", "B", 1, "R", true, 0, "")
	}
	d.need(14)
	head()
	d.onBreak = head
	for i := 0; i < max(len(earn), len(ded)); i++ {
		var a, av, b, bv string
		if i < len(earn) {
			a, av = earn[i].Name, inr(earn[i].AmountPaise)
		}
		if i < len(ded) {
			b, bv = ded[i].Name, inr(ded[i].AmountPaise)
		}
		d.row(6, false, cell{w: 65, text: a}, cell{w: 24, text: av, align: "R"}, cell{w: 4}, cell{w: 65, text: b}, cell{w: 24, text: bv, align: "R"})
	}
	d.onBreak = nil
	d.SetDrawColor(120, 120, 120)
	d.Line(d.left, d.GetY(), d.left+d.w, d.GetY())
	d.row(7, false, cell{w: 65, text: "Gross earnings", style: "B"}, cell{w: 24, text: inr(p.Gross), style: "B", align: "R"}, cell{w: 4},
		cell{w: 65, text: "Total deductions", style: "B"}, cell{w: 24, text: inr(p.Deductions), style: "B", align: "R"})

	d.Ln(2)
	d.total("Net pay", money(p.Net), true)
	d.row(7, false, cell{w: d.w, text: amountInWords(p.Net), style: "I"})

	if len(emp) > 0 {
		d.Ln(2)
		d.need(11) // the heading stays with its first line
		d.row(5.5, false, cell{w: d.w, text: "Employer contributions (not part of take-home)", style: "B", size: 8.5})
		for _, l := range emp {
			d.row(5, false, cell{w: 65, text: l.Name, size: 8.5}, cell{w: 24, text: inr(l.AmountPaise), size: 8.5, align: "R"})
		}
	}

	d.Ln(3)
	d.need(11)
	d.row(5.5, false, cell{w: d.w, text: "Tax summary (financial year to date, excluding this month)", style: "B", size: 8.5})
	d.row(5, false, cell{w: d.w, size: 8.5, text: fmt.Sprintf("Tax regime: %s   Taxable gross YTD: %s   TDS deducted YTD: %s", orDash(p.Regime), money(p.YTDGross), money(p.YTDTDS))})

	if p.Disbursement != nil {
		d.disbursementSection(p.Disbursement)
	}
	return d.bytes()
}

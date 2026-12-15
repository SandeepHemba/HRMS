package render

import (
	"fmt"
	"time"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"

	"github.com/SandeepHemba/HRMS/shared/timeutil"
)

// AnnualStatement draws the statement as an A4 landscape PDF.
func (Renderer) AnnualStatement(a payroll.AnnualStatement) ([]byte, error) {
	d := newDoc("L", "Annual statement "+a.EmpCode+" "+a.FinancialYear, a.Company.Name,
		fmt.Sprintf("Annual salary statement FY %s - %s (%s)", a.FinancialYear, a.Name, a.EmpCode),
		"Computer-generated statement of payroll figures; it does not require a signature.")

	d.band(blue, a.Company.Name+" - Annual Salary Statement FY "+a.FinancialYear, 14, "")
	d.pairs("Employee", fmt.Sprintf("%s (%s)", a.Name, a.EmpCode), "Designation", orDash(a.Designation),
		"PAN", orDash(a.PAN), "Regime", orDash(a.Form16.Regime), "Joined", orDash(timeutil.DisplayISODate(a.DOJ)))
	d.Ln(2)

	rest := (d.w - 76) / 4
	cols := []struct {
		h string
		w float64
	}{{"Month", 28}, {"Paid days", 24}, {"LOP days", 24}, {"Gross (₹)", rest}, {"Deductions (₹)", rest}, {"Net pay (₹)", rest}, {"TDS (₹)", rest}}
	head := func() {
		d.fill([3]int{226, 232, 240})
		d.font("B", 9, ink)
		d.SetDrawColor(150, 150, 150)
		for _, c := range cols {
			d.CellFormat(c.w, 6.5, c.h, "1", 0, "C", true, 0, "")
		}
		d.Ln(-1)
	}
	row := func(vals []string, bold bool) {
		style := ""
		if bold {
			style = "B"
		}
		cells := make([]cell, len(cols))
		for i, c := range cols {
			al := "R"
			if i == 0 {
				al = "L"
			}
			cells[i] = cell{w: c.w, text: vals[i], align: al, style: style}
		}
		d.row(6, true, cells...)
	}
	d.need(20)
	head()
	d.onBreak = head
	for _, m := range a.Months {
		row([]string{time.Date(m.PayYear, time.Month(m.PayMonth), 1, 0, 0, 0, 0, time.UTC).Format("Jan 2006"), fmt.Sprintf("%.1f", m.PaidDays), fmt.Sprintf("%.1f", m.LOPDays),
			inr(m.Gross), inr(m.Deductions), inr(m.Net), inr(m.TDS)}, false)
	}
	row([]string{"Total", fmt.Sprintf("%.1f", a.Totals.PaidDays), fmt.Sprintf("%.1f", a.Totals.LOPDays), inr(a.Totals.Gross), inr(a.Totals.Deductions), inr(a.Totals.Net), inr(a.Totals.TDS)}, true)
	d.onBreak = nil
	if len(a.Months) == 0 {
		d.Ln(2)
		d.row(6, false, cell{w: d.w, text: "No finalised payslips exist for this financial year."})
	}

	d.Ln(5)
	d.need(24) // the title stays with the table
	d.row(6, false, cell{w: d.w, text: "Earnings and deductions by head (financial year total)", style: "B", size: 10})
	heads := func() {
		d.fill([3]int{226, 232, 240})
		d.font("B", 9, ink)
		d.SetDrawColor(150, 150, 150)
		d.CellFormat(150, 6, "Component", "B", 0, "L", true, 0, "")
		d.CellFormat(40, 6, "Type", "B", 0, "L", true, 0, "")
		d.CellFormat(60, 6, "Total (₹)", "B", 1, "R", true, 0, "")
	}
	d.need(14)
	heads()
	d.onBreak = heads
	for _, h := range a.Heads {
		d.row(5.6, true, cell{w: 150, text: h.Name}, cell{w: 40, text: label(h.Type)}, cell{w: 60, text: inr(a.HeadTotals[h.Code]), align: "R"})
	}
	d.onBreak = nil

	f := a.Form16
	d.Ln(5)
	d.need(14)
	d.row(6, false, cell{w: d.w, text: "Form 16 Part B - tax computation summary", style: "B", size: 10})
	for _, kv := range []struct {
		l string
		v int64
	}{{"Gross salary (actual, financial year to date)", f.GrossSalary}, {"Taxable gross salary", f.TaxableGross}, {"Projected annual gross", f.ProjectedGross},
		{"Taxable income", f.TaxableIncome}, {"Tax payable including cess", f.TaxPayable}, {"TDS deducted", f.TDSDeducted}, {"Balance tax", f.BalanceTax}} {
		d.row(5.6, true, cell{w: 150, text: kv.l}, cell{w: 50, text: money(kv.v), align: "R"})
	}
	d.Ln(3)
	d.row(4.2, false, cell{w: d.w, style: "I", size: 8, text: fmt.Sprintf("Computed by payroll after %s using the %s regime. This is a summary of payroll figures, not the TRACES-issued Form 16; it covers %d finalised month(s).",
		orDash(f.ComputedAfterMonth), orDash(f.Regime), f.MonthsCovered)})
	return d.bytes()
}

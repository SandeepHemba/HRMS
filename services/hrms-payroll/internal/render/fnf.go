package render

import (
	"fmt"
	"time"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/finance"

	"github.com/SandeepHemba/HRMS/shared/timeutil"
)

// Fnf draws the full and final settlement statement of account.
func (Renderer) Fnf(company string, v finance.FnfView, bd finance.FnfBreakdown, at time.Time) ([]byte, error) {
	d := newDoc("P", "Full and final settlement "+v.EmpCode, company,
		fmt.Sprintf("Full and final settlement - %s (%s)", v.EmployeeName, v.EmpCode),
		"Generated "+timeutil.DisplayDateTime(at)+". Computer-generated; it does not require a signature.")

	d.band(blue, company, 15, "")
	d.font("B", 12, ink)
	d.CellFormat(d.w, 8, "Full and Final Settlement", "", 1, "C", false, 0, "")
	field := func(l, r string) {
		d.row(5.5, false, cell{w: 46, text: l, rgb: grey}, cell{w: 136, text: orDash(r), style: "B"})
	}
	field("Employee", v.EmployeeName+" ("+v.EmpCode+")")
	field("Designation", v.Designation)
	field("Date of joining", timeutil.DisplayISODate(v.DOJ))
	field("Last working day", timeutil.DisplayISODate(v.LastWorkingDay))
	field("Completed service", plural(v.CompletedYears, "year", "years"))
	field("Reason for exit", v.ExitReason)
	d.Ln(2)

	line := func(lbl, note string, amt int64, bold bool) {
		st := ""
		if bold {
			st = "B"
		}
		d.row(6, true, cell{w: 88, text: lbl, style: st}, cell{w: 54, text: note, size: 8, rgb: grey}, cell{w: 40, text: money(amt), style: st, align: "R"})
	}
	rows := finance.StatementLines(v, bd)
	section := func(recovery bool) {
		for _, l := range rows {
			if l.Recovery == recovery {
				line(l.Label, l.Note, l.Amount, false)
			}
		}
	}
	d.Ln(1.5)
	d.heading("Payable to the employee", ink)
	section(false)
	line("Total payable", "", v.TotalEarningsPaise, true)
	d.Ln(1.5)
	d.heading("Recovered from the employee", ink)
	section(true)
	line("Total recovered", "", v.TotalRecoveriesPaise, true)
	d.Ln(2)

	name, n := "Net amount payable to the employee", v.NetPayablePaise
	if n < 0 {
		name, n = "Net amount recoverable from the employee", -n
	}
	d.total(name, money(n), true)
	if v.GratuityPaise > 0 {
		d.row(5, false, cell{w: d.w, size: 8, text: "Gratuity exempt from tax: " + money(v.GratuityExemptPaise) + "; taxable: " + money(v.GratuityTaxablePaise) + "."})
	}
	if v.PaidOn != nil && v.PaymentMode != nil && v.PaymentReference != nil {
		d.row(6, false, cell{w: d.w, style: "B", text: "Paid on " + timeutil.DisplayISODate(*v.PaidOn) + " by " + label(*v.PaymentMode) + ", reference " + *v.PaymentReference})
	}
	return d.bytes()
}

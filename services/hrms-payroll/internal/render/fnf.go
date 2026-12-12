package render

import (
	"bytes"
	"fmt"
	"time"

	"github.com/go-pdf/fpdf"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/finance"

	"github.com/SandeepHemba/HRMS/shared/timeutil"
)

// RenderFnf draws the F&F statement of account.
func (Renderer) Fnf(company string, v finance.FnfView, bd finance.FnfBreakdown, at time.Time) ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(14, 14, 14)
	pdf.SetAutoPageBreak(true, 14)
	pdf.SetTitle("Full and final settlement "+v.EmpCode, false)
	pdf.AddPage()
	tr := pdf.UnicodeTranslatorFromDescriptor("")
	pdf.SetFillColor(30, 64, 175)
	pdf.SetTextColor(255, 255, 255)
	pdf.SetFont("Helvetica", "B", 15)
	pdf.CellFormat(182, 10, tr(company), "", 1, "L", true, 0, "")
	pdf.SetTextColor(20, 20, 20)
	pdf.Ln(2)
	pdf.SetFont("Helvetica", "B", 12)
	pdf.CellFormat(182, 8, "Full and Final Settlement", "", 1, "C", false, 0, "")
	row := func(l, r string) {
		pdf.SetFont("Helvetica", "", 9)
		pdf.SetTextColor(100, 100, 100)
		pdf.CellFormat(46, 5.5, l, "", 0, "L", false, 0, "")
		pdf.SetTextColor(20, 20, 20)
		pdf.SetFont("Helvetica", "B", 9)
		pdf.CellFormat(136, 5.5, tr(r), "", 1, "L", false, 0, "")
	}
	row("Employee", v.EmployeeName+" ("+v.EmpCode+")")
	row("Designation", v.Designation)
	row("Date of joining", timeutil.DisplayISODate(v.DOJ))
	row("Last working day", timeutil.DisplayISODate(v.LastWorkingDay))
	row("Completed service", fmt.Sprintf("%d year(s)", v.CompletedYears))
	row("Reason for exit", v.ExitReason)
	pdf.Ln(2)
	line := func(label, note string, amt int64, bold bool) {
		st := ""
		if bold {
			st = "B"
		}
		pdf.SetFont("Helvetica", st, 9)
		pdf.CellFormat(100, 6, tr(label), "B", 0, "L", false, 0, "")
		pdf.SetFont("Helvetica", "", 8)
		pdf.CellFormat(42, 6, tr(note), "B", 0, "L", false, 0, "")
		pdf.SetFont("Helvetica", st, 9)
		pdf.CellFormat(40, 6, "Rs. "+inr(amt), "B", 1, "R", false, 0, "")
	}
	head := func(t string) {
		pdf.Ln(1.5)
		pdf.SetFont("Helvetica", "B", 10)
		pdf.SetFillColor(238, 242, 255)
		pdf.CellFormat(182, 6.5, t, "", 1, "L", true, 0, "")
	}
	head("Payable to the employee")
	line("Gratuity", fmt.Sprintf("%d yrs, 15/26 of Basic+DA", v.CompletedYears), v.GratuityPaise, false)
	for _, l := range bd.Leave {
		if l.AmountPaise > 0 || l.Days > 0 {
			line("Leave encashment - "+l.Name, fmt.Sprintf("%.1f day(s)", l.Days), l.AmountPaise, false)
		}
	}
	if v.ManualAdjustmentPaise > 0 {
		line("Adjustment", v.ManualAdjustmentReason, v.ManualAdjustmentPaise, false)
	}
	line("Total payable", "", v.TotalEarningsPaise, true)
	head("Recovered from the employee")
	line("Notice period shortfall", fmt.Sprintf("%d of %d day(s) served", v.NoticeServedDays, v.RequiredNoticeDays), v.NoticeRecoveryPaise, false)
	for _, l := range bd.Loans {
		kind := "Loan Recovery - "
		if l.Advance {
			kind = "Advance Recovery - "
		}
		line(kind+l.Head, "principal + interest to date", l.OutstandPaise, false)
	}
	for _, l := range bd.Advances {
		line("Advance Recovery - "+l.Label, "", l.AmountPaise, false)
	}
	for _, l := range bd.Uniform {
		line("Uniform - "+l.Label, "", l.AmountPaise, false)
	}
	if v.ManualAdjustmentPaise < 0 {
		line("Adjustment", v.ManualAdjustmentReason, -v.ManualAdjustmentPaise, false)
	}
	line("Total recovered", "", v.TotalRecoveriesPaise, true)
	pdf.Ln(2)
	pdf.SetFont("Helvetica", "B", 11)
	label := "Net amount payable to the employee"
	if v.NetPayablePaise < 0 {
		label = "Net amount recoverable from the employee"
	}
	pdf.CellFormat(142, 8, label, "", 0, "L", false, 0, "")
	n := v.NetPayablePaise
	if n < 0 {
		n = -n
	}
	pdf.CellFormat(40, 8, "Rs. "+inr(n), "", 1, "R", false, 0, "")
	pdf.Ln(4)
	pdf.SetFont("Helvetica", "I", 8)
	pdf.SetTextColor(110, 110, 110)
	pdf.CellFormat(182, 5, "Final month's salary is paid through the regular payroll run up to the last working day. Generated "+timeutil.DisplayDateTime(at)+".", "", 1, "L", false, 0, "")
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

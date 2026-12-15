package render

import (
	"fmt"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"

	"github.com/SandeepHemba/HRMS/shared/timeutil"
)

// Drawing of payments and missed-attendance recovery: a section of the payslip, and the receipt of an off-cycle
// payout. Both share the same blocks so a payout reads the same everywhere.

func rupees(v *int64) string {
	if v == nil {
		return "-"
	}
	return money(*v)
}

func kindLabel(k string) string {
	switch k {
	case "REGULAR_RUN":
		return "Regular payroll"
	case "OFF_CYCLE_RETRO":
		return "Off-cycle missed salary"
	}
	return label(k)
}

func dayStatus(s string) string {
	if s == "MISSING" {
		return "No record"
	}
	return label(s)
}

func (d *doc) payments(pays []payroll.PaymentView) {
	if len(pays) == 0 {
		return
	}
	head := func() {
		d.font("B", 8, ink)
		d.SetDrawColor(180, 180, 180)
		d.CellFormat(34, 6, "Payment", "B", 0, "L", false, 0, "")
		d.CellFormat(26, 6, "Amount (₹)", "B", 0, "R", false, 0, "")
		d.CellFormat(22, 6, "  Mode", "B", 0, "L", false, 0, "")
		d.CellFormat(52, 6, "Reference / UTR", "B", 0, "L", false, 0, "")
		d.CellFormat(24, 6, "Paid on", "B", 0, "L", false, 0, "")
		d.CellFormat(24, 6, "Status", "B", 1, "L", false, 0, "")
	}
	d.need(14)
	head()
	d.onBreak = head
	for _, v := range pays {
		by := firstNonEmpty(v.PaidBy, v.RecordedBy)
		if by != "" {
			d.need(5.6 + 4.2) // a payment and the line naming who recorded it stay together
		}
		d.row(5.6, false,
			cell{w: 34, text: kindLabel(v.Kind), size: 8.5}, cell{w: 26, text: inr(v.AmountPaise), size: 8.5, align: "R"},
			cell{w: 22, text: "  " + orDash(label(v.PaymentMode)), size: 8.5}, cell{w: 52, text: orDash(v.PaymentReference), size: 8.5},
			cell{w: 24, text: orDash(timeutil.DisplayISODate(v.PaidOn)), size: 8.5}, cell{w: 24, text: orDash(label(v.Status)), size: 8.5})
		if by != "" {
			d.row(4.2, false, cell{w: d.w, text: "   recorded by " + by, style: "I", size: 7.5, rgb: [3]int{110, 110, 110}})
		}
	}
	d.onBreak = nil
	d.Ln(1.5)
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

func (d *doc) retro(b payroll.RetroBreakdown) {
	head := "Missed attendance of " + b.SourcePeriod
	switch b.Role {
	case payroll.RetroIncludedHere:
		head += " - paid with this payslip"
	case payroll.RetroSourceOfThis:
		if b.Settlement == "REGULAR_RUN" {
			head += " - paid with the " + b.AppliedPeriod + " payroll run (this payslip's month)"
		} else {
			head += " - paid off-cycle (this payslip's month)"
		}
	}
	d.need(24)
	d.row(6, false, cell{w: d.w, text: head, style: "B"})
	d.pairs("Payable days recovered", fmt.Sprintf("%+.1f", b.PayableDaysDelta), "Originally paid net", rupees(b.OriginalNet))
	d.pairs("Recovered gross", rupees(b.Gross), "Statutory", rupees(b.Statutory), "TDS", rupees(b.TDS), "Net", rupees(b.Net))
	settle := map[string]string{"REGULAR_RUN": "with the regular payroll run", "OFF_CYCLE_RETRO": "as an off-cycle payment"}[b.Settlement]
	if b.Payment != nil {
		d.pairs("Settled", orDash(settle), "Reference", orDash(b.Payment.PaymentReference), "Paid on", orDash(timeutil.DisplayISODate(b.Payment.PaidOn)))
	} else if settle != "" {
		d.pairs("Settled", settle)
	}
	if len(b.Days) == 0 {
		d.Ln(1)
		return
	}
	cols := []struct {
		h string
		w float64
	}{{"Date", 22}, {"Change", 46}, {"Days", 12}, {"Source", 34}, {"Verified by", 42}, {"Verified on", 26}}
	tableHead := func() {
		d.font("B", 8, ink)
		d.SetDrawColor(200, 200, 200)
		for _, c := range cols {
			d.CellFormat(c.w, 5.6, c.h, "B", 0, "L", false, 0, "")
		}
		d.Ln(5.6)
	}
	d.need(14)
	tableHead()
	d.onBreak = tableHead
	for _, day := range b.Days {
		if day.PayableDelta == 0 {
			continue
		}
		on := "-"
		if day.VerifiedAt != nil {
			on = timeutil.DisplayDateIST(*day.VerifiedAt) // a moment, so the date as it was in India
		}
		note := day.Note
		if day.ClientRef != "" {
			if note != "" {
				note += "  "
			}
			note += "Client ref: " + day.ClientRef
		}
		if note != "" {
			d.need(5 + 4.2)
		}
		d.row(5, false,
			cell{w: 22, text: timeutil.DisplayISODate(day.Date), size: 8}, cell{w: 46, text: dayStatus(day.OldStatus) + " → " + dayStatus(day.NewStatus), size: 8},
			cell{w: 12, text: fmt.Sprintf("%+.1f", day.PayableDelta), size: 8}, cell{w: 34, text: orDash(label(day.Source)), size: 8},
			cell{w: 42, text: orDash(day.VerifiedByName), size: 8}, cell{w: 26, text: on, size: 8})
		if note != "" {
			d.row(4.2, false, cell{w: d.w, text: "   " + note, style: "I", size: 7.5, rgb: [3]int{110, 110, 110}})
		}
	}
	d.onBreak = nil
	d.Ln(2)
}

// disbursementSection is added to a payslip only when it has payments or missed-attendance detail.
func (d *doc) disbursementSection(x *payroll.Disbursement) {
	d.Ln(4)
	d.heading("Payment Details & Retroactive Attendance Recovery", blue)
	d.Ln(1.5)
	d.payments(x.Payments)
	for _, b := range x.Retro {
		d.retro(b)
	}
}

// RetroReceipt draws the proof of an off-cycle missed-salary payout.
func (Renderer) RetroReceipt(r payroll.RetroReceipt) ([]byte, error) {
	d := newDoc("P", "Missed salary receipt "+r.EmpCode, r.Company.Name,
		fmt.Sprintf("Missed salary payment receipt - %s (%s)", r.EmployeeName, r.EmpCode),
		"Computer-generated receipt, issued "+timeutil.DisplayDateTime(r.IssuedAt)+". It does not require a signature.")

	d.band(blue, r.Company.Name, 15, companyLine(r.Company))
	d.font("B", 12, ink)
	d.CellFormat(d.w, 8, "Missed Salary Payment Receipt", "", 1, "C", false, 0, "")
	d.row(5.5, false, cell{w: d.w, text: "Salary recovered for " + r.Adjustment.SourcePeriod + " attendance, paid off-cycle", align: "C"})
	d.Ln(2)
	d.pairs("Employee", r.EmployeeName, "Employee ID", r.EmpCode)
	d.pairs("Receipt issued", timeutil.DisplayDateIST(r.IssuedAt), "Receipt no.", r.Payment.ID.String()[:8])
	d.Ln(1)

	d.heading("Payment", blue)
	d.Ln(1.5)
	d.payments([]payroll.PaymentView{r.Payment})

	d.total("Amount paid", money(r.Payment.AmountPaise), true)
	d.row(7, false, cell{w: d.w, text: amountInWords(r.Payment.AmountPaise), style: "I"})
	d.Ln(2)

	d.heading("Recovery details", blue)
	d.Ln(1.5)
	d.retro(r.Adjustment)
	return d.bytes()
}

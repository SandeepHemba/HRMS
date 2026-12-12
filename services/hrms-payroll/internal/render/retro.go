package render

import (
	"bytes"
	"fmt"

	"github.com/go-pdf/fpdf"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"

	"github.com/SandeepHemba/HRMS/shared/timeutil"
)

// Drawing of payments and missed-attendance recovery: a section of the payslip, and the receipt of an
// off-cycle payout. Both share the same blocks so a payout reads the same everywhere.

type pen struct {
	pdf *fpdf.Fpdf
	tr  func(string) string
}

func (p pen) bar(text string) {
	p.pdf.SetFillColor(238, 242, 255)
	p.pdf.SetTextColor(30, 64, 175)
	p.pdf.SetFont("Helvetica", "B", 9.5)
	p.pdf.CellFormat(182, 7, p.tr(text), "", 1, "L", true, 0, "")
	p.pdf.SetTextColor(20, 20, 20)
}

func (p pen) kv(pairs ...string) { // label/value pairs on one line, label grey, value bold
	for i := 0; i+1 < len(pairs); i += 2 {
		p.pdf.SetFont("Helvetica", "", 8.5)
		p.pdf.SetTextColor(100, 100, 100)
		p.pdf.CellFormat(float64(len(pairs[i]))*1.75+4, 5.2, p.tr(pairs[i]), "", 0, "L", false, 0, "")
		p.pdf.SetTextColor(20, 20, 20)
		p.pdf.SetFont("Helvetica", "B", 8.5)
		w := float64(len(pairs[i+1]))*1.9 + 5
		p.pdf.CellFormat(w, 5.2, p.tr(pairs[i+1]), "", 0, "L", false, 0, "")
	}
	p.pdf.Ln(5.4)
}

func rupees(v *int64) string {
	if v == nil {
		return "-"
	}
	return "Rs. " + inr(*v)
}

func kindLabel(k string) string {
	switch k {
	case "REGULAR_RUN":
		return "Regular payroll"
	case "OFF_CYCLE_RETRO":
		return "Off-cycle missed salary"
	}
	return k
}

func dayStatus(s string) string {
	if s == "MISSING" {
		return "no record"
	}
	return s
}

func (p pen) payments(pays []payroll.PaymentView) {
	if len(pays) == 0 {
		return
	}
	cols := []struct {
		h string
		w float64
		a string
	}{{"Payment", 38, "L"}, {"Amount (Rs.)", 27, "R"}, {"Mode", 24, "L"}, {"Reference / UTR", 46, "L"}, {"Paid on", 24, "L"}, {"Status", 23, "L"}}
	p.pdf.SetFont("Helvetica", "B", 8)
	p.pdf.SetDrawColor(180, 180, 180)
	for _, c := range cols {
		p.pdf.CellFormat(c.w, 6, c.h, "B", 0, c.a, false, 0, "")
	}
	p.pdf.Ln(6)
	p.pdf.SetFont("Helvetica", "", 8.5)
	for _, v := range pays {
		vals := []string{kindLabel(v.Kind), inr(v.AmountPaise), v.PaymentMode, v.PaymentReference, timeutil.DisplayISODate(v.PaidOn), v.Status}
		for i, c := range cols {
			p.pdf.CellFormat(c.w, 5.6, p.tr(dash(vals[i])), "", 0, c.a, false, 0, "")
		}
		p.pdf.Ln(5.6)
		if by := firstNonEmpty(v.PaidBy, v.RecordedBy); by != "" {
			p.pdf.SetFont("Helvetica", "I", 7.5)
			p.pdf.SetTextColor(110, 110, 110)
			p.pdf.CellFormat(182, 4.2, p.tr("   recorded by "+by), "", 1, "L", false, 0, "")
			p.pdf.SetTextColor(20, 20, 20)
			p.pdf.SetFont("Helvetica", "", 8.5)
		}
	}
	p.pdf.Ln(1.5)
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

func (p pen) retro(b payroll.RetroBreakdown) {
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
	p.pdf.SetFont("Helvetica", "B", 9)
	p.pdf.CellFormat(182, 6, p.tr(head), "", 1, "L", false, 0, "")
	p.kv("Payable days recovered", fmt.Sprintf("%+.1f", b.PayableDaysDelta), "Originally paid net", rupees(b.OriginalNet))
	p.kv("Recovered gross", rupees(b.Gross), "Statutory", rupees(b.Statutory), "TDS", rupees(b.TDS), "Net", rupees(b.Net))
	settle := map[string]string{"REGULAR_RUN": "with the regular payroll run", "OFF_CYCLE_RETRO": "as an off-cycle payment"}[b.Settlement]
	if b.Payment != nil {
		p.kv("Settled", settle, "Reference", dash(b.Payment.PaymentReference), "Paid on", dash(timeutil.DisplayISODate(b.Payment.PaidOn)))
	} else if settle != "" {
		p.kv("Settled", settle)
	}
	if len(b.Days) == 0 {
		p.pdf.Ln(1)
		return
	}
	cols := []struct {
		h string
		w float64
	}{{"Date", 22}, {"Change", 46}, {"Days", 14}, {"Source", 32}, {"Verified by", 42}, {"Verified on", 26}}
	p.pdf.SetFont("Helvetica", "B", 8)
	p.pdf.SetDrawColor(200, 200, 200)
	for _, c := range cols {
		p.pdf.CellFormat(c.w, 5.6, c.h, "B", 0, "L", false, 0, "")
	}
	p.pdf.Ln(5.6)
	for _, d := range b.Days {
		if d.PayableDelta == 0 {
			continue
		}
		on := ""
		if d.VerifiedAt != nil {
			on = timeutil.DisplayDate(*d.VerifiedAt)
		}
		vals := []string{timeutil.DisplayISODate(d.Date), dayStatus(d.OldStatus) + " -> " + dayStatus(d.NewStatus), fmt.Sprintf("%+.1f", d.PayableDelta), d.Source, dash(d.VerifiedByName), dash(on)}
		p.pdf.SetFont("Helvetica", "", 8)
		for i, c := range cols {
			p.pdf.CellFormat(c.w, 5, p.tr(vals[i]), "", 0, "L", false, 0, "")
		}
		p.pdf.Ln(5)
		if note := firstNonEmpty(d.Note, ""); note != "" || d.ClientRef != "" {
			txt := note
			if d.ClientRef != "" {
				if txt != "" {
					txt += "  "
				}
				txt += "Client ref: " + d.ClientRef
			}
			p.pdf.SetFont("Helvetica", "I", 7.5)
			p.pdf.SetTextColor(110, 110, 110)
			p.pdf.CellFormat(182, 4.2, p.tr("   "+txt), "", 1, "L", false, 0, "")
			p.pdf.SetTextColor(20, 20, 20)
		}
	}
	p.pdf.Ln(2)
}

// disbursementSection is added to a payslip only when it has payments or missed-attendance detail.
func (p pen) disbursementSection(d *payroll.Disbursement) {
	p.pdf.Ln(4)
	p.bar("Payment Details & Retroactive Attendance Recovery")
	p.pdf.Ln(1.5)
	p.payments(d.Payments)
	for _, b := range d.Retro {
		p.retro(b)
	}
}

// RetroReceipt draws the proof of an off-cycle missed-salary payout.
func (Renderer) RetroReceipt(r payroll.RetroReceipt) ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(14, 14, 14)
	pdf.SetAutoPageBreak(true, 14)
	pdf.SetTitle("Missed salary receipt "+r.EmpCode, false)
	pdf.AddPage()
	tr := pdf.UnicodeTranslatorFromDescriptor("")
	p := pen{pdf, tr}

	pdf.SetFillColor(30, 64, 175)
	pdf.SetTextColor(255, 255, 255)
	pdf.SetFont("Helvetica", "B", 15)
	pdf.CellFormat(182, 10, tr(r.Company.Name), "", 1, "L", true, 0, "")
	pdf.SetFont("Helvetica", "", 8.5)
	pdf.CellFormat(182, 5, tr(r.Company.Address+"   GSTIN: "+r.Company.GSTIN), "", 1, "L", true, 0, "")
	pdf.SetTextColor(20, 20, 20)
	pdf.Ln(3)
	pdf.SetFont("Helvetica", "B", 12)
	pdf.CellFormat(182, 8, "Missed Salary Payment Receipt", "", 1, "C", false, 0, "")
	pdf.SetFont("Helvetica", "", 9)
	pdf.CellFormat(182, 5.5, tr("Salary recovered for "+r.Adjustment.SourcePeriod+" attendance, paid off-cycle"), "", 1, "C", false, 0, "")
	pdf.Ln(2)
	p.kv("Employee", r.EmployeeName, "Employee ID", r.EmpCode)
	p.kv("Receipt issued", timeutil.DisplayDate(r.IssuedAt), "Receipt no.", r.Payment.ID.String()[:8])
	pdf.Ln(1)

	p.bar("Payment")
	pdf.Ln(1.5)
	p.payments([]payroll.PaymentView{r.Payment})

	pdf.SetFillColor(30, 64, 175)
	pdf.SetTextColor(255, 255, 255)
	pdf.SetFont("Helvetica", "B", 11)
	pdf.CellFormat(91, 9, "Amount paid", "", 0, "L", true, 0, "")
	pdf.CellFormat(91, 9, "Rs. "+inr(r.Payment.AmountPaise), "", 1, "R", true, 0, "")
	pdf.SetTextColor(20, 20, 20)
	pdf.SetFont("Helvetica", "I", 9)
	pdf.CellFormat(182, 7, amountInWords(r.Payment.AmountPaise), "", 1, "L", false, 0, "")
	pdf.Ln(2)

	p.bar("Recovery details")
	pdf.Ln(1.5)
	p.retro(r.Adjustment)

	pdf.SetY(-22)
	pdf.SetFont("Helvetica", "I", 7.5)
	pdf.SetTextColor(120, 120, 120)
	pdf.CellFormat(182, 4, fmt.Sprintf("Computer-generated receipt, issued %s. It does not require a signature.", timeutil.DisplayDateTime(r.IssuedAt)), "", 1, "C", false, 0, "")

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

package payroll

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// PaymentView is one entry of the permanent payment ledger.
type PaymentView struct {
	ID                uuid.UUID  `json:"id"`
	Kind              string     `json:"kind"` // REGULAR_RUN | OFF_CYCLE_RETRO
	AmountPaise       int64      `json:"amount_paise"`
	PaymentMode       string     `json:"payment_mode"`
	PaymentReference  string     `json:"payment_reference"`
	PaidOn            string     `json:"paid_on,omitempty"`
	Status            string     `json:"status"`
	Note              string     `json:"note,omitempty"`
	RecordedBy        string     `json:"recorded_by,omitempty"` // name of the user who recorded it
	PaidBy            string     `json:"paid_by,omitempty"`     // name of the user who disbursed it
	RunID             *uuid.UUID `json:"run_id,omitempty"`
	RetroAdjustmentID *uuid.UUID `json:"retro_adjustment_id,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
}

// Roles of an adjustment on a payslip.
const (
	RetroIncludedHere = "INCLUDED_IN_THIS_PAYSLIP" // paid with this payslip as a "Missed Attendance Pay" line
	RetroSourceOfThis = "SOURCE_OF_THIS_PAYSLIP"   // recovers days of this payslip's month, paid off-cycle or with a later run
)

// RetroBreakdown is the provenance of missed-attendance pay: which month it recovers, what it was
// worth, the dates behind it, who verified them and how and when it was settled.
type RetroBreakdown struct {
	AdjustmentID     uuid.UUID      `json:"adjustment_id"`
	Role             string         `json:"role"`
	SourceMonth      int            `json:"source_month"`
	SourceYear       int            `json:"source_year"`
	SourcePeriod     string         `json:"source_period"` // "Nov 2026"
	Status           string         `json:"status"`
	Settlement       string         `json:"settlement,omitempty"` // REGULAR_RUN | OFF_CYCLE_RETRO once paid or applied
	PayableDaysDelta float64        `json:"payable_days_delta"`
	OriginalNet      *int64         `json:"original_net_paise"`
	Gross            *int64         `json:"gross_paise"`
	Statutory        *int64         `json:"statutory_paise"`
	TDS              *int64         `json:"tds_paise"`
	Net              *int64         `json:"net_paise"`
	Taxable          *int64         `json:"taxable_paise"`
	AppliedRunID     *uuid.UUID     `json:"applied_run_id,omitempty"`
	AppliedPeriod    string         `json:"applied_period,omitempty"` // month of the run that carried it, "Dec 2026"
	Payment          *PaymentView   `json:"payment,omitempty"`
	PaidAt           *time.Time     `json:"paid_at,omitempty"`
	Days             []RetroDayView `json:"days"`
}

// Disbursement is the payment and missed-attendance detail a payslip document shows.
type Disbursement struct {
	Payments []PaymentView
	Retro    []RetroBreakdown
}

// RetroReceipt is the proof of an off-cycle missed-salary payout.
type RetroReceipt struct {
	Company      CompanyInfo
	EmployeeName string
	EmpCode      string
	Adjustment   RetroBreakdown
	Payment      PaymentView
	IssuedAt     time.Time
}

// PaymentTx reads the payment ledger and the missed-attendance provenance behind payslips.
type PaymentTx interface {
	// PayslipPayments lists the ledger entries tied to a payslip: its own REGULAR_RUN record and the
	// OFF_CYCLE_RETRO payouts of adjustments that recover its month.
	PayslipPayments(ctx context.Context, itemID uuid.UUID) ([]PaymentView, error)
	// PayslipRetro lists the adjustments included in a payslip, or settled later for its month, with their dates.
	PayslipRetro(ctx context.Context, itemID uuid.UUID) ([]RetroBreakdown, error)
	// EmployeePayments lists an employee's ledger entries, newest first.
	EmployeePayments(ctx context.Context, emp uuid.UUID) ([]PaymentView, error)
	// RetroBreakdownOf returns one adjustment with its dates and payment; emp, when set, restricts it to that employee.
	RetroBreakdownOf(ctx context.Context, id uuid.UUID, emp *uuid.UUID) (RetroBreakdown, uuid.UUID, error)
}

func disbursementOf(ctx context.Context, tx Tx, itemID uuid.UUID) ([]PaymentView, []RetroBreakdown, error) {
	pays, err := tx.PayslipPayments(ctx, itemID)
	if err != nil {
		return nil, nil, err
	}
	retro, err := tx.PayslipRetro(ctx, itemID)
	if err != nil {
		return nil, nil, err
	}
	return pays, retro, nil
}

// PayslipDetail is the admin view of one payslip with its payments and missed-attendance provenance.
func (s *Service) withDisbursement(ctx context.Context, tx Tx, v *ItemView) (err error) {
	if v.ID == nil {
		return nil
	}
	v.Payments, v.RetroAdjustments, err = disbursementOf(ctx, tx, *v.ID)
	return err
}

// MyPayments is the employee's own payment history.
func (s *Service) MyPayments(ctx context.Context, a domain.Actor) (out []PaymentView, err error) {
	err = s.do(ctx, a, "payment history", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		eid, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		out, err = tx.EmployeePayments(ctx, eid)
		return err
	})
	return
}

// EmployeePayments is an employee's payment history for HR.
func (s *Service) EmployeePayments(ctx context.Context, a domain.Actor, emp uuid.UUID) (out []PaymentView, err error) {
	err = s.do(ctx, a, "payment history", func(ctx context.Context, tx Tx, _ uuid.UUID) (err error) {
		out, err = tx.EmployeePayments(ctx, emp)
		return err
	})
	return
}

// receipt builds the proof of an off-cycle payout. emp restricts it to one employee (self-service); anything
// that is not a paid off-cycle payout of that employee is not found.
func (s *Service) receipt(ctx context.Context, tx Tx, id uuid.UUID, emp *uuid.UUID) (RetroReceipt, error) {
	b, owner, err := tx.RetroBreakdownOf(ctx, id, emp)
	if err != nil {
		return RetroReceipt{}, err
	}
	if b.Status != RetroPaid || b.Payment == nil {
		return RetroReceipt{}, domain.ErrNoRows
	}
	if b.Settlement != "OFF_CYCLE_RETRO" {
		return RetroReceipt{}, domerr.Conflict("this missed salary was paid with a regular payslip; its payment details are on that payslip")
	}
	co, err := tx.Company(ctx)
	if err != nil {
		return RetroReceipt{}, err
	}
	v, err := tx.ListRetro(ctx, "", &id)
	if err != nil || len(v) == 0 {
		return RetroReceipt{}, domain.ErrNoRows
	}
	_ = owner
	return RetroReceipt{Company: co, EmployeeName: v[0].EmployeeName, EmpCode: v[0].EmpCode, Adjustment: b, Payment: *b.Payment, IssuedAt: s.now()}, nil
}

func receiptName(r RetroReceipt) string {
	return fmt.Sprintf("missed-salary-receipt-%s-%d-%02d.pdf", r.EmpCode, r.Adjustment.SourceYear, r.Adjustment.SourceMonth)
}

// MyRetroReceiptPDF renders the receipt of the caller's own off-cycle missed-salary payout.
func (s *Service) MyRetroReceiptPDF(ctx context.Context, a domain.Actor, id uuid.UUID) (pdf []byte, name string, err error) {
	err = s.do(ctx, a, "retro receipt", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		eid, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		r, err := s.receipt(ctx, tx, id, &eid)
		if err != nil {
			return err
		}
		name = receiptName(r)
		pdf, err = s.Render.RetroReceipt(r)
		return err
	})
	return
}

// RetroReceiptPDF renders the receipt of an off-cycle payout for HR.
func (s *Service) RetroReceiptPDF(ctx context.Context, a domain.Actor, id uuid.UUID) (pdf []byte, name string, err error) {
	err = s.do(ctx, a, "retro receipt", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		r, err := s.receipt(ctx, tx, id, nil)
		if err != nil {
			return err
		}
		name = receiptName(r)
		pdf, err = s.Render.RetroReceipt(r)
		return err
	})
	return
}

// refreshPayslipPDF redraws one stored payslip so it carries the payments and missed-attendance detail
// that exist now. Payslips with neither are never redrawn, and nothing happens before a payslip has a PDF.
func (s *Service) refreshPayslipPDF(ctx context.Context, tx Tx, cid, runID, emp uuid.UUID) error {
	if s.Store == nil || s.Render == nil {
		return nil
	}
	it, month, year, key, err := tx.PayslipSource(ctx, runID, emp)
	if err != nil {
		return err
	}
	if key == "" {
		return nil
	}
	co, err := tx.Company(ctx)
	if err != nil {
		return err
	}
	d, err := s.payslipData(ctx, tx, co, it, month, year)
	if err != nil {
		return err
	}
	if d.Disbursement == nil {
		return nil
	}
	pdf, err := s.Render.Payslip(d)
	if err != nil {
		return fmt.Errorf("payslip %s: %w", it.Code, err)
	}
	return s.Store.Put(ctx, key, bytesReader(pdf), int64(len(pdf)), "application/pdf")
}

// disbursementFor is nil for a payslip with no payments and no missed-attendance adjustments.
func disbursementFor(ctx context.Context, tx Tx, itemID uuid.UUID) (*Disbursement, error) {
	pays, retro, err := disbursementOf(ctx, tx, itemID)
	if err != nil || (len(pays) == 0 && len(retro) == 0) {
		return nil, err
	}
	return &Disbursement{Payments: pays, Retro: retro}, nil
}

// payslipData assembles what the PDF of one stored payslip needs.
func (s *Service) payslipData(ctx context.Context, tx Tx, co CompanyInfo, it LockItem, month, year int) (PayslipData, error) {
	d := PayslipData{Company: co, Month: month, Year: year, PaidDays: it.PaidDays, LOPDays: it.LOPDays, OTMinutes: it.OT, BasisDays: it.Basis, Gross: it.Gross, Deductions: it.Deduct, Net: it.Net}
	var snap map[string]any
	_ = json.Unmarshal(it.Snapshot, &snap)
	d.fromSnapshot(snap)
	var err error
	if d.Lines, err = tx.ItemLines(ctx, it.ID); err != nil {
		return d, err
	}
	d.Disbursement, err = disbursementFor(ctx, tx, it.ID)
	return d, err
}

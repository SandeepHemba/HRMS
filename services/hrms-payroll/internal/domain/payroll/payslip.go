package payroll

import (
	"bytes"
	"context"
	"fmt"
	"io"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// CompanyInfo is the letterhead of generated documents.
type CompanyInfo struct{ Name, GSTIN, Address, City string }

// PayslipData is everything the PDF needs, taken from the run snapshot so a payslip
// never changes after the run is locked.
type PayslipData struct {
	Company                            CompanyInfo
	Month, Year                        int
	EmployeeName, EmpCode, Designation string
	Department, DOJ, PAN, UAN, ESIC    string
	BankName, BankLast4, IFSC, Regime  string
	PaidDays, LOPDays                  float64
	OTMinutes, BasisDays               int
	Gross, Deductions, Net             int64
	YTDGross, YTDTDS                   int64
	Lines                              []LineView
	Segments                           []PaySegment // set when the salary was revised part-way through the month
	// Disbursement is set only when payments were recorded or missed attendance is part of this payslip;
	// a payslip without either is drawn exactly as before.
	Disbursement *Disbursement
}

func (d *PayslipData) fromSnapshot(s map[string]any) {
	str := func(k string) string { v, _ := s[k].(string); return v }
	num := func(k string) int64 { v, _ := s[k].(float64); return int64(v) }
	d.EmployeeName, d.EmpCode, d.Designation, d.Department = str("employee_name"), str("emp_code"), str("designation"), str("department")
	d.DOJ, d.PAN, d.UAN, d.ESIC = str("doj"), str("pan"), str("uan"), str("esic_no")
	d.BankName, d.BankLast4, d.IFSC, d.Regime = str("bank_name"), str("bank_last4"), str("ifsc"), str("regime")
	d.YTDGross, d.YTDTDS = num("ytd_gross_paise"), num("ytd_tds_paise")
	d.Segments = snapSegments(s)
}

// Renderer draws the documents the payroll service stores: payslips and annual statements
// as PDF. Implementations hold the layout; the domain only supplies the data.
type Renderer interface {
	Payslip(d PayslipData) ([]byte, error)
	RetroReceipt(r RetroReceipt) ([]byte, error)
	AnnualStatement(a AnnualStatement) ([]byte, error)
}

func bytesReader(b []byte) io.Reader { return bytes.NewReader(b) }

func payslipKey(cid uuid.UUID, year, month int, code string) string {
	return fmt.Sprintf("%s/payslips/%d/%02d/%s.pdf", cid, year, month, code)
}

// PayslipTx is the persistence behind employee self-service payslips.
type PayslipTx interface {
	EmployeeByUser(ctx context.Context, userID uuid.UUID) (uuid.UUID, error)
	MyPayslips(ctx context.Context, emp uuid.UUID) ([]PayslipSummary, error)
	MyPayslip(ctx context.Context, itemID, emp uuid.UUID) (PayslipSummary, error)
	// PayslipFile returns the stored PDF key of a payslip of the employee, with the employee
	// code and pay period; domain.ErrNoRows when there is none.
	PayslipFile(ctx context.Context, itemID, emp uuid.UUID) (key, code string, month, year int, err error)
	// PayslipSource returns one payslip of a run as it is rendered: the item, its period and the stored PDF key ("" before lock).
	PayslipSource(ctx context.Context, runID, emp uuid.UUID) (LockItem, int, int, string, error)
}

func (s *Service) MyPayslips(ctx context.Context, a domain.Actor) (out []PayslipSummary, err error) {
	err = s.do(ctx, a, "payslip", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		eid, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		out, err = tx.MyPayslips(ctx, eid)
		return err
	})
	return
}

func (s *Service) MyPayslip(ctx context.Context, a domain.Actor, itemID uuid.UUID) (out PayslipSummary, err error) {
	err = s.do(ctx, a, "payslip", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		eid, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		if out, err = tx.MyPayslip(ctx, itemID, eid); err != nil {
			return err
		}
		if out.Lines, err = tx.ItemLines(ctx, itemID); err != nil {
			return err
		}
		out.Payments, out.RetroAdjustments, err = disbursementOf(ctx, tx, itemID)
		return err
	})
	return
}

func (s *Service) MyPayslipPDF(ctx context.Context, a domain.Actor, itemID uuid.UUID) (out PresignedFile, err error) {
	if s.Store == nil {
		return out, domerr.Unavailable("object storage is not configured", nil)
	}
	var key, code string
	var m, y int
	err = s.do(ctx, a, "payslip", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		eid, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		key, code, m, y, err = tx.PayslipFile(ctx, itemID, eid)
		return err
	})
	if err != nil {
		return
	}
	name := fmt.Sprintf("payslip-%s-%d-%02d.pdf", code, y, m)
	out.URL, out.ExpiresAt, err = s.Store.PresignGet(ctx, key, name)
	out.Filename = name
	if err != nil {
		err = domerr.Internal(err)
	}
	return
}

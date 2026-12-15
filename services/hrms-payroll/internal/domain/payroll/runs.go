package payroll

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/events"
)

// RunTx is the persistence behind the payroll run state machine DRAFT -> PROCESSED ->
// LOCKED -> PAID. Everything a run touches (items, reservations against loans, recoveries
// and arrears, audit and outbox rows) is written in the caller's single transaction so a
// run commits or rolls back as a whole.
type RunTx interface {
	// OtherOpenRuns counts DRAFT/PROCESSED runs of other periods.
	OtherOpenRuns(ctx context.Context, month, year int) (int, error)
	// RunForPeriodUpdate locks the run of a period; nil when there is none.
	RunForPeriodUpdate(ctx context.Context, month, year int) (*RunKey, error)
	// ReleaseReservations frees everything a (re)generated run had reserved: pending
	// arrears, uniform recoveries, loan instalments and program-advance recoveries.
	ReleaseReservations(ctx context.Context, runID uuid.UUID) error
	// InsertDraftRun creates the run row so reservations can reference it.
	InsertDraftRun(ctx context.Context, id uuid.UUID, month, year int) error
	ClearItems(ctx context.Context, runID uuid.UUID) error
	SetRunTotals(ctx context.Context, runID uuid.UUID, start, end time.Time, employees int, gross, deduct, net int64, settings []SettingsView) error
	SaveItem(ctx context.Context, runID uuid.UUID, it CalcItem) error

	Run(ctx context.Context, id uuid.UUID) (RunView, error)
	RunForUpdate(ctx context.Context, id uuid.UUID) (RunView, error)
	RunPeriod(ctx context.Context, id uuid.UUID) (status string, month, year int, err error)
	Runs(ctx context.Context) ([]RunView, error)
	RunItems(ctx context.Context, runID uuid.UUID) ([]ItemView, error)
	ItemLines(ctx context.Context, itemID uuid.UUID) ([]LineView, error)
	// MarkProcessed moves a DRAFT run to PROCESSED; domain.ErrNoRows when it is no longer a DRAFT.
	MarkProcessed(ctx context.Context, id, by uuid.UUID) (RunView, error)
	Company(ctx context.Context) (CompanyInfo, error)
	LockItems(ctx context.Context, runID uuid.UUID) ([]LockItem, error)
	FinalizeItem(ctx context.Context, itemID uuid.UUID, key string) error
	// SettleReservations converts the run's reservations into recoveries: uniform recoveries,
	// loan balances and instalments (a loan with nothing left closes), program-advance
	// recoveries and arrears become deducted/applied.
	SettleReservations(ctx context.Context, runID uuid.UUID) error
	// InsertCarriedRecovery queues an over-payment the run could not recover as a pending arrear.
	InsertCarriedRecovery(ctx context.Context, emp uuid.UUID, month, year int, reason string, paise int64, by uuid.UUID) error
	MarkLocked(ctx context.Context, id, by uuid.UUID) (RunView, error)
	MarkPaid(ctx context.Context, id uuid.UUID) (RunView, error)

	// Arrears lists payroll arrears, newest first, optionally of one status.
	Arrears(ctx context.Context, status string) ([]ArrearView, error)

	// Publish enqueues an event in the transactional outbox.
	Publish(ctx context.Context, companyID uuid.UUID, subject string, payload any) error
}

func (c *Computed) detail(withLines bool) RunDetail {
	d := RunDetail{CutoffStart: c.Start.Format("2006-01-02"), CutoffEnd: c.End.Format("2006-01-02"), Items: []ItemView{}, Skipped: c.Skipped}
	if d.Skipped == nil {
		d.Skipped = []Skipped{}
	}
	for _, it := range c.Items {
		v := ItemView{EmployeeID: it.Emp.ID, EmpCode: it.Emp.Code, EmployeeName: it.Emp.Name, ProjectID: it.Emp.ProjectID, ProjectCode: it.Emp.ProjectCode, PaidDays: it.PaidDays, LOPDays: it.LOPDays, OTMinutes: it.OTMinutes, BasisDays: it.Basis,
			Gross: it.Gross, Deductions: it.Deduct, Net: it.Net, TDS: it.TDS, EmployerCost: it.EmployerCost, ArrearsNet: it.ArrearsNet, Status: "CALCULATED", PayoutStatus: PayoutPayable, Warnings: it.Warnings, Segments: it.Segments}
		if v.Warnings == nil {
			v.Warnings = []string{}
		}
		if withLines {
			for _, l := range it.Lines {
				v.Lines = append(v.Lines, LineView{Code: l.Code, Name: l.Name, Type: l.Type, AmountPaise: l.Amount, Note: l.Note})
			}
		}
		d.Items = append(d.Items, v)
		d.Totals.Employees++
		d.Totals.Gross += it.Gross
		d.Totals.Deductions += it.Deduct
		d.Totals.Net += it.Net
		d.Totals.TDS += it.TDS
		d.Totals.Employer += it.EmployerCost
	}
	return d
}

func checkPeriod(in RunInput, now time.Time) error {
	cur := now.Year()*12 + int(now.Month())
	if in.Year*12+in.Month > cur {
		return domerr.Validation(map[string]string{"month": "payroll cannot be run for a future month"})
	}
	return nil
}

func mapNoEmployees(err error) error {
	if errors.Is(err, errNoEmployees) {
		return domerr.Validation(map[string]string{"month": "no employees were on the roll in this pay period"})
	}
	return err
}

// PreviewRun is a dry run: it calculates everything and persists nothing.
func (s *Service) PreviewRun(ctx context.Context, a domain.Actor, in RunInput, lines bool) (out RunDetail, err error) {
	if err = checkPeriod(in, s.now()); err != nil {
		return
	}
	err = s.do(ctx, a, "payroll run", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		c, err := s.compute(ctx, tx, in.Month, in.Year, nil)
		if err != nil {
			return mapNoEmployees(err)
		}
		out = c.detail(lines)
		return nil
	})
	return
}

// CreateRun calculates the period and saves it as a DRAFT. Re-posting the same month
// regenerates a DRAFT; a processed or locked run is never touched.
func (s *Service) CreateRun(ctx context.Context, a domain.Actor, in RunInput) (out RunDetail, err error) {
	if err = checkPeriod(in, s.now()); err != nil {
		return
	}
	err = s.do(ctx, a, "payroll run", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		others, err := tx.OtherOpenRuns(ctx, in.Month, in.Year)
		if err != nil {
			return err
		}
		if others > 0 {
			return domerr.Conflict("another payroll run is still open; lock it before starting a new period")
		}
		var rid uuid.UUID
		existing := false
		cur, err := tx.RunForPeriodUpdate(ctx, in.Month, in.Year)
		if err != nil {
			return err
		}
		if cur != nil {
			existing, rid = true, cur.ID
			if cur.Status != "DRAFT" {
				return domerr.Conflict("the run for this month is already " + cur.Status)
			}
		} else {
			rid = uuid.New()
		}
		out, err = s.buildDraft(ctx, tx, cid, rid, in.Month, in.Year, existing)
		return err
	})
	return
}

// buildDraft (re)computes a DRAFT run inside the caller's transaction: it frees what the run had
// reserved, computes every payslip again and stores the result.
func (s *Service) buildDraft(ctx context.Context, tx Tx, cid, rid uuid.UUID, month, year int, existing bool) (out RunDetail, err error) {
	if err := tx.ReleaseReservations(ctx, rid); err != nil {
		return out, err
	}
	if !existing {
		// the run row must exist before arrears can reference it
		if err := tx.InsertDraftRun(ctx, rid, month, year); err != nil {
			return out, err
		}
	}
	c, err := s.compute(ctx, tx, month, year, &rid)
	if err != nil {
		return out, mapNoEmployees(err)
	}
	if err := tx.ClearItems(ctx, rid); err != nil {
		return out, err
	}
	det := c.detail(false)
	if err := tx.SetRunTotals(ctx, rid, c.Start, c.End, det.Totals.Employees, det.Totals.Gross, det.Totals.Deductions, det.Totals.Net, c.Settings); err != nil {
		return out, err
	}
	for _, it := range c.Items {
		if err := tx.SaveItem(ctx, rid, it); err != nil {
			return out, err
		}
	}
	if err := tx.ApplyHolds(ctx, rid); err != nil {
		return out, err
	}
	run, err := tx.Run(ctx, rid)
	if err != nil {
		return out, err
	}
	action := "PAYROLL_RUN_CREATED"
	if existing {
		action = "PAYROLL_RUN_REGENERATED"
	}
	if err := audit(ctx, tx, cid, action, "payroll_runs", rid.String(), nil, map[string]any{"month": month, "year": year, "employees": det.Totals.Employees,
		"gross_paise": det.Totals.Gross, "net_paise": det.Totals.Net, "skipped": len(c.Skipped)}, ""); err != nil {
		return out, err
	}
	det.Run = &run
	return det, nil
}

func (s *Service) ListRuns(ctx context.Context, a domain.Actor) (out []RunView, err error) {
	err = s.do(ctx, a, "payroll run", func(ctx context.Context, tx Tx, _ uuid.UUID) (err error) {
		out, err = tx.Runs(ctx)
		return
	})
	return
}

func loadItems(ctx context.Context, tx Tx, runID uuid.UUID, lines bool) ([]ItemView, error) {
	out, err := tx.RunItems(ctx, runID)
	if err != nil {
		return nil, err
	}
	if lines {
		for i := range out {
			if out[i].Lines, err = tx.ItemLines(ctx, *out[i].ID); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func (s *Service) GetRun(ctx context.Context, a domain.Actor, id uuid.UUID, lines bool) (out RunDetail, err error) {
	err = s.do(ctx, a, "payroll run", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		run, err := tx.Run(ctx, id)
		if err != nil {
			return err
		}
		items, err := loadItems(ctx, tx, id, lines)
		if err != nil {
			return err
		}
		out = RunDetail{Run: &run, CutoffStart: run.CutoffStart, CutoffEnd: run.CutoffEnd, Items: items, Skipped: []Skipped{}}
		if out.Overrides, err = tx.ManualLines(ctx, run.PayMonth, run.PayYear); err != nil {
			return err
		}
		for _, it := range items {
			out.Totals.Employees++
			out.Totals.Gross += it.Gross
			out.Totals.Deductions += it.Deductions
			out.Totals.Net += it.Net
			out.Totals.TDS += it.TDS
			out.Totals.Employer += it.EmployerCost
			if it.PayoutStatus == PayoutOnHold {
				out.Totals.Held++
				out.Totals.HeldNet += it.Net
			}
		}
		return nil
	})
	return
}

func (s *Service) GetItem(ctx context.Context, a domain.Actor, runID, itemID uuid.UUID) (out ItemView, err error) {
	err = s.do(ctx, a, "payroll item", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		items, err := loadItems(ctx, tx, runID, false)
		if err != nil {
			return err
		}
		for _, it := range items {
			if it.ID != nil && *it.ID == itemID {
				out = it
				if out.Lines, err = tx.ItemLines(ctx, itemID); err != nil {
					return err
				}
				return s.withDisbursement(ctx, tx, &out)
			}
		}
		return domain.ErrNoRows
	})
	return
}

// ProcessRun freezes the draft: it is recalculated one last time and attendance for its
// cut-off window is closed (later changes queue arrears for the next cycle).
func (s *Service) ProcessRun(ctx context.Context, a domain.Actor, id uuid.UUID) (out RunView, err error) {
	var in RunInput
	err = s.do(ctx, a, "payroll run", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		status, m, y, err := tx.RunPeriod(ctx, id)
		if err != nil {
			return err
		}
		in.Month, in.Year = m, y
		if status != "DRAFT" {
			return domerr.Conflict("only a DRAFT run can be processed (this one is " + status + ")")
		}
		return nil
	})
	if err != nil {
		return
	}
	if _, err = s.CreateRun(ctx, a, in); err != nil { // recalculate with the latest attendance
		return
	}
	err = s.do(ctx, a, "payroll run", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		prev, _ := tx.Run(ctx, id)
		out, err = tx.MarkProcessed(ctx, id, a.UserID)
		if errors.Is(err, domain.ErrNoRows) {
			return domerr.Conflict("this run was processed or changed by another request")
		}
		if err != nil {
			return err
		}
		if err := audit(ctx, tx, cid, "PAYROLL_RUN_PROCESSED", "payroll_runs", id.String(), prev, out, ""); err != nil {
			return err
		}
		// missed-attendance pay the run now carries
		inc, err := tx.RetroIncluded(ctx, id)
		if err != nil {
			return err
		}
		for _, r := range inc {
			rid := id
			if err := audit(ctx, tx, cid, "PAYROLL_RETRO_APPLIED", "payroll_retro_adjustments", r.ID.String(), nil,
				map[string]any{"run_id": id, "gross_paise": r.Gross, "statutory_paise": r.Statutory, "source": fmt.Sprintf("%d-%02d", r.SourceYear, r.SourceMonth)}, ""); err != nil {
				return err
			}
			if err := tx.Publish(ctx, cid, events.SubjectRetroApplied, events.RetroPayEvent{CompanyID: cid, AdjustmentID: r.ID, EmployeeID: r.Emp, SourceMonth: r.SourceMonth,
				SourceYear: r.SourceYear, GrossPaise: r.Gross, NetPaise: r.Net, RunID: &rid, Disbursement: "NEXT_RUN"}); err != nil {
				return err
			}
		}
		return nil
	})
	return
}

// LockRun finalises a processed run: arrears are marked applied, payslip PDFs are written
// to object storage and payslip notifications are queued.
func (s *Service) LockRun(ctx context.Context, a domain.Actor, id uuid.UUID) (out RunView, err error) {
	if s.Store == nil {
		return out, domerr.Unavailable("object storage is not configured", nil)
	}
	err = s.do(ctx, a, "payroll run", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		prev, err := tx.RunForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if prev.Status != "PROCESSED" {
			return domerr.Conflict("only a PROCESSED run can be locked (this one is " + prev.Status + ")")
		}
		co, err := tx.Company(ctx)
		if err != nil {
			return err
		}
		items, err := tx.LockItems(ctx, id)
		if err != nil {
			return err
		}
		type rec struct {
			LockItem
			snap map[string]any
			data PayslipData
		}
		recs := make([]rec, 0, len(items))
		for _, it := range items {
			r := rec{LockItem: it}
			d := PayslipData{Company: co, Month: prev.PayMonth, Year: prev.PayYear, PaidDays: it.PaidDays, LOPDays: it.LOPDays, OTMinutes: it.OT, BasisDays: it.Basis,
				Gross: it.Gross, Deductions: it.Deduct, Net: it.Net}
			_ = json.Unmarshal(it.Snapshot, &r.snap)
			d.fromSnapshot(r.snap)
			r.data = d
			recs = append(recs, r)
		}
		for _, r := range recs {
			if r.data.Lines, err = tx.ItemLines(ctx, r.ID); err != nil {
				return err
			}
			if r.data.Disbursement, err = disbursementFor(ctx, tx, r.ID); err != nil {
				return err
			}
			pdf, err := s.Render.Payslip(r.data)
			if err != nil {
				return fmt.Errorf("payslip %s: %w", r.Code, err)
			}
			key := payslipKey(cid, prev.PayYear, prev.PayMonth, r.Code)
			if err := s.Store.Put(ctx, key, bytesReader(pdf), int64(len(pdf)), "application/pdf"); err != nil {
				return err
			}
			if err := tx.FinalizeItem(ctx, r.ID, key); err != nil {
				return err
			}
			if email, _ := r.snap["email"].(string); email != "" {
				if err := tx.Publish(ctx, cid, events.SubjectPayslipReady, events.PayslipEvent{CompanyID: cid, EmployeeID: r.Emp, EmpCode: r.Code, EmployeeName: r.data.EmployeeName,
					Month: prev.PayMonth, Year: prev.PayYear, NetPaise: r.data.Net, CompanyName: co.Name, To: []string{email}}); err != nil {
					return err
				}
			}
		}
		if err := tx.SettleReservations(ctx, id); err != nil {
			return err
		}
		for _, r := range recs {
			if n := snapNum(r.snap, "unrecovered_paise"); n > 0 {
				reason := fmt.Sprintf("Over-payment not recovered in %d-%02d", prev.PayYear, prev.PayMonth)
				if err := tx.InsertCarriedRecovery(ctx, r.Emp, prev.PayMonth, prev.PayYear, reason, n, a.UserID); err != nil {
					return err
				}
			}
		}
		if out, err = tx.MarkLocked(ctx, id, a.UserID); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "PAYROLL_RUN_LOCKED", "payroll_runs", id.String(), prev, map[string]any{"status": "LOCKED", "payslips": len(recs), "total_net_paise": out.TotalNet}, "")
	})
	return
}

// MarkPaid marks a LOCKED run paid with the default payment detail (see MarkPaidWith).
func (s *Service) MarkPaid(ctx context.Context, a domain.Actor, id uuid.UUID) (RunView, error) {
	return s.MarkPaidWith(ctx, a, id, PaidInput{})
}

// MarkPaidWith marks a LOCKED run paid. Every payslip with a positive net gets a permanent REGULAR_RUN payment
// record (mode, reference and date default to a bank transfer, "PAYROLL-<year>-<month>" and today), and the
// missed-attendance adjustments the run included become PAID.
func (s *Service) MarkPaidWith(ctx context.Context, a domain.Actor, id uuid.UUID, in PaidInput) (out RunView, err error) {
	err = s.do(ctx, a, "payroll run", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		prev, err := tx.RunForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if prev.Status != "LOCKED" {
			return domerr.Conflict("only a LOCKED run can be marked paid (this one is " + prev.Status + ")")
		}
		if out, err = tx.MarkPaid(ctx, id); err != nil {
			return err
		}
		if err := audit(ctx, tx, cid, "PAYROLL_RUN_PAID", "payroll_runs", id.String(), prev, out, ""); err != nil {
			return err
		}
		return s.recordRunPaid(ctx, tx, cid, a, out, in)
	})
	return
}

func (s *Service) ListArrears(ctx context.Context, a domain.Actor, status string) (out []ArrearView, err error) {
	err = s.do(ctx, a, "arrears", func(ctx context.Context, tx Tx, _ uuid.UUID) (err error) {
		out, err = tx.Arrears(ctx, status)
		return
	})
	return
}

// CurrentFY is the financial year of the service clock, e.g. "2026-27".
func (s *Service) CurrentFY() string {
	now := s.now()
	fy, _ := FinancialYear(now.Year(), int(now.Month()))
	return fy
}

// AnnualPDF renders an annual statement with the configured renderer.
func (s *Service) AnnualPDF(a AnnualStatement) ([]byte, error) { return s.Render.AnnualStatement(a) }

package payroll

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/events"
	"github.com/SandeepHemba/HRMS/shared/timeutil"
)

// How a missed-salary adjustment is paid:
//   - Mode A: PENDING -> QUEUED_NEXT_RUN; the next regular run that is created or regenerated pays it as an
//     itemised "Missed Attendance Pay (MMM YYYY)" line, and it becomes PAID when that run is marked PAID.
//   - Mode B: PENDING -> PAID immediately, off-cycle, with a permanent payment record.
// The price is fixed when it is queued; queued and paid adjustments are never re-priced.

// PaymentModes are the modes a payment record accepts.
var PaymentModes = map[string]bool{"BANK_TRANSFER": true, "NEFT": true, "RTGS": true, "IMPS": true, "UPI": true, "CHEQUE": true, "CASH": true, "OTHER": true}

const maxRetroBatch = 200

// OffCycleInput is the payment detail of an off-cycle payout.
type OffCycleInput struct {
	PaymentMode      string `json:"payment_mode"`
	PaymentReference string `json:"payment_reference"`
	PaidOn           string `json:"paid_on"` // YYYY-MM-DD
	Note             string `json:"note"`
}

// RetroIDs selects adjustments for a bulk action.
type RetroIDs struct {
	IDs []uuid.UUID `json:"ids"`
}

// OffCycleBatchInput pays several adjustments in one transaction under one batch reference.
type OffCycleBatchInput struct {
	RetroIDs
	OffCycleInput
}

// PaidInput is the optional payment detail of marking a run paid; every field defaults.
type PaidInput struct {
	PaymentMode      string `json:"payment_mode"`
	PaymentReference string `json:"payment_reference"`
	PaidOn           string `json:"paid_on"`
	Note             string `json:"note"`
}

func (s *Service) validatePayment(mode, ref, paidOn, note string) (time.Time, error) {
	bad := map[string]string{}
	if !PaymentModes[mode] {
		bad["payment_mode"] = "one of BANK_TRANSFER, NEFT, RTGS, IMPS, UPI, CHEQUE, CASH, OTHER"
	}
	if n := len(strings.TrimSpace(ref)); n < 1 || len(ref) > 100 {
		bad["payment_reference"] = "enter the UTR or payment reference (1-100 characters)"
	}
	if len(note) > 500 {
		bad["note"] = "at most 500 characters"
	}
	var d time.Time
	if paidOn == "" {
		bad["paid_on"] = "the payment date is required (YYYY-MM-DD)"
	} else if t, err := time.Parse("2006-01-02", paidOn); err != nil {
		bad["paid_on"] = "use the format YYYY-MM-DD"
	} else if t.After(timeutil.Today(s.now())) {
		bad["paid_on"] = "the payment date cannot be in the future"
	} else {
		d = t
	}
	if len(bad) > 0 {
		return d, domerr.Validation(bad)
	}
	return d, nil
}

func uniqueIDs(ids []uuid.UUID) ([]uuid.UUID, error) {
	if len(ids) == 0 {
		return nil, domerr.Validation(map[string]string{"ids": "select at least one adjustment"})
	}
	if len(ids) > maxRetroBatch {
		return nil, domerr.Validation(map[string]string{"ids": fmt.Sprintf("at most %d at a time", maxRetroBatch)})
	}
	seen := map[uuid.UUID]bool{}
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}

func settledMessage(status string) string {
	switch status {
	case RetroQueued:
		return "it is already queued for the next payroll run"
	case RetroPaid:
		return "it has already been paid"
	case RetroVoid:
		return "its attendance edits net to zero, so there is nothing to pay"
	case RetroCancel:
		return "it was cancelled"
	}
	return "it is " + status
}

// freshForPayment re-prices a PENDING adjustment (so a stale price is never paid) and returns it ready to disburse.
func (s *Service) freshForPayment(ctx context.Context, tx Tx, cid, id uuid.UUID, byNextRun bool) (RetroRecord, error) {
	rec, err := tx.RetroForUpdate(ctx, id)
	if err != nil {
		return rec, err
	}
	if rec.Status != RetroPending {
		return rec, domerr.Conflict(settledMessage(rec.Status))
	}
	if err := notSettling(ctx, tx, rec.EmployeeID, byNextRun); err != nil {
		return rec, err
	}
	if _, err := s.priceRetro(ctx, tx, cid, id, true); err != nil {
		return rec, err
	}
	if rec, err = tx.RetroForUpdate(ctx, id); err != nil {
		return rec, err
	}
	switch {
	case rec.Status == RetroVoid:
		return rec, domerr.Conflict(settledMessage(RetroVoid))
	case rec.Gross == nil || rec.Net == nil:
		return rec, domerr.Conflict("this adjustment could not be priced; see its pricing detail")
	}
	return rec, nil
}

func retroEvent(cid uuid.UUID, r RetroRecord, run *uuid.UUID, disb, ref string) events.RetroPayEvent {
	ev := events.RetroPayEvent{CompanyID: cid, AdjustmentID: r.ID, EmployeeID: r.EmployeeID, SourceMonth: r.SourceMonth, SourceYear: r.SourceYear, RunID: run, Disbursement: disb, PaymentRef: ref}
	if r.Gross != nil {
		ev.GrossPaise = *r.Gross
	}
	if r.Net != nil {
		ev.NetPaise = *r.Net
	}
	return ev
}

// QueueRetro queues PENDING adjustments for the next regular run. Each is freshly priced first; one that cannot be
// queued fails the whole request and nothing changes.
func (s *Service) QueueRetro(ctx context.Context, a domain.Actor, in RetroIDs) (out []RetroView, err error) {
	ids, err := uniqueIDs(in.IDs)
	if err != nil {
		return nil, err
	}
	err = s.do(ctx, a, "retro adjustment", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		for _, id := range ids {
			rec, err := s.freshForPayment(ctx, tx, cid, id, true)
			if err != nil {
				return wrapID(err, id)
			}
			ok, err := tx.SetRetroQueued(ctx, id, a.UserID)
			if err != nil {
				return err
			}
			if !ok {
				return wrapID(domerr.Conflict("it is no longer pending"), id)
			}
			if err := audit(ctx, tx, cid, "PAYROLL_RETRO_QUEUED", "payroll_retro_adjustments", id.String(), map[string]any{"status": RetroPending},
				map[string]any{"status": RetroQueued, "gross_paise": *rec.Gross, "net_paise": *rec.Net}, ""); err != nil {
				return err
			}
			if err := tx.Publish(ctx, cid, events.SubjectRetroQueued, retroEvent(cid, rec, nil, "NEXT_RUN", "")); err != nil {
				return err
			}
			v, err := tx.ListRetro(ctx, "", &id)
			if err != nil || len(v) == 0 {
				return domain.ErrNoRows
			}
			out = append(out, v[0])
		}
		return nil
	})
	return
}

func wrapID(err error, id uuid.UUID) error {
	if e, ok := domerr.As(err); ok && e.Kind == domerr.KindConflict {
		return domerr.Conflict("adjustment " + id.String() + ": " + e.Message)
	}
	return err
}

// UnqueueRetro takes an adjustment back out of the queue. A DRAFT run that had already picked it up is
// recalculated without it in the same transaction; a processed, locked or paid run keeps it.
func (s *Service) UnqueueRetro(ctx context.Context, a domain.Actor, id uuid.UUID) (out RetroView, err error) {
	err = s.do(ctx, a, "retro adjustment", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		rec, err := tx.RetroForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if rec.Status != RetroQueued {
			return domerr.Conflict("only a queued adjustment can be taken out of the queue (this one: " + rec.Status + ")")
		}
		holder, ok, err := tx.SetRetroUnqueued(ctx, id)
		if err != nil {
			return err
		}
		if !ok {
			return domerr.Conflict("a processed payroll run has already included this adjustment")
		}
		if holder != nil {
			if _, err := tx.RunForUpdate(ctx, *holder); err != nil {
				return err
			}
			_, month, year, err := tx.RunPeriod(ctx, *holder)
			if err != nil {
				return err
			}
			if _, err := s.buildDraft(ctx, tx, cid, *holder, month, year, true); err != nil {
				return err
			}
		}
		if err := audit(ctx, tx, cid, "PAYROLL_RETRO_UNQUEUED", "payroll_retro_adjustments", id.String(), map[string]any{"status": RetroQueued}, map[string]any{"status": RetroPending}, ""); err != nil {
			return err
		}
		v, err := tx.ListRetro(ctx, "", &id)
		if err != nil || len(v) == 0 {
			return domain.ErrNoRows
		}
		out = v[0]
		return nil
	})
	return
}

// DismissRetro cancels a PENDING adjustment that cannot be priced (for example the employee had no
// payslip in the source run), so it stops asking for attention. One that can be priced is refused.
func (s *Service) DismissRetro(ctx context.Context, a domain.Actor, id uuid.UUID, reason string) (out RetroView, err error) {
	reason = strings.TrimSpace(reason)
	if n := len([]rune(reason)); n < 3 || n > 500 {
		return out, domerr.Validation(map[string]string{"reason": "give a reason of 3 to 500 characters"})
	}
	err = s.do(ctx, a, "retro adjustment", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		rec, err := tx.RetroForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if rec.Status != RetroPending {
			return domerr.Conflict("only a pending adjustment can be dismissed (this one: " + rec.Status + ")")
		}
		p, err := s.retroPricing(ctx, tx, rec)
		if err != nil {
			return err
		}
		if p.Net != nil {
			return domerr.Conflict("this adjustment can be priced; queue it or pay it instead of dismissing it")
		}
		ok, err := tx.SetRetroDismissed(ctx, id, reason)
		if err != nil {
			return err
		}
		if !ok {
			return domerr.Conflict("the adjustment is no longer pending")
		}
		if err := audit(ctx, tx, cid, "PAYROLL_RETRO_DISMISSED", "payroll_retro_adjustments", id.String(), map[string]any{"status": RetroPending}, map[string]any{"status": RetroCancel}, reason); err != nil {
			return err
		}
		v, err := tx.ListRetro(ctx, "", &id)
		if err != nil || len(v) == 0 {
			return domain.ErrNoRows
		}
		out = v[0]
		return nil
	})
	return
}

// PayOffCycle pays PENDING adjustments immediately, outside any regular run, in one transaction. Each is freshly
// priced; only a positive amount can be paid out (a recovery must go through a regular run).
func (s *Service) PayOffCycle(ctx context.Context, a domain.Actor, in OffCycleBatchInput) (out []RetroView, err error) {
	ids, err := uniqueIDs(in.IDs)
	if err != nil {
		return nil, err
	}
	paidOn, err := s.validatePayment(in.PaymentMode, in.PaymentReference, in.PaidOn, in.Note)
	if err != nil {
		return nil, err
	}
	ref := strings.TrimSpace(in.PaymentReference)
	err = s.do(ctx, a, "retro payout", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		for _, id := range ids {
			rec, err := s.freshForPayment(ctx, tx, cid, id, false)
			if err != nil {
				return wrapID(err, id)
			}
			if *rec.Net <= 0 {
				return wrapID(domerr.Conflict("the amount to pay is not positive; a recovery is deducted through a regular payroll run"), id)
			}
			payID, err := tx.PayRetroOffCycle(ctx, RetroPayout{AdjustmentID: id, Employee: rec.EmployeeID, Amount: *rec.Net, Mode: in.PaymentMode, Reference: ref, Note: in.Note, PaidOn: paidOn, By: a.UserID})
			if err != nil {
				return err
			}
			if err := s.refreshPayslipPDF(ctx, tx, cid, rec.RunID, rec.EmployeeID); err != nil { // the source payslip now shows the payout
				return err
			}
			if err := audit(ctx, tx, cid, "PAYROLL_RETRO_PAID_OFF_CYCLE", "payroll_retro_adjustments", id.String(), map[string]any{"status": RetroPending},
				map[string]any{"status": RetroPaid, "payment_record_id": payID, "amount_paise": *rec.Net, "mode": in.PaymentMode, "reference": ref, "paid_on": in.PaidOn}, in.Note); err != nil {
				return err
			}
			if err := tx.Publish(ctx, cid, events.SubjectRetroPaid, retroEvent(cid, rec, nil, "OFF_CYCLE", ref)); err != nil {
				return err
			}
			v, err := tx.ListRetro(ctx, "", &id)
			if err != nil || len(v) == 0 {
				return domain.ErrNoRows
			}
			out = append(out, v[0])
		}
		return nil
	})
	return
}

// recordRunPaid is the part of marking a run PAID that concerns payments: the permanent REGULAR_RUN records and
// the missed-attendance adjustments the run included. It runs in MarkPaid's transaction.
func (s *Service) recordRunPaid(ctx context.Context, tx Tx, cid uuid.UUID, a domain.Actor, run RunView, in PaidInput) error {
	mode, ref, note := in.PaymentMode, in.PaymentReference, in.Note
	if mode == "" {
		mode = "BANK_TRANSFER"
	}
	if strings.TrimSpace(ref) == "" {
		ref = fmt.Sprintf("PAYROLL-%d-%02d", run.PayYear, run.PayMonth)
	}
	paidOn := in.PaidOn
	if paidOn == "" {
		paidOn = timeutil.Today(s.now()).Format("2006-01-02")
	}
	d, err := s.validatePayment(mode, ref, paidOn, note)
	if err != nil {
		return err
	}
	if _, err := tx.RecordRunPayments(ctx, run.ID, a.UserID, mode, strings.TrimSpace(ref), d, note); err != nil {
		return err
	}
	if err := tx.SettleHolds(ctx, run.ID); err != nil {
		return err
	}
	settled, err := tx.SettleRetroForRun(ctx, run.ID, a.UserID)
	if err != nil {
		return err
	}
	for _, r := range settled {
		// the stored payslip now shows what was paid, how and when
		if err := s.refreshPayslipPDF(ctx, tx, cid, run.ID, r.Emp); err != nil {
			return err
		}
		// and the payslip of the recovered month says which run settled it
		if err := s.refreshPayslipPDF(ctx, tx, cid, r.SourceRun, r.Emp); err != nil {
			return err
		}
		rid := run.ID
		if err := audit(ctx, tx, cid, "PAYROLL_RETRO_PAID_IN_RUN", "payroll_retro_adjustments", r.ID.String(), map[string]any{"status": RetroQueued},
			map[string]any{"status": RetroPaid, "run_id": run.ID, "gross_paise": r.Gross}, ""); err != nil {
			return err
		}
		if err := tx.Publish(ctx, cid, events.SubjectRetroPaid, events.RetroPayEvent{CompanyID: cid, AdjustmentID: r.ID, EmployeeID: r.Emp, SourceMonth: r.SourceMonth, SourceYear: r.SourceYear,
			GrossPaise: r.Gross, NetPaise: r.Net, RunID: &rid, Disbursement: "NEXT_RUN", PaymentRef: ref}); err != nil {
			return err
		}
	}
	return nil
}

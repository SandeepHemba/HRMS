package payroll

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// Payout status of one payslip.
const (
	PayoutPayable  = "PAYABLE"
	PayoutOnHold   = "ON_HOLD"
	PayoutReleased = "RELEASED"
)

// How a held salary is released once its run is paid.
const (
	ReleaseDirect  = "DIRECT"   // paid on its own, with a reference and date
	ReleaseNextRun = "NEXT_RUN" // added to the next payroll run as "Released Hold Salary"
)

// releasedHoldCode is the earning line of a carried-forward release. The money was already earned (and
// taxed) in the month it was held, so the line is outside TDS, PF, ESIC and PT.
const releasedHoldCode = "HOLD_REL"

// HoldRecord is the stored hold of one employee in one run.
type HoldRecord struct {
	Status string
	Reason string
	Paid   bool
}

// ReleasedHold is a held net salary that waits for a later run to pay it.
type ReleasedHold struct {
	ID          uuid.UUID
	Emp         uuid.UUID
	SourceMonth int
	SourceYear  int
	Net         int64
}

// HoldInput is the request to hold a salary.
type HoldInput struct {
	Reason string `json:"reason" binding:"required,max=300"`
}

// ReleaseInput is the request to release a held salary of a PAID run.
type ReleaseInput struct {
	Method           string `json:"method" binding:"required,oneof=DIRECT NEXT_RUN"`
	PaymentMode      string `json:"payment_mode" binding:"max=20"`
	PaymentReference string `json:"payment_reference" binding:"max=100"`
	PaidOn           string `json:"paid_on" binding:"max=10"`
	Note             string `json:"note" binding:"max=500"`
}

// HoldTx is the persistence behind held salaries.
type HoldTx interface {
	// Hold records (or re-words) the hold of an employee in a run and flags the payslip.
	Hold(ctx context.Context, run, emp, by uuid.UUID, reason string) error
	// Unhold removes a hold that was never released.
	Unhold(ctx context.Context, run, emp uuid.UUID) error
	// HoldOf returns the hold of an employee in a run; domain.ErrNoRows when there is none.
	HoldOf(ctx context.Context, run, emp uuid.UUID) (HoldRecord, error)
	// ApplyHolds flags the payslips of a regenerated run again.
	ApplyHolds(ctx context.Context, run uuid.UUID) error
	// Release marks a held salary released by the given method and flags the payslip.
	Release(ctx context.Context, run, emp, by uuid.UUID, method string) error
	// MarkHoldPaid records that a directly released salary has been paid.
	MarkHoldPaid(ctx context.Context, run, emp uuid.UUID) error
	// ReleasedHolds lists carried-forward releases from periods before month/year that no other run has taken.
	ReleasedHolds(ctx context.Context, month, year int) ([]ReleasedHold, error)
	ReserveHold(ctx context.Context, id, run uuid.UUID) error
	// SettleHolds marks the releases a run carried as paid, except where that employee's payslip is itself held.
	SettleHolds(ctx context.Context, run uuid.UUID) error
}

// holdTarget locks the run and finds the payslip the request is about.
func holdTarget(ctx context.Context, tx Tx, runID, itemID uuid.UUID) (run RunView, item ItemView, err error) {
	if run, err = tx.RunForUpdate(ctx, runID); err != nil {
		return
	}
	items, err := tx.RunItems(ctx, runID)
	if err != nil {
		return
	}
	for _, it := range items {
		if it.ID != nil && *it.ID == itemID {
			return run, it, nil
		}
	}
	return run, item, domain.ErrNoRows
}

// HoldSalary stops the payout of one payslip until it is released. Statutory figures do not change.
func (s *Service) HoldSalary(ctx context.Context, a domain.Actor, runID, itemID uuid.UUID, in HoldInput) error {
	reason := strings.TrimSpace(in.Reason)
	if len([]rune(reason)) < 3 {
		return domerr.Validation(map[string]string{"reason": "give the reason (at least 3 characters)"})
	}
	return s.do(ctx, a, "payslip", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		run, it, err := holdTarget(ctx, tx, runID, itemID)
		if err != nil {
			return err
		}
		if run.Status == "PAID" {
			return domerr.Conflict("this run is already paid; a salary can only be held before that")
		}
		if err := tx.Hold(ctx, runID, it.EmployeeID, a.UserID, reason); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "PAYROLL_SALARY_HELD", "payroll_items", itemID.String(), map[string]any{"payout_status": it.PayoutStatus},
			map[string]any{"payout_status": PayoutOnHold, "run_id": runID, "employee_id": it.EmployeeID, "net_paise": it.Net, "reason": reason}, "")
	})
}

// RemoveHold lets a held salary be paid with its run again. Only possible before the run is paid.
func (s *Service) RemoveHold(ctx context.Context, a domain.Actor, runID, itemID uuid.UUID) error {
	return s.do(ctx, a, "payslip", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		run, it, err := holdTarget(ctx, tx, runID, itemID)
		if err != nil {
			return err
		}
		if run.Status == "PAID" {
			return domerr.Conflict("this run is already paid; release the held salary instead")
		}
		if it.PayoutStatus != PayoutOnHold {
			return domerr.Conflict("this salary is not on hold")
		}
		if err := tx.Unhold(ctx, runID, it.EmployeeID); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "PAYROLL_SALARY_HOLD_REMOVED", "payroll_items", itemID.String(), map[string]any{"payout_status": PayoutOnHold, "reason": it.HoldReason},
			map[string]any{"payout_status": PayoutPayable}, "")
	})
}

// ReleaseSalary pays a salary that stayed on hold when its run was paid: either now, with a payment
// reference, or with the next payroll run.
func (s *Service) ReleaseSalary(ctx context.Context, a domain.Actor, runID, itemID uuid.UUID, in ReleaseInput) error {
	ref := strings.TrimSpace(in.PaymentReference)
	if in.Method == ReleaseDirect {
		missing := map[string]string{}
		if ref == "" {
			missing["payment_reference"] = "enter the payment reference / UTR"
		}
		if in.PaidOn == "" {
			missing["paid_on"] = "enter the date it was paid"
		}
		if len(missing) > 0 {
			return domerr.Validation(missing)
		}
	}
	return s.do(ctx, a, "payslip", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		run, it, err := holdTarget(ctx, tx, runID, itemID)
		if err != nil {
			return err
		}
		if run.Status != "PAID" {
			return domerr.Conflict("the run is not paid yet; remove the hold and the salary is paid with it")
		}
		if it.PayoutStatus != PayoutOnHold {
			return domerr.Conflict("this salary is not on hold")
		}
		if err := notSettling(ctx, tx, it.EmployeeID, in.Method != ReleaseDirect); err != nil {
			return err
		}
		if err := tx.Release(ctx, runID, it.EmployeeID, a.UserID, in.Method); err != nil {
			return err
		}
		if in.Method == ReleaseDirect {
			// records the payment of this payslip (the others have theirs) and settles what it carried
			if err := s.recordRunPaid(ctx, tx, cid, a, run, PaidInput{PaymentMode: in.PaymentMode, PaymentReference: ref, PaidOn: in.PaidOn, Note: in.Note}); err != nil {
				return err
			}
			if err := tx.MarkHoldPaid(ctx, runID, it.EmployeeID); err != nil {
				return err
			}
			if err := s.refreshPayslipPDF(ctx, tx, cid, runID, it.EmployeeID); err != nil {
				return err
			}
		} else if err := s.rebuildLaterDraft(ctx, tx, cid, run); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "PAYROLL_SALARY_RELEASED", "payroll_items", itemID.String(), map[string]any{"payout_status": PayoutOnHold},
			map[string]any{"payout_status": PayoutReleased, "method": in.Method, "run_id": runID, "employee_id": it.EmployeeID, "net_paise": it.Net, "payment_reference": ref}, "")
	})
}

// rebuildLaterDraft recalculates an open DRAFT of a later month so it picks a carried release up at once.
func (s *Service) rebuildLaterDraft(ctx context.Context, tx Tx, cid uuid.UUID, src RunView) error {
	runs, err := tx.Runs(ctx)
	if err != nil {
		return err
	}
	for _, r := range runs {
		if r.Status != "DRAFT" || r.PayYear*12+r.PayMonth <= src.PayYear*12+src.PayMonth {
			continue
		}
		if _, err := tx.RunForUpdate(ctx, r.ID); err != nil {
			return err
		}
		if _, err := s.buildDraft(ctx, tx, cid, r.ID, r.PayMonth, r.PayYear, true); err != nil {
			return err
		}
	}
	return nil
}

// releaseLabel names the carried line after the month the salary was held in.
func releaseLabel(h ReleasedHold) string {
	return "Released Hold Salary (" + time.Month(h.SourceMonth).String()[:3] + " " + strconv.Itoa(h.SourceYear) + ")"
}

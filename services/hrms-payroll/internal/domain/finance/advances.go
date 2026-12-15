package finance

import (
	"context"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/timeutil"
)

// AdvanceTx is the persistence the program-advance use cases need.
type AdvanceTx interface {
	InsertAdvance(ctx context.Context, emp uuid.UUID, program, purpose string, requested int64, status string) (uuid.UUID, error)
	Advance(ctx context.Context, id uuid.UUID) (AdvanceView, error)
	AdvanceForUpdate(ctx context.Context, id uuid.UUID) (AdvanceView, error)
	Advances(ctx context.Context, sc Scope, status string) ([]AdvanceView, error)
	SetAdvanceSupervisorReview(ctx context.Context, id uuid.UUID, next string, by uuid.UUID, notes string) error
	DisburseAdvance(ctx context.Context, id uuid.UUID, amount int64, date, paymentRef string, by uuid.UUID, notes string) error
	RejectAdvance(ctx context.Context, id uuid.UUID, by uuid.UUID, notes string) error
	QueueRecovery(ctx context.Context, emp uuid.UUID, sourceType string, source uuid.UUID, amount int64, note string) error
	SettleAdvanceRow(ctx context.Context, id uuid.UUID, mode string) error
	AdjustAdvance(ctx context.Context, id uuid.UUID, adjusted, balance int64, status string) error
	AdvanceStatusOf(ctx context.Context, id, emp uuid.UUID) (string, error)
}

func lockAdvance(ctx context.Context, tx Tx, id uuid.UUID) (AdvanceView, error) {
	v, err := tx.AdvanceForUpdate(ctx, id)
	if noRows(err) {
		return v, domerr.NotFound("program advance not found")
	}
	return v, err
}

func (s *Service) RequestAdvance(ctx context.Context, a domain.Actor, in AdvanceInput) (out AdvanceView, err error) {
	err = s.do(ctx, a, "program advance", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		emp, err := me(ctx, tx, a)
		if err != nil {
			return err
		}
		e, err := employee(ctx, tx, emp)
		if err != nil {
			return err
		}
		status := "PENDING_ADMIN"
		if e.Supervisor != nil {
			status = "PENDING_SUPERVISOR"
		}
		id, err := tx.InsertAdvance(ctx, emp, in.Program, in.Purpose, in.Requested, status)
		if err != nil {
			return err
		}
		if out, err = tx.Advance(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "PROGRAM_ADVANCE_REQUESTED", "program_advances", id.String(), nil, out, "")
	})
	return
}

func (s *Service) ListAdvances(ctx context.Context, a domain.Actor, mode, status string, project *uuid.UUID) (out []AdvanceView, err error) {
	out = []AdvanceView{}
	err = s.do(ctx, a, "program advance", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		sc, err := scopeOf(ctx, tx, a, mode)
		if err != nil {
			return err
		}
		sc.Project = project
		out, err = tx.Advances(ctx, sc, status)
		return err
	})
	return
}

func (s *Service) SupervisorReviewAdvance(ctx context.Context, a domain.Actor, id uuid.UUID, in ReviewIn) (out AdvanceView, err error) {
	err = s.do(ctx, a, "program advance", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		prev, err := lockAdvance(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, sup, err := canSee(ctx, tx, a, prev.EmployeeID); err != nil {
			return err
		} else if !sup {
			return domerr.NotFound("program advance not found")
		}
		if prev.Status != "PENDING_SUPERVISOR" {
			return domerr.Conflict("this request is not waiting for supervisor review")
		}
		if !in.Approve && in.Notes == "" {
			return domerr.Validation(map[string]string{"notes": "required when rejecting"})
		}
		next := "PENDING_ADMIN"
		if !in.Approve {
			next = "REJECTED"
		}
		if err := tx.SetAdvanceSupervisorReview(ctx, id, next, a.UserID, in.Notes); err != nil {
			return err
		}
		if out, err = tx.Advance(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "PROGRAM_ADVANCE_SUPERVISOR_REVIEWED", "program_advances", id.String(), prev, out, in.Notes)
	})
	return
}

// AdminDecideAdvance approves and records the disbursement in one step.
func (s *Service) AdminDecideAdvance(ctx context.Context, a domain.Actor, id uuid.UUID, in AdvanceDecision) (out AdvanceView, err error) {
	err = s.do(ctx, a, "program advance", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		prev, err := lockAdvance(ctx, tx, id)
		if err != nil {
			return err
		}
		if prev.Status != "PENDING_ADMIN" && !(prev.Status == "PENDING_SUPERVISOR" && !in.Approve) {
			return domerr.Conflict("this request is not waiting for admin review")
		}
		if !in.Approve && in.Notes == "" {
			return domerr.Validation(map[string]string{"notes": "required when rejecting"})
		}
		amt := prev.Requested
		if in.Approved != nil {
			amt = *in.Approved
		}
		if in.Approve && amt > prev.Requested {
			return domerr.Validation(map[string]string{"approved_paise": "cannot exceed the amount requested"})
		}
		if in.Approve {
			err = tx.DisburseAdvance(ctx, id, amt, timeutil.Today(s.now()).Format("2006-01-02"), in.PaymentRef, a.UserID, in.Notes)
		} else {
			err = tx.RejectAdvance(ctx, id, a.UserID, in.Notes)
		}
		if err != nil {
			return err
		}
		if out, err = tx.Advance(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "PROGRAM_ADVANCE_ADMIN_DECIDED", "program_advances", id.String(), prev, out, in.Notes)
	})
	return
}

// SettleAdvance closes an advance. Whatever is unspent is either returned in cash (REFUND) or
// queued as a recovery that payroll deducts under ADVANCE_DED (PAYROLL).
func (s *Service) SettleAdvance(ctx context.Context, a domain.Actor, id uuid.UUID, in SettleInput) (out AdvanceView, err error) {
	err = s.do(ctx, a, "program advance", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		prev, err := lockAdvance(ctx, tx, id)
		if err != nil {
			return err
		}
		if prev.Status != "DISBURSED" && prev.Status != "PARTIALLY_ADJUSTED" {
			return domerr.Conflict("only a disbursed advance can be settled")
		}
		if prev.Balance > 0 && in.Mode == "PAYROLL" {
			if err := tx.QueueRecovery(ctx, prev.EmployeeID, "PROGRAM_ADVANCE", id, prev.Balance, in.Note); err != nil {
				return err
			}
		}
		if err := tx.SettleAdvanceRow(ctx, id, in.Mode); err != nil {
			return err
		}
		if out, err = tx.Advance(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "PROGRAM_ADVANCE_SETTLED", "program_advances", id.String(), prev, map[string]any{"mode": in.Mode, "unspent_paise": prev.Balance}, in.Note)
	})
	return
}

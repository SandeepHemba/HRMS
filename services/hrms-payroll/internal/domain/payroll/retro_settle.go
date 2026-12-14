package payroll

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/events"
)

// Settlement choices offered when attendance is changed in a month whose payroll is already processed.
const (
	SettleNextRun  = "NEXT_RUN"
	SettleOffCycle = "OFF_CYCLE"
)

// Outcomes of settling one edited day.
const (
	OutcomeQueued      = "QUEUED"          // goes into the next regular run
	OutcomeOffCycle    = "OFF_CYCLE"       // waits under Retroactive Adjustments for an off-cycle payout
	OutcomeRecovery    = "RECOVERY_QUEUED" // pay went down: it can only be recovered through a run
	OutcomeNoChange    = "NO_PAY_CHANGE"
	OutcomeUnpriceable = "NEEDS_REVIEW"
)

const (
	roleAdmin      = "COMPANY_ADMIN"
	roleSupervisor = "SUPERVISOR"
)

// SettleTx is the persistence behind the closed-month prompt.
type SettleTx interface {
	// ClosedPeriod returns the processed, locked or paid run whose window holds the date.
	ClosedPeriod(ctx context.Context, date time.Time) (ClosedPeriod, bool, error)
	// EmployeeRef resolves an employee by id or, when id is nil, by employee code.
	EmployeeRef(ctx context.Context, id *uuid.UUID, code string) (uuid.UUID, error)
	// Supervises reports whether the user's own employee record is the supervisor of the employee.
	Supervises(ctx context.Context, userID, employeeID uuid.UUID) (bool, error)
	// RetroOfDate returns the adjustment that holds the date: the open one first, else a queued one.
	RetroOfDate(ctx context.Context, employeeID uuid.UUID, date time.Time) (id uuid.UUID, status string, found bool, err error)
	// SetRetroOffCycle marks a PENDING adjustment for off-cycle payout.
	SetRetroOffCycle(ctx context.Context, id uuid.UUID) (bool, error)
}

// ClosedPeriod is a payroll month that can no longer be recalculated.
type ClosedPeriod struct {
	Month  int    `json:"month"`
	Year   int    `json:"year"`
	Status string `json:"status"`
}

// PeriodView tells the attendance screens whether a date needs the closed-month prompt.
type PeriodView struct {
	Closed bool `json:"closed"`
	*ClosedPeriod
}

// SettleItem names one edited day.
type SettleItem struct {
	EmployeeID *uuid.UUID `json:"employee_id"`
	EmpCode    string     `json:"emp_code"`
	Date       string     `json:"date" binding:"required"`
}

// SettleInput is the choice made in the prompt.
type SettleInput struct {
	Choice string       `json:"choice" binding:"required"`
	Items  []SettleItem `json:"items" binding:"required,min=1,max=1000,dive"`
}

// SettleResult is what happened to one day. No amounts: supervisors use this too.
type SettleResult struct {
	EmployeeID uuid.UUID `json:"employee_id"`
	Date       string    `json:"date"`
	Outcome    string    `json:"outcome"`
}

func mayEditAttendance(a domain.Actor) error {
	if a.Role != roleAdmin && a.Role != roleSupervisor {
		return domerr.Forbidden("only a supervisor or company admin settles attendance corrections")
	}
	return nil
}

// Period reports whether payroll for a date is closed.
func (s *Service) Period(ctx context.Context, a domain.Actor, date string) (out PeriodView, err error) {
	if err = mayEditAttendance(a); err != nil {
		return
	}
	d, err := parseDate("date", date)
	if err != nil {
		return
	}
	err = s.do(ctx, a, "payroll period", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		p, ok, err := tx.ClosedPeriod(ctx, d)
		if ok {
			out = PeriodView{Closed: true, ClosedPeriod: &p}
		}
		return err
	})
	return
}

// SettleRetro applies the chosen settlement to the adjustments that attendance edits in closed months
// created. A supervisor may only settle the days of direct reports.
func (s *Service) SettleRetro(ctx context.Context, a domain.Actor, in SettleInput) (out []SettleResult, err error) {
	if err = mayEditAttendance(a); err != nil {
		return nil, err
	}
	choice := strings.ToUpper(in.Choice)
	if choice != SettleNextRun && choice != SettleOffCycle {
		return nil, domerr.Validation(map[string]string{"choice": "NEXT_RUN or OFF_CYCLE"})
	}
	err = s.do(ctx, a, "retro adjustment", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		out = nil
		done := map[uuid.UUID]string{} // one adjustment can hold several of the edited days
		for _, it := range in.Items {
			date, err := parseDate("date", it.Date)
			if err != nil {
				return err
			}
			emp, err := tx.EmployeeRef(ctx, it.EmployeeID, it.EmpCode)
			if err != nil {
				return err
			}
			if a.Role == roleSupervisor {
				ok, err := tx.Supervises(ctx, a.UserID, emp)
				if err != nil {
					return err
				}
				if !ok {
					return domain.ErrNoRows
				}
			}
			res := SettleResult{EmployeeID: emp, Date: it.Date, Outcome: OutcomeNoChange}
			id, status, found, err := tx.RetroOfDate(ctx, emp, date)
			if err != nil {
				return err
			}
			switch {
			case !found || status == RetroVoid:
			case status == RetroQueued:
				res.Outcome = OutcomeQueued
			case done[id] != "":
				res.Outcome = done[id]
			default:
				if res.Outcome, err = s.settleOne(ctx, tx, cid, a, id, choice); err != nil {
					return err
				}
				done[id] = res.Outcome
			}
			out = append(out, res)
		}
		return nil
	})
	return
}

func (s *Service) settleOne(ctx context.Context, tx Tx, cid uuid.UUID, a domain.Actor, id uuid.UUID, choice string) (string, error) {
	rec, err := s.freshForPayment(ctx, tx, cid, id, choice == SettleNextRun)
	if err != nil {
		var e *domerr.Error
		if !errors.As(err, &e) || e.Kind != domerr.KindConflict {
			return "", err
		}
		if rec.Status == RetroVoid {
			return OutcomeNoChange, nil
		}
		return OutcomeUnpriceable, nil // stays pending with the reason in its pricing detail
	}
	if choice == SettleOffCycle && *rec.Net > 0 {
		ok, err := tx.SetRetroOffCycle(ctx, id)
		if err != nil || !ok {
			return "", errOr(err, domerr.Conflict("this adjustment is no longer pending"))
		}
		return OutcomeOffCycle, audit(ctx, tx, cid, "PAYROLL_RETRO_OFF_CYCLE_REQUESTED", "payroll_retro_adjustments", id.String(), nil,
			map[string]any{"net_paise": *rec.Net}, "")
	}
	ok, err := tx.SetRetroQueued(ctx, id, a.UserID)
	if err != nil || !ok {
		return "", errOr(err, domerr.Conflict("this adjustment is no longer pending"))
	}
	if err := audit(ctx, tx, cid, "PAYROLL_RETRO_QUEUED", "payroll_retro_adjustments", id.String(), map[string]any{"status": RetroPending},
		map[string]any{"status": RetroQueued, "gross_paise": *rec.Gross, "net_paise": *rec.Net}, ""); err != nil {
		return "", err
	}
	if err := tx.Publish(ctx, cid, events.SubjectRetroQueued, retroEvent(cid, rec, nil, SettleNextRun, "")); err != nil {
		return "", err
	}
	if choice == SettleOffCycle {
		return OutcomeRecovery, nil
	}
	return OutcomeQueued, nil
}

func errOr(err, fallback error) error {
	if err != nil {
		return err
	}
	return fallback
}

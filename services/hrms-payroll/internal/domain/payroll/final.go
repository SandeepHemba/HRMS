package payroll

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// FinalSalary is what the settlement of a leaving employee pays for the pay period of the last working day.
type FinalSalary struct {
	// Included is false when a processed payroll run of that period already pays the employee.
	Included    bool
	Month, Year int
	PaidDays    float64
	LOPDays     float64
	Gross       int64
	Deductions  int64
	TDS         int64
	Lines       []LineView
	ArrearIDs   []uuid.UUID
	Warnings    []string
}

// FinalSalaryFor calculates the last salary up to the last working day without storing anything.
// otherTaxable is taxable income paid with the settlement outside the salary.
func (s *Service) FinalSalaryFor(ctx context.Context, a domain.Actor, emp uuid.UUID, lastDay time.Time, otherTaxable int64) (out FinalSalary, err error) {
	err = s.do(ctx, a, "final salary", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		all, err := tx.Settings(ctx)
		if err != nil {
			return err
		}
		set := settingsFor(all, nil)
		out.Year, out.Month = lastDay.Year(), int(lastDay.Month())
		if _, end := period(set, out.Year, out.Month); lastDay.After(end) { // after the cut-off: the next pay period
			next := time.Date(out.Year, lastDay.Month()+1, 1, 0, 0, 0, 0, time.UTC)
			out.Year, out.Month = next.Year(), int(next.Month())
		}
		runs, err := tx.Runs(ctx)
		if err != nil {
			return err
		}
		for _, r := range runs {
			if r.PayMonth != out.Month || r.PayYear != out.Year || r.Status == "DRAFT" {
				continue
			}
			items, err := tx.RunItems(ctx, r.ID)
			if err != nil {
				return err
			}
			for _, it := range items {
				if it.EmployeeID == emp {
					return nil // paid by that run
				}
			}
		}
		c, err := s.computeFor(ctx, tx, out.Month, out.Year, nil, &finalPay{emp: emp, lastDay: lastDay, otherTaxable: otherTaxable})
		if err != nil {
			return mapNoEmployees(err)
		}
		if len(c.Items) != 1 {
			why := "the employee is not on the payroll in the month of the last working day"
			if len(c.Skipped) == 1 {
				why = c.Skipped[0].Reason
			}
			return domerr.Conflict("the final salary cannot be calculated: " + why)
		}
		it := c.Items[0]
		out.Included, out.PaidDays, out.LOPDays = true, it.PaidDays, it.LOPDays
		out.Gross, out.Deductions, out.TDS, out.ArrearIDs, out.Warnings = it.Gross, it.Deduct, it.TDS, it.ArrearsIDs, it.Warnings
		for _, l := range it.Lines {
			if l.Type != "EMPLOYER_CONTRIBUTION" {
				out.Lines = append(out.Lines, LineView{Code: l.Code, Name: l.Name, Type: l.Type, AmountPaise: l.Amount, Note: l.Note})
			}
		}
		return nil
	})
	return
}

// RecalculateDrafts rebuilds the open DRAFT runs, after a settlement took an employee out of them or gave
// them back.
func (s *Service) RecalculateDrafts(ctx context.Context, a domain.Actor) error {
	return s.do(ctx, a, "payroll run", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		return s.rebuildDrafts(ctx, tx, cid)
	})
}

// notSettling refuses a payout that the employee's full-and-final settlement takes over. Once the settlement is
// paid, anything that turns up later can still be paid directly, but no payroll run will carry it.
func notSettling(ctx context.Context, tx Tx, emp uuid.UUID, byNextRun bool) error {
	status, err := tx.FnfStatus(ctx, emp)
	switch {
	case err != nil || status == "":
		return err
	case status != "PAID":
		return domerr.Conflict("this is paid in the employee's full and final settlement")
	case byNextRun:
		return domerr.Conflict("the employee's full and final settlement is paid; pay this directly instead")
	}
	return nil
}

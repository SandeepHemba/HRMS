package finance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/timeutil"
)

// Full-and-final settlement (DRAFT -> PROCESSED -> LOCKED -> PAID). It pays the final month's salary up to
// the last working day unless a processed payroll run already does, plus gratuity, leave encashment, notice
// buyout, held salaries and missed-salary adjustments, less the notice shortfall and everything still owed.

const (
	defaultNoticeDays    = 30
	gratuityMinYears     = 5
	gratuityCapPaise     = 200_000_000 // Rs 20,00,000 statutory ceiling
	gratuityDaysPerYear  = 15
	gratuityDivisor      = 26
	encashmentGrossDiv   = 30
	encashmentBasisBasic = "BASIC_26"
	encashmentBasisGross = "GROSS_30"
	encashmentBasisDay30 = "BASIC_30"
)

// Payroll is what the settlement asks of the payroll pipeline.
type Payroll interface {
	// FinalSalary calculates the last salary up to lastDay; otherTaxable is taxed with it.
	FinalSalary(ctx context.Context, a domain.Actor, emp uuid.UUID, lastDay time.Time, otherTaxable int64) (FnfSalary, error)
	// RecalculateDrafts rebuilds the open payroll drafts after a settlement appeared or went away.
	RecalculateDrafts(ctx context.Context, a domain.Actor) error
}

// FnfTx is the persistence the full-and-final settlement use cases need.
type FnfTx interface {
	FnfEmployee(ctx context.Context, id uuid.UUID) (FnfEmployee, error)
	SalaryInForce(ctx context.Context, emp uuid.UUID, on time.Time) (Salary, error)
	BasicDA(ctx context.Context, structure uuid.UUID) (int64, error)
	NoticeDays(ctx context.Context, designation uuid.UUID) (int, error)
	EncashableLeave(ctx context.Context, emp uuid.UUID, year int) ([]LeaveBalance, error)
	RunningLoans(ctx context.Context, emp uuid.UUID) ([]LoanBalance, error)
	AdvanceRecoveries(ctx context.Context, emp uuid.UUID) ([]RecoveryLine, error)
	UniformRecoveries(ctx context.Context, emp uuid.UUID) ([]RecoveryLine, error)

	InsertFnf(ctx context.Context, w FnfWrite) (uuid.UUID, error)
	UpdateFnf(ctx context.Context, id uuid.UUID, w FnfWrite) error
	Fnf(ctx context.Context, id uuid.UUID) (FnfView, error)
	Fnfs(ctx context.Context, status string, size, offset int) ([]FnfView, error)
	FnfForUpdate(ctx context.Context, id uuid.UUID) (status string, emp uuid.UUID, err error)
	ProcessFnfRow(ctx context.Context, id, by uuid.UUID) error
	LockFnfRow(ctx context.Context, id, by uuid.UUID, key string) error
	DeleteFnfRow(ctx context.Context, id uuid.UUID) error
	ReopenFnfRow(ctx context.Context, id uuid.UUID) error
	FnfCandidates(ctx context.Context) ([]FnfCandidate, error)
	// HeldSalaries are the unpaid held salaries of locked and paid runs.
	HeldSalaries(ctx context.Context, emp uuid.UUID) ([]FnfDue, error)
	// RetroDues are the missed-salary adjustments nothing has paid yet.
	RetroDues(ctx context.Context, emp uuid.UUID) ([]FnfDue, error)
	// PayDues marks what the settlement paid as paid where it came from.
	PayDues(ctx context.Context, fnf, emp, by uuid.UUID, holds, retro, arrears []uuid.UUID) error
	ActiveReports(ctx context.Context, emp uuid.UUID) (int, error)
	// CloseRecoveries marks every open loan, advance and recovery of the employee as settled.
	CloseRecoveries(ctx context.Context, emp uuid.UUID) error
	// ExitEmployee ends the employee's tenure, disables their account and revokes their
	// sessions; it returns the revoked session ids.
	ExitEmployee(ctx context.Context, emp, user uuid.UUID, lwd time.Time, reason string) ([]uuid.UUID, error)
	CompanyName(ctx context.Context) (string, error)
	MarkFnfPaid(ctx context.Context, id, by uuid.UUID, at time.Time, key string, in FnfPayInput, paidOn time.Time) error
	FnfPDFKey(ctx context.Context, id uuid.UUID) (key *string, empCode string, err error)

	NoticePolicies(ctx context.Context, defaultDays int) ([]NoticePolicyView, error)
	DesignationExists(ctx context.Context, id uuid.UUID) (bool, error)
	UpsertNoticePolicy(ctx context.Context, desg uuid.UUID, days int) (NoticePolicyView, error)
	EncashmentRules(ctx context.Context) ([]EncashmentRuleView, error)
	LeaveTypeTracked(ctx context.Context, id uuid.UUID) (bool, error)
	DeleteEncashmentRule(ctx context.Context, lt uuid.UUID) error
	UpsertEncashmentRule(ctx context.Context, lt uuid.UUID, maxDays float64) error
	EncashmentRule(ctx context.Context, lt uuid.UUID) (EncashmentRuleView, error)
}

// ratio is round-half-up of a*num/den in integer arithmetic.
func ratio(a, num, den int64) int64 { return (a*num + den/2) / den }

// gratuityYears is the service gratuity is paid for. Once the five-year minimum is completed, a
// last part year of more than six months counts as a full year (Payment of Gratuity Act, 1972,
// section 4(2)). The last working day counts as a day of service.
func gratuityYears(doj, lwd time.Time) int {
	y := completedYears(doj, lwd)
	if y >= gratuityMinYears && !lwd.Before(doj.AddDate(y, 6, 0)) {
		y++
	}
	return y
}

// completedYears counts whole years of service between joining and the last working day.
func completedYears(doj, lwd time.Time) int {
	y := lwd.Year() - doj.Year()
	if lwd.Month() < doj.Month() || (lwd.Month() == doj.Month() && lwd.Day() < doj.Day()) {
		y--
	}
	if y < 0 {
		return 0
	}
	return y
}

func nilEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

type fnfCalc struct {
	v        FnfView
	bd       FnfBreakdown
	lwd      time.Time
	userID   uuid.UUID
	reserved bool
	unpriced bool
	loanTake map[uuid.UUID]map[int]int64
}

// calc derives every settlement figure from the masters and the employee's open balances. A locked
// settlement is paid with its stored salary, so frozen replaces the salary calculation then.
func (s *Service) calc(ctx context.Context, tx Tx, a domain.Actor, in FnfInput, frozen *FnfSalary) (c fnfCalc, err error) {
	lwd, err := parseDate("last_working_day", in.LastWorkingDay)
	if err != nil {
		return c, err
	}
	in.ManualAdjustmentReason = strings.TrimSpace(in.ManualAdjustmentReason)
	if in.ManualAdjustmentPaise != 0 && len([]rune(in.ManualAdjustmentReason)) < 5 {
		return c, domerr.Validation(map[string]string{"manual_adjustment_reason": "a reason of at least 5 characters is required for a manual adjustment"})
	}
	if in.ManualAdjustmentPaise > 10_000_000_000 || in.ManualAdjustmentPaise < -10_000_000_000 {
		return c, domerr.Validation(map[string]string{"manual_adjustment_paise": "is out of range"})
	}
	in.GratuityOverrideReason = strings.TrimSpace(in.GratuityOverrideReason)
	if in.GratuityOverridePaise != nil && len([]rune(in.GratuityOverrideReason)) < 5 {
		return c, domerr.Validation(map[string]string{"gratuity_override_reason": "say why the gratuity is changed (at least 5 characters)"})
	}
	basis := in.EncashmentBasis
	if basis == "" {
		basis = encashmentBasisBasic
	}

	emp, err := tx.FnfEmployee(ctx, in.EmployeeID)
	if noRows(err) {
		return c, domerr.NotFound("employee not found")
	} else if err != nil {
		return c, err
	}
	var v FnfView
	c.userID, v.EmpCode, v.EmployeeName, v.Designation = emp.UserID, emp.Code, emp.Name, emp.DesignationName
	if lwd.Before(emp.DOJ) {
		return c, domerr.Validation(map[string]string{"last_working_day": "cannot be before the date of joining"})
	}
	v.EmployeeID, v.DOJ, v.LastWorkingDay, v.ExitReason, v.EncashmentBasis = in.EmployeeID, emp.DOJ.Format("2006-01-02"), lwd.Format("2006-01-02"), strings.TrimSpace(in.ExitReason), basis

	// salary in force on the last working day
	sal, err := tx.SalaryInForce(ctx, in.EmployeeID, lwd)
	if noRows(err) {
		return c, domerr.Conflict("this employee has no salary structure; set one before settling")
	} else if err != nil {
		return c, err
	}
	v.MonthlyGrossPaise = sal.Gross
	if v.MonthlyBasicDAPaise, err = tx.BasicDA(ctx, sal.StructureID); err != nil {
		return c, err
	}

	// notice period: from the designation master, 30 days when none is set
	v.RequiredNoticeDays = defaultNoticeDays
	if days, err := tx.NoticeDays(ctx, emp.DesignationID); err == nil {
		v.RequiredNoticeDays = days
	} else if !noRows(err) {
		return c, err
	}
	v.NoticeServedDays = v.RequiredNoticeDays
	if in.NoticeServedDays != nil {
		v.NoticeServedDays = *in.NoticeServedDays
	}
	if v.NoticeShortfallDays = v.RequiredNoticeDays - v.NoticeServedDays; v.NoticeShortfallDays < 0 {
		v.NoticeShortfallDays = 0
	}
	v.NoticeRecoveryPaise = ratio(v.MonthlyGrossPaise, int64(v.NoticeShortfallDays), 30)
	if in.NoticeBuyoutDays > 0 && v.NoticeShortfallDays > 0 {
		return c, domerr.Validation(map[string]string{"notice_buyout_days": "notice cannot be both bought out and short"})
	}
	v.NoticeBuyoutDays, v.NoticeBuyoutPaise = in.NoticeBuyoutDays, ratio(v.MonthlyGrossPaise, int64(in.NoticeBuyoutDays), 30)

	// gratuity: (Basic + DA) x 15/26 x years of service once the minimum service is met
	v.CompletedYears = gratuityYears(emp.DOJ, lwd)
	if v.GratuityEligible = v.CompletedYears >= gratuityMinYears; v.GratuityEligible {
		v.GratuityPaise = ratio(v.MonthlyBasicDAPaise, int64(gratuityDaysPerYear*v.CompletedYears), gratuityDivisor)
		if v.GratuityPaise > gratuityCapPaise {
			v.GratuityPaise = gratuityCapPaise
		}
	}
	if in.GratuityOverridePaise != nil {
		v.GratuityOverridePaise, v.GratuityOverrideReason, v.GratuityPaise = in.GratuityOverridePaise, in.GratuityOverrideReason, *in.GratuityOverridePaise
	}
	v.GratuityExemptPaise = min(v.GratuityPaise, gratuityCapPaise)
	v.GratuityTaxablePaise = v.GratuityPaise - v.GratuityExemptPaise

	// leave encashment: encashable types only, capped per type
	leave, err := tx.EncashableLeave(ctx, in.EmployeeID, lwd.Year())
	if err != nil {
		return c, err
	}
	dayRate := func(tenths int64) int64 {
		switch basis {
		case encashmentBasisGross:
			return ratio(v.MonthlyGrossPaise, tenths, encashmentGrossDiv*10)
		case encashmentBasisDay30:
			return ratio(v.MonthlyBasicDAPaise, tenths, 30*10)
		}
		return ratio(v.MonthlyBasicDAPaise, tenths, gratuityDivisor*10)
	}
	for _, b := range leave {
		l := FnfLeaveLine{Code: b.Code, Name: b.Name, MaxDays: b.Max, BalanceDays: b.Balance}
		l.Days = min(l.BalanceDays, l.MaxDays)
		tenths := int64(l.Days*10 + 0.5)
		l.AmountPaise = dayRate(tenths)
		v.LeaveEncashmentDays += float64(tenths) / 10
		v.LeaveEncashmentPaise += l.AmountPaise
		c.bd.Leave = append(c.bd.Leave, l)
	}
	if in.LeaveDaysOverride != nil {
		tenths := int64(*in.LeaveDaysOverride*10 + 0.5)
		v.LeaveDaysOverride = in.LeaveDaysOverride
		v.LeaveEncashmentDays, v.LeaveEncashmentPaise = float64(tenths)/10, dayRate(tenths)
		c.bd.Leave = []FnfLeaveLine{{Code: "ADJ", Name: "Leave encashment (days set by HR)", Days: v.LeaveEncashmentDays, AmountPaise: v.LeaveEncashmentPaise}}
	}

	// the final month's salary, unless a processed payroll run pays it
	last := frozen
	if last == nil && s.Payroll != nil {
		got, err := s.Payroll.FinalSalary(ctx, a, in.EmployeeID, lwd, v.GratuityTaxablePaise)
		if err != nil {
			return c, err
		}
		last = &got
	}
	if last != nil && last.Month > 0 {
		c.bd.Salary = last
		m, y := last.Month, last.Year
		v.SalaryIncluded, v.SalaryMonth, v.SalaryYear = last.Included, &m, &y
		v.SalaryPaidDays, v.SalaryGrossPaise, v.SalaryDeductionsPaise = last.PaidDays, last.Gross, last.Deductions
		for _, w := range last.Warnings {
			c.bd.Warnings = append(c.bd.Warnings, "Final salary: "+w)
		}
	}
	if v.GratuityTaxablePaise > 0 && !v.SalaryIncluded {
		c.bd.Warnings = append(c.bd.Warnings, "gratuity above the exempt limit is taxable and no salary is paid here to deduct the tax from")
	}

	// held salaries and missed-salary adjustments
	if c.bd.Held, err = tx.HeldSalaries(ctx, in.EmployeeID); err != nil {
		return c, err
	}
	for _, d := range c.bd.Held {
		if d.Amount != nil {
			v.HeldSalaryPaise += *d.Amount
		}
	}
	if c.bd.Retro, err = tx.RetroDues(ctx, in.EmployeeID); err != nil {
		return c, err
	}
	for _, d := range c.bd.Retro {
		switch {
		case d.Amount == nil:
			c.unpriced = true
			c.bd.Warnings = append(c.bd.Warnings, d.Label+" has not been priced yet")
		case *d.Amount >= 0:
			v.RetroPayPaise += *d.Amount
		default:
			v.RetroRecoveryPaise -= *d.Amount
		}
	}

	// recoveries: running loans, unadjusted program advances, pending uniform recoveries
	loans, err := tx.RunningLoans(ctx, in.EmployeeID)
	if err != nil {
		return c, err
	}
	for _, l := range loans {
		c.reserved = c.reserved || l.Held
		sched, err := tx.Schedule(ctx, l.ID)
		if err != nil {
			return c, err
		}
		if len(sched) > 0 {
			payoff, take := payoffOn(sched, lwd)
			l.WaivedPaise = max(l.OutstandPaise-payoff, 0)
			l.OutstandPaise = payoff
			if c.loanTake == nil {
				c.loanTake = map[uuid.UUID]map[int]int64{}
			}
			c.loanTake[l.ID] = take
		}
		v.LoanRecoveryPaise += l.OutstandPaise
		c.bd.Loans = append(c.bd.Loans, l.FnfLoanLine)
	}
	advs, err := tx.AdvanceRecoveries(ctx, in.EmployeeID)
	if err != nil {
		return c, err
	}
	for _, l := range advs {
		c.reserved = c.reserved || l.Held
		v.AdvanceRecoveryPaise += l.Amount
		c.bd.Advances = append(c.bd.Advances, FnfAdvanceLine{Label: l.Label, AmountPaise: l.Amount})
	}
	unis, err := tx.UniformRecoveries(ctx, in.EmployeeID)
	if err != nil {
		return c, err
	}
	for _, l := range unis {
		c.reserved = c.reserved || l.Held
		v.UniformRecoveryPaise += l.Amount
		c.bd.Uniform = append(c.bd.Uniform, FnfAdvanceLine{Label: l.Label, AmountPaise: l.Amount})
	}

	v.ManualAdjustmentPaise, v.ManualAdjustmentReason = in.ManualAdjustmentPaise, in.ManualAdjustmentReason
	v.TotalEarningsPaise = v.GratuityPaise + v.LeaveEncashmentPaise + v.NoticeBuyoutPaise + v.HeldSalaryPaise + v.RetroPayPaise
	v.TotalRecoveriesPaise = v.NoticeRecoveryPaise + v.LoanRecoveryPaise + v.AdvanceRecoveryPaise + v.UniformRecoveryPaise + v.RetroRecoveryPaise
	if v.SalaryIncluded {
		v.TotalEarningsPaise += v.SalaryGrossPaise
		v.TotalRecoveriesPaise += v.SalaryDeductionsPaise
	}
	if v.ManualAdjustmentPaise > 0 {
		v.TotalEarningsPaise += v.ManualAdjustmentPaise
	} else {
		v.TotalRecoveriesPaise += -v.ManualAdjustmentPaise
	}
	v.NetPayablePaise = v.TotalEarningsPaise - v.TotalRecoveriesPaise
	c.v, c.lwd = v, lwd
	return c, nil
}

func (c fnfCalc) write(by uuid.UUID) FnfWrite {
	b := c.bd
	b.Leave, b.Loans, b.Advances, b.Uniform = nilEmpty(b.Leave), nilEmpty(b.Loans), nilEmpty(b.Advances), nilEmpty(b.Uniform)
	b.Held, b.Retro, b.Warnings = nilEmpty(b.Held), nilEmpty(b.Retro), nilEmpty(b.Warnings)
	bd, _ := json.Marshal(b)
	return FnfWrite{View: c.v, LWD: c.lwd, Breakdown: bd, By: by}
}

// input rebuilds the request a stored settlement was calculated from.
func (v FnfView) input() FnfInput {
	served := v.NoticeServedDays
	return FnfInput{EmployeeID: v.EmployeeID, LastWorkingDay: v.LastWorkingDay, ExitReason: v.ExitReason, NoticeServedDays: &served, EncashmentBasis: v.EncashmentBasis,
		ManualAdjustmentPaise: v.ManualAdjustmentPaise, ManualAdjustmentReason: v.ManualAdjustmentReason, NoticeBuyoutDays: v.NoticeBuyoutDays,
		GratuityOverridePaise: v.GratuityOverridePaise, GratuityOverrideReason: v.GratuityOverrideReason, LeaveDaysOverride: v.LeaveDaysOverride}
}

// recalcDrafts takes the employee out of (or back into) the open payroll drafts once the change is stored.
func (s *Service) recalcDrafts(ctx context.Context, a domain.Actor) error {
	if s.Payroll == nil {
		return nil
	}
	return s.Payroll.RecalculateDrafts(ctx, a)
}

// PreviewFnf calculates a settlement without saving it.
func (s *Service) PreviewFnf(ctx context.Context, a domain.Actor, in FnfInput) (out FnfView, err error) {
	err = s.do(ctx, a, "settlement", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		c, err := s.calc(ctx, tx, a, in, nil)
		if err != nil {
			return err
		}
		out = c.v
		out.Status, out.Breakdown = "PREVIEW", c.write(a.UserID).Breakdown
		return nil
	})
	return
}

// CreateFnf calculates and saves a draft settlement for an employee who has none yet.
func (s *Service) CreateFnf(ctx context.Context, a domain.Actor, in FnfInput) (out FnfView, err error) {
	err = s.do(ctx, a, "settlement", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		c, err := s.calc(ctx, tx, a, in, nil)
		if err != nil {
			return err
		}
		if c.userID == a.UserID {
			return domerr.Forbidden("you cannot settle your own account")
		}
		id, err := tx.InsertFnf(ctx, c.write(a.UserID))
		if err != nil {
			return err
		}
		if err := audit(ctx, tx, cid, "fnf.create", "fnf_settlement", id.String(), nil, map[string]any{"employee_id": in.EmployeeID, "net_payable_paise": c.v.NetPayablePaise}, in.ManualAdjustmentReason); err != nil {
			return err
		}
		out, err = tx.Fnf(ctx, id)
		return err
	})
	if err == nil {
		err = s.recalcDrafts(ctx, a)
	}
	return
}

func lockFnf(ctx context.Context, tx Tx, id uuid.UUID) (status string, emp uuid.UUID, err error) {
	status, emp, err = tx.FnfForUpdate(ctx, id)
	if noRows(err) {
		err = domerr.NotFound("settlement not found")
	}
	return
}

// editable tells whether the figures may still change.
func editable(status string) error {
	if status != "DRAFT" && status != "PROCESSED" {
		return domerr.Conflict("a " + strings.ToLower(status) + " full-and-final record cannot be changed")
	}
	return nil
}

// RecalculateFnf re-derives the figures (new inputs or changed balances) and returns the settlement to DRAFT.
func (s *Service) RecalculateFnf(ctx context.Context, a domain.Actor, id uuid.UUID, in FnfInput) (out FnfView, err error) {
	err = s.do(ctx, a, "settlement", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		status, emp, err := lockFnf(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := editable(status); err != nil {
			return err
		}
		if emp != in.EmployeeID {
			return domerr.Validation(map[string]string{"employee_id": "cannot be changed on an existing settlement"})
		}
		c, err := s.calc(ctx, tx, a, in, nil)
		if err != nil {
			return err
		}
		if err := tx.UpdateFnf(ctx, id, c.write(a.UserID)); err != nil {
			return err
		}
		if err := audit(ctx, tx, cid, "fnf.recalculate", "fnf_settlement", id.String(), map[string]string{"status": status}, map[string]any{"net_payable_paise": c.v.NetPayablePaise}, in.ManualAdjustmentReason); err != nil {
			return err
		}
		out, err = tx.Fnf(ctx, id)
		return err
	})
	if err == nil {
		err = s.recalcDrafts(ctx, a)
	}
	return
}

// DeleteFnf discards a settlement that is not locked yet; the employee returns to the payroll drafts.
func (s *Service) DeleteFnf(ctx context.Context, a domain.Actor, id uuid.UUID) error {
	err := s.do(ctx, a, "settlement", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		status, emp, err := lockFnf(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := editable(status); err != nil {
			return err
		}
		if err := tx.DeleteFnfRow(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "fnf.delete", "fnf_settlement", id.String(), map[string]any{"status": status, "employee_id": emp}, nil, "")
	})
	if err == nil {
		err = s.recalcDrafts(ctx, a)
	}
	return err
}

// ReopenFnf returns a processed or locked, still unpaid settlement to DRAFT, e.g. because a balance changed.
func (s *Service) ReopenFnf(ctx context.Context, a domain.Actor, id uuid.UUID) (out FnfView, err error) {
	err = s.do(ctx, a, "settlement", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		status, _, err := lockFnf(ctx, tx, id)
		if err != nil {
			return err
		}
		if status != "PROCESSED" && status != "LOCKED" {
			return domerr.Conflict("only a processed or locked settlement can be reopened")
		}
		if err := tx.ReopenFnfRow(ctx, id); err != nil {
			return err
		}
		if err := audit(ctx, tx, cid, "fnf.reopen", "fnf_settlement", id.String(), map[string]string{"status": status}, map[string]string{"status": "DRAFT"}, ""); err != nil {
			return err
		}
		out, err = tx.Fnf(ctx, id)
		return err
	})
	return
}

// ProcessFnf recalculates a draft one last time and freezes it for review.
func (s *Service) ProcessFnf(ctx context.Context, a domain.Actor, id uuid.UUID) (out FnfView, err error) {
	if err := s.recalcDrafts(ctx, a); err != nil {
		return out, err
	}
	err = s.do(ctx, a, "settlement", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		status, _, err := lockFnf(ctx, tx, id)
		if err != nil {
			return err
		}
		if status != "DRAFT" {
			return domerr.Conflict("only a draft settlement can be processed")
		}
		stored, err := tx.Fnf(ctx, id)
		if err != nil {
			return err
		}
		c, err := s.calc(ctx, tx, a, stored.input(), nil)
		if err != nil {
			return err
		}
		if c.unpriced {
			return domerr.Conflict("a missed-salary adjustment has not been priced yet; price or cancel it first")
		}
		if err := tx.UpdateFnf(ctx, id, c.write(a.UserID)); err != nil {
			return err
		}
		if err := tx.ProcessFnfRow(ctx, id, a.UserID); err != nil {
			return err
		}
		if err := audit(ctx, tx, cid, "fnf.process", "fnf_settlement", id.String(), map[string]string{"status": status}, map[string]any{"status": "PROCESSED", "net_payable_paise": c.v.NetPayablePaise}, ""); err != nil {
			return err
		}
		out, err = tx.Fnf(ctx, id)
		return err
	})
	return
}

func sameTotals(a, b FnfView) bool {
	return a.NetPayablePaise == b.NetPayablePaise && a.TotalRecoveriesPaise == b.TotalRecoveriesPaise && a.TotalEarningsPaise == b.TotalEarningsPaise
}

var errStale = domerr.Conflict("balances changed since this settlement was calculated; recalculate and process it again")

// statement draws the PDF of a settlement and stores it.
func (s *Service) statement(ctx context.Context, tx Tx, cid uuid.UUID, v FnfView, bd FnfBreakdown, at time.Time) (string, error) {
	company, err := tx.CompanyName(ctx)
	if err != nil {
		return "", err
	}
	doc, err := s.Render.Fnf(company, v, bd, at)
	if err != nil {
		return "", domerr.Internal(err)
	}
	key := fmt.Sprintf("fnf/%s/%s.pdf", cid, v.ID)
	if err := s.Store.Put(ctx, key, bytes.NewReader(doc), int64(len(doc)), "application/pdf"); err != nil {
		return "", domerr.Unavailable("file storage is unavailable", err)
	}
	return key, nil
}

// LockFnf approves a processed settlement: the figures are final and the statement is produced.
func (s *Service) LockFnf(ctx context.Context, a domain.Actor, id uuid.UUID) (out FnfView, err error) {
	if s.Store == nil {
		return out, domerr.Conflict("file storage is not configured")
	}
	err = s.do(ctx, a, "settlement", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		status, _, err := lockFnf(ctx, tx, id)
		if err != nil {
			return err
		}
		if status != "PROCESSED" {
			return domerr.Conflict("only a processed settlement can be locked")
		}
		stored, err := tx.Fnf(ctx, id)
		if err != nil {
			return err
		}
		c, err := s.calc(ctx, tx, a, stored.input(), nil)
		if err != nil {
			return err
		}
		if !sameTotals(c.v, stored) {
			return errStale
		}
		if c.reserved {
			return domerr.Conflict("an open payroll run holds a deduction for this employee; lock or regenerate it first")
		}
		if c.userID == a.UserID {
			return domerr.Forbidden("you cannot settle your own account")
		}
		now := s.now()
		v := stored
		v.Status, v.LockedAt = "LOCKED", &now
		key, err := s.statement(ctx, tx, cid, v, c.bd, now)
		if err != nil {
			return err
		}
		if err := tx.LockFnfRow(ctx, id, a.UserID, key); err != nil {
			return err
		}
		if err := audit(ctx, tx, cid, "fnf.lock", "fnf_settlement", id.String(), map[string]string{"status": status}, map[string]any{"status": "LOCKED", "net_payable_paise": v.NetPayablePaise}, ""); err != nil {
			return err
		}
		out, err = tx.Fnf(ctx, id)
		return err
	})
	return
}

// PayFnf records the payment of a locked settlement: what it paid and recovered is closed, the employee
// exits (account disabled, sessions revoked) and the statement is redrawn with the payment.
func (s *Service) PayFnf(ctx context.Context, a domain.Actor, id uuid.UUID, in FnfPayInput) (out FnfView, err error) {
	if s.Store == nil {
		return out, domerr.Conflict("file storage is not configured")
	}
	in.PaymentReference = strings.TrimSpace(in.PaymentReference)
	if in.PaymentReference == "" {
		return out, domerr.Validation(map[string]string{"payment_reference": "enter the payment reference"})
	}
	paidOn, err := parseDate("paid_on", in.PaidOn)
	if err != nil {
		return out, err
	}
	if paidOn.After(timeutil.Today(s.now())) {
		return out, domerr.Validation(map[string]string{"paid_on": "cannot be in the future"})
	}
	err = s.do(ctx, a, "settlement", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		status, emp, err := lockFnf(ctx, tx, id)
		if err != nil {
			return err
		}
		if status != "LOCKED" {
			return domerr.Conflict("only a locked settlement can be paid")
		}
		stored, err := tx.Fnf(ctx, id)
		if err != nil {
			return err
		}
		var was FnfBreakdown
		if err := json.Unmarshal(stored.Breakdown, &was); err != nil {
			return domerr.Internal(err)
		}
		c, err := s.calc(ctx, tx, a, stored.input(), was.Salary)
		if err != nil {
			return err
		}
		if !sameTotals(c.v, stored) {
			return errStale
		}
		if c.reserved {
			return domerr.Conflict("an open payroll run holds a deduction for this employee; lock or regenerate it first")
		}
		if c.userID == a.UserID {
			return domerr.Forbidden("you cannot settle your own account")
		}
		reports, err := tx.ActiveReports(ctx, emp)
		if err != nil {
			return err
		}
		if reports > 0 {
			return domerr.Conflict("this employee still has direct reports; reassign them first")
		}

		// 1. close what was recovered and mark what was paid
		for _, l := range c.bd.Loans {
			if err := closeLoan(ctx, tx, l.ID, c.loanTake[l.ID]); err != nil {
				return err
			}
		}
		if err := tx.CloseRecoveries(ctx, emp); err != nil {
			return err
		}
		ids := func(ds []FnfDue) (out []uuid.UUID) {
			for _, d := range ds {
				if d.Amount != nil {
					out = append(out, d.ID)
				}
			}
			return
		}
		var arrears []uuid.UUID
		if stored.SalaryIncluded && was.Salary != nil {
			arrears = was.Salary.ArrearIDs
		}
		if err := tx.PayDues(ctx, id, emp, a.UserID, ids(c.bd.Held), ids(c.bd.Retro), arrears); err != nil {
			return err
		}

		// 2. exit: status, account, sessions
		sessions, err := tx.ExitEmployee(ctx, emp, c.userID, c.lwd, stored.ExitReason)
		if err != nil {
			return err
		}
		if s.Sessions != nil {
			sids := make([]string, len(sessions))
			for i, sid := range sessions {
				sids[i] = sid.String()
			}
			if err := s.Sessions.DropSessions(ctx, sids...); err != nil {
				return domerr.Unavailable("session store is unavailable", err)
			}
		}

		// 3. statement with the payment
		now := s.now()
		v := stored
		on := paidOn.Format("2006-01-02")
		v.Status, v.PaidAt, v.PaymentMode, v.PaymentReference, v.PaidOn = "PAID", &now, &in.PaymentMode, &in.PaymentReference, &on
		key, err := s.statement(ctx, tx, cid, v, was, now)
		if err != nil {
			return err
		}
		if err := tx.MarkFnfPaid(ctx, id, a.UserID, now, key, in, paidOn); err != nil {
			return err
		}
		if err := audit(ctx, tx, cid, "fnf.pay", "fnf_settlement", id.String(), map[string]string{"status": status},
			map[string]any{"status": "PAID", "employee_id": emp, "net_payable_paise": stored.NetPayablePaise, "last_working_day": stored.LastWorkingDay, "payment_reference": in.PaymentReference}, stored.ManualAdjustmentReason); err != nil {
			return err
		}
		out, err = tx.Fnf(ctx, id)
		return err
	})
	return
}

func (s *Service) ListFnf(ctx context.Context, a domain.Actor, status string, page, size int) (out []FnfView, err error) {
	out = []FnfView{}
	if status != "" && status != "DRAFT" && status != "PROCESSED" && status != "LOCKED" && status != "PAID" {
		return out, domerr.Validation(map[string]string{"status": "unknown status"})
	}
	err = s.do(ctx, a, "settlement", func(ctx context.Context, tx Tx, _ uuid.UUID) (err error) {
		out, err = tx.Fnfs(ctx, status, size, (page-1)*size)
		return
	})
	return
}

// FnfCandidates lists the leaving employees who have no settlement yet.
func (s *Service) FnfCandidates(ctx context.Context, a domain.Actor) (out []FnfCandidate, err error) {
	out = []FnfCandidate{}
	err = s.do(ctx, a, "settlement", func(ctx context.Context, tx Tx, _ uuid.UUID) (err error) {
		out, err = tx.FnfCandidates(ctx)
		return
	})
	return
}

func (s *Service) GetFnf(ctx context.Context, a domain.Actor, id uuid.UUID) (out FnfView, err error) {
	err = s.do(ctx, a, "settlement", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		out, err = tx.Fnf(ctx, id)
		if noRows(err) {
			err = domerr.NotFound("settlement not found")
		}
		return err
	})
	return
}

func (s *Service) FnfPDFURL(ctx context.Context, a domain.Actor, id uuid.UUID) (url string, exp time.Time, err error) {
	if s.Store == nil {
		return "", exp, domerr.Conflict("file storage is not configured")
	}
	err = s.do(ctx, a, "settlement", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		key, code, err := tx.FnfPDFKey(ctx, id)
		if noRows(err) {
			return domerr.NotFound("settlement not found")
		} else if err != nil {
			return err
		}
		if key == nil {
			return domerr.NotFound("the statement is produced when the settlement is locked")
		}
		url, exp, err = s.Store.PresignGet(ctx, *key, "FNF-"+code+".pdf")
		return err
	})
	return
}

// FnfCSV is the statement as rows of section, item and amount in rupees.
func (s *Service) FnfCSV(ctx context.Context, a domain.Actor, id uuid.UUID) (name string, rows [][]string, err error) {
	v, err := s.GetFnf(ctx, a, id)
	if err != nil {
		return "", nil, err
	}
	var bd FnfBreakdown
	if err := json.Unmarshal(v.Breakdown, &bd); err != nil {
		return "", nil, domerr.Internal(err)
	}
	rows = [][]string{{"Section", "Item", "Amount (Rs)"},
		{"Employee", "Employee", v.EmployeeName + " (" + v.EmpCode + ")"},
		{"Employee", "Last working day", timeutil.DisplayISODate(v.LastWorkingDay)},
		{"Employee", "Status", v.Status}}
	for _, l := range StatementLines(v, bd) {
		section := "Payable"
		if l.Recovery {
			section = "Recovered"
		}
		rows = append(rows, []string{section, l.Label, rupees(l.Amount)})
	}
	rows = append(rows, []string{"Total", "Total payable", rupees(v.TotalEarningsPaise)}, []string{"Total", "Total recovered", rupees(v.TotalRecoveriesPaise)},
		[]string{"Total", "Net payable", rupees(v.NetPayablePaise)})
	if v.PaidOn != nil && v.PaymentMode != nil && v.PaymentReference != nil {
		rows = append(rows, []string{"Payment", "Paid on", timeutil.DisplayISODate(*v.PaidOn)}, []string{"Payment", "Mode", *v.PaymentMode}, []string{"Payment", "Reference", *v.PaymentReference})
	}
	return "FNF-" + v.EmpCode + ".csv", rows, nil
}

func rupees(p int64) string {
	sign := ""
	if p < 0 {
		sign, p = "-", -p
	}
	return fmt.Sprintf("%s%d.%02d", sign, p/100, p%100)
}

// StatementLine is one row of the statement of account.
type StatementLine struct {
	Label, Note string
	Amount      int64
	Recovery    bool
}

// StatementLines is what the settlement pays and recovers, shared by the PDF and the CSV.
func StatementLines(v FnfView, bd FnfBreakdown) (out []StatementLine) {
	pay := func(label, note string, amt int64) {
		if amt != 0 {
			out = append(out, StatementLine{label, note, amt, false})
		}
	}
	take := func(label, note string, amt int64) {
		if amt != 0 {
			out = append(out, StatementLine{label, note, amt, true})
		}
	}
	if v.SalaryIncluded && bd.Salary != nil {
		month := time.Month(bd.Salary.Month).String()[:3] + " " + strconv.Itoa(bd.Salary.Year)
		for _, l := range bd.Salary.Lines {
			if l.Type == "DEDUCTION" {
				take(l.Name, month, l.Amount)
			} else {
				pay(l.Name, fmt.Sprintf("%s, %.1f day(s)", month, bd.Salary.PaidDays), l.Amount)
			}
		}
	}
	note := fmt.Sprintf("%d yrs, 15/26 of Basic+DA", v.CompletedYears)
	if v.GratuityOverridePaise != nil {
		note = "set by HR"
	}
	pay("Gratuity", note, v.GratuityPaise)
	for _, l := range bd.Leave {
		pay("Leave encashment - "+l.Name, fmt.Sprintf("%.1f day(s)", l.Days), l.AmountPaise)
	}
	pay("Notice buyout", fmt.Sprintf("%d day(s)", v.NoticeBuyoutDays), v.NoticeBuyoutPaise)
	for _, d := range bd.Held {
		if d.Amount != nil {
			pay(d.Label, "", *d.Amount)
		}
	}
	for _, d := range bd.Retro {
		if d.Amount != nil && *d.Amount > 0 {
			pay(d.Label, "", *d.Amount)
		} else if d.Amount != nil {
			take(d.Label, "", -*d.Amount)
		}
	}
	take("Notice period shortfall", fmt.Sprintf("%d of %d day(s) served", v.NoticeServedDays, v.RequiredNoticeDays), v.NoticeRecoveryPaise)
	for _, l := range bd.Loans {
		kind := "Loan Recovery - "
		if l.Advance {
			kind = "Advance Recovery - "
		}
		take(kind+l.Head, "principal + interest to date", l.OutstandPaise)
	}
	for _, l := range bd.Advances {
		take("Advance Recovery - "+l.Label, "", l.AmountPaise)
	}
	for _, l := range bd.Uniform {
		take("Uniform - "+l.Label, "", l.AmountPaise)
	}
	if v.ManualAdjustmentPaise > 0 {
		pay("Adjustment", v.ManualAdjustmentReason, v.ManualAdjustmentPaise)
	} else {
		take("Adjustment", v.ManualAdjustmentReason, -v.ManualAdjustmentPaise)
	}
	return out
}

// ---- masters: notice period per designation, encashable leave types ----

func (s *Service) ListNoticePolicies(ctx context.Context, a domain.Actor) (out []NoticePolicyView, err error) {
	out = []NoticePolicyView{}
	err = s.do(ctx, a, "notice policy", func(ctx context.Context, tx Tx, _ uuid.UUID) (err error) {
		out, err = tx.NoticePolicies(ctx, defaultNoticeDays)
		return
	})
	return
}

func (s *Service) SetNoticePolicy(ctx context.Context, a domain.Actor, desg uuid.UUID, in NoticePolicyInput) (out NoticePolicyView, err error) {
	err = s.do(ctx, a, "notice policy", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		ok, err := tx.DesignationExists(ctx, desg)
		if err != nil {
			return err
		}
		if !ok {
			return domerr.NotFound("designation not found")
		}
		if out, err = tx.UpsertNoticePolicy(ctx, desg, in.RequiredNoticeDays); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "fnf.notice_policy", "designation", desg.String(), nil, in, "")
	})
	return
}

func (s *Service) ListEncashmentRules(ctx context.Context, a domain.Actor) (out []EncashmentRuleView, err error) {
	out = []EncashmentRuleView{}
	err = s.do(ctx, a, "encashment rule", func(ctx context.Context, tx Tx, _ uuid.UUID) (err error) {
		out, err = tx.EncashmentRules(ctx)
		return
	})
	return
}

// SetEncashmentRule sets the encashable day cap of a leave type; zero removes the rule.
func (s *Service) SetEncashmentRule(ctx context.Context, a domain.Actor, lt uuid.UUID, in EncashmentRuleInput) (out EncashmentRuleView, err error) {
	err = s.do(ctx, a, "encashment rule", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		tracked, err := tx.LeaveTypeTracked(ctx, lt)
		if noRows(err) {
			return domerr.NotFound("leave type not found")
		} else if err != nil {
			return err
		}
		if !tracked {
			return domerr.Conflict("an untracked leave type has no balance to encash")
		}
		if in.MaxEncashableDays == 0 {
			err = tx.DeleteEncashmentRule(ctx, lt)
		} else {
			err = tx.UpsertEncashmentRule(ctx, lt, in.MaxEncashableDays)
		}
		if err != nil {
			return err
		}
		if err := audit(ctx, tx, cid, "fnf.encashment_rule", "leave_type", lt.String(), nil, in, ""); err != nil {
			return err
		}
		out, err = tx.EncashmentRule(ctx, lt)
		return err
	})
	return
}

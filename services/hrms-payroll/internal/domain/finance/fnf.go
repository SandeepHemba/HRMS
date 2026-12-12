package finance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// Full-and-final settlement. The final month's salary is paid by the regular payroll run (which
// pro-rates up to the exit date), so an F&F carries only the exit-specific items: notice recovery,
// gratuity, leave encashment and the recoveries owed to the company.

const (
	defaultNoticeDays    = 30
	gratuityMinYears     = 5
	gratuityCapPaise     = 200_000_000 // Rs 20,00,000 statutory ceiling
	gratuityDaysPerYear  = 15
	gratuityDivisor      = 26
	encashmentGrossDiv   = 30
	encashmentBasisBasic = "BASIC_26"
	encashmentBasisGross = "GROSS_30"
)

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
	ApproveFnfRow(ctx context.Context, id, by uuid.UUID) error
	ActiveReports(ctx context.Context, emp uuid.UUID) (int, error)
	// CloseRecoveries marks every open loan, advance and recovery of the employee as settled.
	CloseRecoveries(ctx context.Context, emp uuid.UUID) error
	// ExitEmployee ends the employee's tenure, disables their account and revokes their
	// sessions; it returns the revoked session ids.
	ExitEmployee(ctx context.Context, emp, user uuid.UUID, lwd time.Time, reason string) ([]uuid.UUID, error)
	CompanyName(ctx context.Context) (string, error)
	MarkFnfSettled(ctx context.Context, id, by uuid.UUID, at time.Time, key string) error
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
	loanTake map[uuid.UUID]map[int]int64
}

// calc derives every settlement figure from the masters and the employee's open balances.
func (s *Service) calc(ctx context.Context, tx Tx, in FnfInput) (c fnfCalc, err error) {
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
	if emp.Status == "EXITED" {
		return c, domerr.Conflict("this employee has already exited")
	}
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

	// gratuity: (Basic + DA) x 15/26 x years of service once the minimum service is met
	v.CompletedYears = gratuityYears(emp.DOJ, lwd)
	if v.GratuityEligible = v.CompletedYears >= gratuityMinYears; v.GratuityEligible {
		v.GratuityPaise = ratio(v.MonthlyBasicDAPaise, int64(gratuityDaysPerYear*v.CompletedYears), gratuityDivisor)
		if v.GratuityPaise > gratuityCapPaise {
			v.GratuityPaise = gratuityCapPaise
		}
	}

	// leave encashment: encashable types only, capped per type
	leave, err := tx.EncashableLeave(ctx, in.EmployeeID, lwd.Year())
	if err != nil {
		return c, err
	}
	for _, b := range leave {
		l := FnfLeaveLine{Code: b.Code, Name: b.Name, MaxDays: b.Max, BalanceDays: b.Balance}
		l.Days = l.BalanceDays
		if l.Days > l.MaxDays {
			l.Days = l.MaxDays
		}
		tenths := int64(l.Days*10 + 0.5)
		if basis == encashmentBasisGross {
			l.AmountPaise = ratio(v.MonthlyGrossPaise, tenths, encashmentGrossDiv*10)
		} else {
			l.AmountPaise = ratio(v.MonthlyBasicDAPaise, tenths, gratuityDivisor*10)
		}
		v.LeaveEncashmentDays += float64(tenths) / 10
		v.LeaveEncashmentPaise += l.AmountPaise
		c.bd.Leave = append(c.bd.Leave, l)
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
	v.TotalEarningsPaise = v.GratuityPaise + v.LeaveEncashmentPaise
	v.TotalRecoveriesPaise = v.NoticeRecoveryPaise + v.LoanRecoveryPaise + v.AdvanceRecoveryPaise + v.UniformRecoveryPaise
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
	bd, _ := json.Marshal(map[string]any{"leave": nilEmpty(c.bd.Leave), "loans": nilEmpty(c.bd.Loans), "advances": nilEmpty(c.bd.Advances), "uniform": nilEmpty(c.bd.Uniform)})
	return FnfWrite{View: c.v, LWD: c.lwd, Breakdown: bd, By: by}
}

// CreateFnf calculates and saves a draft settlement for an employee who has none yet.
func (s *Service) CreateFnf(ctx context.Context, a domain.Actor, in FnfInput) (out FnfView, err error) {
	err = s.do(ctx, a, "settlement", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		c, err := s.calc(ctx, tx, in)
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
	return
}

func lockFnf(ctx context.Context, tx Tx, id uuid.UUID) (status string, emp uuid.UUID, err error) {
	status, emp, err = tx.FnfForUpdate(ctx, id)
	if noRows(err) {
		err = domerr.NotFound("settlement not found")
	}
	return
}

// RecalculateFnf re-derives the figures (new inputs or changed balances) and returns the settlement to DRAFT.
func (s *Service) RecalculateFnf(ctx context.Context, a domain.Actor, id uuid.UUID, in FnfInput) (out FnfView, err error) {
	err = s.do(ctx, a, "settlement", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		status, emp, err := lockFnf(ctx, tx, id)
		if err != nil {
			return err
		}
		if status == "SETTLED" {
			return domerr.Conflict("a settled full-and-final record cannot be changed")
		}
		if emp != in.EmployeeID {
			return domerr.Validation(map[string]string{"employee_id": "cannot be changed on an existing settlement"})
		}
		c, err := s.calc(ctx, tx, in)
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
	return
}

func (s *Service) ApproveFnf(ctx context.Context, a domain.Actor, id uuid.UUID) (out FnfView, err error) {
	err = s.do(ctx, a, "settlement", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		status, _, err := lockFnf(ctx, tx, id)
		if err != nil {
			return err
		}
		if status != "DRAFT" {
			return domerr.Conflict("only a draft settlement can be approved")
		}
		if err := tx.ApproveFnfRow(ctx, id, a.UserID); err != nil {
			return err
		}
		if err := audit(ctx, tx, cid, "fnf.approve", "fnf_settlement", id.String(), nil, nil, ""); err != nil {
			return err
		}
		out, err = tx.Fnf(ctx, id)
		return err
	})
	return
}

func (s *Service) ListFnf(ctx context.Context, a domain.Actor, status string, page, size int) (out []FnfView, err error) {
	out = []FnfView{}
	if status != "" && status != "DRAFT" && status != "APPROVED" && status != "SETTLED" {
		return out, domerr.Validation(map[string]string{"status": "unknown status"})
	}
	err = s.do(ctx, a, "settlement", func(ctx context.Context, tx Tx, _ uuid.UUID) (err error) {
		out, err = tx.Fnfs(ctx, status, size, (page-1)*size)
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

// SettleFnf finalises an approved settlement: balances are re-checked, recoveries are closed, the
// employee exits (account disabled, sessions revoked), the PDF is stored and the action is audited.
func (s *Service) SettleFnf(ctx context.Context, a domain.Actor, id uuid.UUID) (out FnfView, err error) {
	if s.Store == nil {
		return out, domerr.Conflict("file storage is not configured")
	}
	err = s.do(ctx, a, "settlement", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		status, emp, err := lockFnf(ctx, tx, id)
		if err != nil {
			return err
		}
		if status != "APPROVED" {
			return domerr.Conflict("only an approved settlement can be settled")
		}
		stored, err := tx.Fnf(ctx, id)
		if err != nil {
			return err
		}
		served := stored.NoticeServedDays
		c, err := s.calc(ctx, tx, FnfInput{EmployeeID: emp, LastWorkingDay: stored.LastWorkingDay, ExitReason: stored.ExitReason, NoticeServedDays: &served,
			EncashmentBasis: stored.EncashmentBasis, ManualAdjustmentPaise: stored.ManualAdjustmentPaise, ManualAdjustmentReason: stored.ManualAdjustmentReason})
		if err != nil {
			return err
		}
		if c.v.NetPayablePaise != stored.NetPayablePaise || c.v.TotalRecoveriesPaise != stored.TotalRecoveriesPaise || c.v.TotalEarningsPaise != stored.TotalEarningsPaise {
			return domerr.Conflict("balances changed since this settlement was approved; recalculate and approve it again")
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

		// 1. close what was recovered
		for _, l := range c.bd.Loans {
			if err := closeLoan(ctx, tx, l.ID, c.loanTake[l.ID]); err != nil {
				return err
			}
		}
		if err := tx.CloseRecoveries(ctx, emp); err != nil {
			return err
		}

		// 2. exit: status, account, sessions
		sessions, err := tx.ExitEmployee(ctx, emp, c.userID, c.lwd, stored.ExitReason)
		if err != nil {
			return err
		}
		if s.Sessions != nil {
			ids := make([]string, len(sessions))
			for i, sid := range sessions {
				ids[i] = sid.String()
			}
			if err := s.Sessions.DropSessions(ctx, ids...); err != nil {
				return domerr.Unavailable("session store is unavailable", err)
			}
		}

		// 3. statement of account
		company, err := tx.CompanyName(ctx)
		if err != nil {
			return err
		}
		now := s.now()
		doc, err := s.Render.Fnf(company, c.v, c.bd, now)
		if err != nil {
			return domerr.Internal(err)
		}
		key := fmt.Sprintf("fnf/%s/%s.pdf", cid, id)
		if err := s.Store.Put(ctx, key, bytes.NewReader(doc), int64(len(doc)), "application/pdf"); err != nil {
			return domerr.Unavailable("file storage is unavailable", err)
		}
		if err := tx.MarkFnfSettled(ctx, id, a.UserID, now, key); err != nil {
			return err
		}
		if err := audit(ctx, tx, cid, "fnf.settle", "fnf_settlement", id.String(), map[string]string{"status": "APPROVED"},
			map[string]any{"status": "SETTLED", "employee_id": emp, "net_payable_paise": stored.NetPayablePaise, "last_working_day": stored.LastWorkingDay}, stored.ManualAdjustmentReason); err != nil {
			return err
		}
		out, err = tx.Fnf(ctx, id)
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
			return domerr.NotFound("the statement is produced when the settlement is settled")
		}
		url, exp, err = s.Store.PresignGet(ctx, *key, "FNF-"+code+".pdf")
		return err
	})
	return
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

package finance

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// LoanTx is the persistence the loan and salary-advance use cases need.
type LoanTx interface {
	LoanHeads(ctx context.Context) ([]LoanHead, error)
	LoanHead(ctx context.Context, id uuid.UUID) (LoanHead, error)
	LoanHeadForUpdate(ctx context.Context, id uuid.UUID) (LoanHead, error)
	InsertLoanHead(ctx context.Context, in LoanHeadInput) (LoanHead, error)
	UpdateLoanHead(ctx context.Context, id uuid.UUID, in LoanHeadInput, active bool) (LoanHead, error)

	OpenLoanCount(ctx context.Context, emp, head uuid.UUID) (int, error)
	InsertLoan(ctx context.Context, emp, head uuid.UUID, principal int64, bps int, method string, tenure int, emi, total int64, reason, status string) (uuid.UUID, error)
	Loan(ctx context.Context, id uuid.UUID) (LoanView, error)
	LoanForUpdate(ctx context.Context, id uuid.UUID) (LoanView, error)
	Loans(ctx context.Context, sc Scope, status string) ([]LoanView, error)
	Schedule(ctx context.Context, loan uuid.UUID) ([]InstallmentView, error)

	SetLoanSupervisorReview(ctx context.Context, id uuid.UUID, next string, by uuid.UUID, notes string) error
	SetLoanAdminDecision(ctx context.Context, id uuid.UUID, next string, principal int64, tenure int, emi, total int64, by uuid.UUID, notes string) error
	InsertInstalment(ctx context.Context, loan, emp uuid.UUID, no, month, year int, it Installment) error
	MarkLoanDisbursed(ctx context.Context, id uuid.UUID, date string, startMonth, startYear int, emi, total int64) error

	InstalmentForUpdate(ctx context.Context, loan uuid.UUID, no int) (ScheduleRow, error)
	LastInstalment(ctx context.Context, loan uuid.UUID) (LastInstalment, error)
	SkipInstalment(ctx context.Context, loan uuid.UUID, no int) error
	ExtendTenure(ctx context.Context, loan uuid.UUID) error

	HeldByPayroll(ctx context.Context, loan uuid.UUID) (int64, error)
	PendingInstalments(ctx context.Context, loan uuid.UUID) ([]PendingInstalment, error)
	ApplyPrepayment(ctx context.Context, loan uuid.UUID, no int, take int64) error
	// ClosePendingInstalments marks every still-pending instalment of a settled loan as prepaid.
	ClosePendingInstalments(ctx context.Context, loan uuid.UUID) error
	SetLoanOutstanding(ctx context.Context, id uuid.UUID, left int64, status string) error
}

func (s *Service) ListLoanHeads(ctx context.Context, a domain.Actor) (out []LoanHead, err error) {
	out = []LoanHead{}
	err = s.do(ctx, a, "loan head", func(ctx context.Context, tx Tx, _ uuid.UUID) (err error) {
		out, err = tx.LoanHeads(ctx)
		return
	})
	return
}

func (s *Service) SaveLoanHead(ctx context.Context, a domain.Actor, id *uuid.UUID, in LoanHeadInput) (out LoanHead, err error) {
	if in.InterestMeth == "" {
		in.InterestMeth = "REDUCING"
	}
	err = s.do(ctx, a, "loan head", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		if id == nil {
			if in.Code == "" {
				return domerr.Validation(map[string]string{"code": "is required"})
			}
			if out, err = tx.InsertLoanHead(ctx, in); err != nil {
				return err
			}
			return audit(ctx, tx, cid, "LOAN_HEAD_CREATED", "loan_advance_heads", out.ID.String(), nil, out, "")
		}
		prev, err := tx.LoanHeadForUpdate(ctx, *id)
		if noRows(err) {
			return domerr.NotFound("loan or advance head not found")
		} else if err != nil {
			return err
		}
		active := prev.IsActive
		if in.IsActive != nil {
			active = *in.IsActive
		}
		if out, err = tx.UpdateLoanHead(ctx, *id, in, active); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "LOAN_HEAD_UPDATED", "loan_advance_heads", out.ID.String(), prev, out, "")
	})
	return
}

// ApplyLoan lets an active employee apply for a loan or salary advance of an active type.
func (s *Service) ApplyLoan(ctx context.Context, a domain.Actor, in ApplyInput) (out LoanView, err error) {
	err = s.do(ctx, a, "loan", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		emp, err := me(ctx, tx, a)
		if err != nil {
			return err
		}
		e, err := employee(ctx, tx, emp)
		if err != nil {
			return err
		}
		if e.Status != "ACTIVE" {
			return domerr.Conflict("only active employees can apply")
		}
		h, err := tx.LoanHead(ctx, in.HeadID)
		if noRows(err) || (err == nil && !h.IsActive) {
			return domerr.Validation(map[string]string{"head_id": "choose an active loan or advance type"})
		} else if err != nil {
			return err
		}
		errs := map[string]string{}
		if in.Principal > h.MaxAmount {
			errs["principal_paise"] = "exceeds the limit for this type"
		}
		if in.Tenure > h.MaxTenure {
			errs["tenure_months"] = "exceeds the maximum tenure for this type"
		}
		now := s.now()
		months := (now.Year()-e.DOJ.Year())*12 + int(now.Month()) - int(e.DOJ.Month())
		if months < h.MinService {
			errs["head_id"] = "minimum service period not met"
		}
		if len(errs) > 0 {
			return domerr.Validation(errs)
		}
		open, err := tx.OpenLoanCount(ctx, emp, h.ID)
		if err != nil {
			return err
		}
		if open > 0 {
			return domerr.Conflict("an application or running balance already exists for this type")
		}
		status := "PENDING_ADMIN"
		if e.Supervisor != nil {
			status = "PENDING_SUPERVISOR"
		}
		sched := buildSchedule(in.Principal, h.InterestBP, in.Tenure, h.InterestMeth)
		id, err := tx.InsertLoan(ctx, emp, h.ID, in.Principal, h.InterestBP, h.InterestMeth, in.Tenure, sched[0].EMI, totalOf(sched), in.Reason, status)
		if err != nil {
			return err
		}
		if out, err = tx.Loan(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "LOAN_APPLIED", "employee_loans", id.String(), nil, out, "")
	})
	return
}

// ListLoans: mode "mine" (own), "team" (direct reports) or "admin" (all).
func (s *Service) ListLoans(ctx context.Context, a domain.Actor, mode, status string) (out []LoanView, err error) {
	out = []LoanView{}
	err = s.do(ctx, a, "loan", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		sc, err := scopeOf(ctx, tx, a, mode)
		if err != nil {
			return err
		}
		out, err = tx.Loans(ctx, sc, status)
		return err
	})
	return
}

func (s *Service) GetLoan(ctx context.Context, a domain.Actor, id uuid.UUID) (out LoanView, err error) {
	err = s.do(ctx, a, "loan", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		out, err = tx.Loan(ctx, id)
		if noRows(err) {
			return domerr.NotFound("loan not found")
		} else if err != nil {
			return err
		}
		if ok, _, err := canSee(ctx, tx, a, out.EmployeeID); err != nil {
			return err
		} else if !ok {
			return domerr.NotFound("loan not found")
		}
		out.Schedule, err = tx.Schedule(ctx, id)
		if err == nil && out.Status == "DISBURSED" {
			payoff, _ := payoffOn(out.Schedule, s.now())
			out.Payoff = &payoff
		}
		return err
	})
	return
}

func lockLoan(ctx context.Context, tx Tx, id uuid.UUID) (LoanView, error) {
	v, err := tx.LoanForUpdate(ctx, id)
	if noRows(err) {
		return v, domerr.NotFound("loan not found")
	}
	return v, err
}

// SupervisorReviewLoan recommends (to the admin queue) or rejects a direct report's application.
func (s *Service) SupervisorReviewLoan(ctx context.Context, a domain.Actor, id uuid.UUID, in ReviewIn) (out LoanView, err error) {
	err = s.do(ctx, a, "loan", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		prev, err := lockLoan(ctx, tx, id)
		if err != nil {
			return err
		}
		_, sup, err := canSee(ctx, tx, a, prev.EmployeeID)
		if err != nil {
			return err
		}
		if !sup {
			return domerr.NotFound("loan not found")
		}
		if prev.Status != "PENDING_SUPERVISOR" {
			return domerr.Conflict("this application is not waiting for supervisor review")
		}
		if !in.Approve && in.Notes == "" {
			return domerr.Validation(map[string]string{"notes": "required when rejecting"})
		}
		next := "PENDING_ADMIN"
		if !in.Approve {
			next = "REJECTED"
		}
		if err := tx.SetLoanSupervisorReview(ctx, id, next, a.UserID, in.Notes); err != nil {
			return err
		}
		if out, err = tx.Loan(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "LOAN_SUPERVISOR_REVIEWED", "employee_loans", id.String(), map[string]any{"status": prev.Status}, map[string]any{"status": next, "notes": in.Notes}, "")
	})
	return
}

// AdminDecideLoan approves (optionally with a lower amount or other tenure) or rejects.
func (s *Service) AdminDecideLoan(ctx context.Context, a domain.Actor, id uuid.UUID, in AdminLoanDecision) (out LoanView, err error) {
	err = s.do(ctx, a, "loan", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		prev, err := lockLoan(ctx, tx, id)
		if err != nil {
			return err
		}
		if prev.Status != "PENDING_ADMIN" && !(prev.Status == "PENDING_SUPERVISOR" && !in.Approve) {
			return domerr.Conflict("this application is not waiting for admin review")
		}
		if !in.Approve && in.Notes == "" {
			return domerr.Validation(map[string]string{"notes": "required when rejecting"})
		}
		principal, tenure := prev.Principal, prev.Tenure
		if in.Approve {
			if in.Principal != nil {
				principal = *in.Principal
			}
			if in.Tenure != nil {
				tenure = *in.Tenure
			}
			h, err := tx.LoanHead(ctx, prev.HeadID)
			if err != nil {
				return err
			}
			if principal > h.MaxAmount || tenure > h.MaxTenure {
				return domerr.Validation(map[string]string{"principal_paise": "amount or tenure is outside the limits of this type"})
			}
		}
		next := "APPROVED"
		if !in.Approve {
			next = "REJECTED"
		}
		sched := buildSchedule(principal, prev.InterestBP, tenure, prev.InterestMeth)
		if err := tx.SetLoanAdminDecision(ctx, id, next, principal, tenure, sched[0].EMI, totalOf(sched), a.UserID, in.Notes); err != nil {
			return err
		}
		if out, err = tx.Loan(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "LOAN_ADMIN_DECIDED", "employee_loans", id.String(), prev, out, in.Notes)
	})
	return
}

// DisburseLoan records the payout, builds the repayment schedule and makes the loan live.
func (s *Service) DisburseLoan(ctx context.Context, a domain.Actor, id uuid.UUID, in DisburseInput) (out LoanView, err error) {
	err = s.do(ctx, a, "loan", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		prev, err := lockLoan(ctx, tx, id)
		if err != nil {
			return err
		}
		if prev.Status != "APPROVED" {
			return domerr.Conflict("only an approved application can be disbursed")
		}
		d := s.now()
		if in.Date != "" {
			if d, err = time.Parse("2006-01-02", in.Date); err != nil {
				return domerr.Validation(map[string]string{"disbursement_date": "use YYYY-MM-DD"})
			}
		}
		sm, sy := in.StartMonth, in.StartYear
		if sm == 0 || sy == 0 {
			n := time.Date(d.Year(), d.Month()+1, 1, 0, 0, 0, 0, time.UTC)
			sm, sy = int(n.Month()), n.Year()
		}
		sched := buildSchedule(prev.Principal, prev.InterestBP, prev.Tenure, prev.InterestMeth)
		for i, it := range sched {
			m := time.Date(sy, time.Month(sm)+time.Month(i), 1, 0, 0, 0, 0, time.UTC)
			if err := tx.InsertInstalment(ctx, id, prev.EmployeeID, i+1, int(m.Month()), m.Year(), it); err != nil {
				return err
			}
		}
		if err := tx.MarkLoanDisbursed(ctx, id, d.Format("2006-01-02"), sm, sy, sched[0].EMI, totalOf(sched)); err != nil {
			return err
		}
		if out, err = tx.Loan(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "LOAN_DISBURSED", "employee_loans", id.String(), prev, out, "")
	})
	return
}

// SkipInstallment pauses one month's deduction; the instalment is repeated after the last one,
// so the tenure grows by a month and nothing is forgiven.
func (s *Service) SkipInstallment(ctx context.Context, a domain.Actor, id uuid.UUID, no int, in SkipInput) (out LoanView, err error) {
	err = s.do(ctx, a, "loan", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		l, err := lockLoan(ctx, tx, id)
		if err != nil {
			return err
		}
		if l.Status != "DISBURSED" {
			return domerr.Conflict("only a running loan can be paused")
		}
		row, err := tx.InstalmentForUpdate(ctx, id, no)
		if noRows(err) {
			return domerr.NotFound("instalment not found")
		} else if err != nil {
			return err
		}
		if row.Status != "PENDING" || row.Paid > 0 {
			return domerr.Conflict("only an untouched pending instalment can be skipped")
		}
		if row.Reserved > 0 {
			return domerr.Conflict("this instalment is held by an open payroll run")
		}
		last, err := tx.LastInstalment(ctx, id)
		if err != nil {
			return err
		}
		nx := time.Date(last.Year, time.Month(last.Month)+1, 1, 0, 0, 0, 0, time.UTC)
		if err := tx.SkipInstalment(ctx, id, no); err != nil {
			return err
		}
		if err := tx.InsertInstalment(ctx, id, l.EmployeeID, last.No+1, int(nx.Month()), nx.Year(), Installment{Principal: row.Principal, Interest: row.Interest, EMI: row.EMI}); err != nil {
			return err
		}
		if err := tx.ExtendTenure(ctx, id); err != nil {
			return err
		}
		if out, err = tx.Loan(ctx, id); err != nil {
			return err
		}
		if out.Schedule, err = tx.Schedule(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "LOAN_INSTALLMENT_SKIPPED", "employee_loans", id.String(), map[string]any{"installment_no": no}, map[string]any{"new_installment_no": last.No + 1}, in.Reason)
	})
	return
}

// Prepay applies money received outside payroll to the next instalments in order, or closes
// the loan when Foreclose is set: the principal still owed plus interest accrued to today is
// taken (see payoffOn) and interest for later periods is waived.
func (s *Service) Prepay(ctx context.Context, a domain.Actor, id uuid.UUID, in PrepayInput) (out LoanView, err error) {
	err = s.do(ctx, a, "loan", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		l, err := lockLoan(ctx, tx, id)
		if err != nil {
			return err
		}
		if l.Status != "DISBURSED" {
			return domerr.Conflict("only a running loan can be prepaid")
		}
		held, err := tx.HeldByPayroll(ctx, id)
		if err != nil {
			return err
		}
		if held > 0 {
			return domerr.Conflict("an open payroll run holds an instalment of this loan; lock or regenerate it first")
		}
		sched, err := tx.Schedule(ctx, id)
		if err != nil {
			return err
		}
		payoff, take := payoffOn(sched, s.now())
		if in.Foreclose {
			if err := closeLoan(ctx, tx, id, take); err != nil {
				return err
			}
			if out, err = tx.Loan(ctx, id); err != nil {
				return err
			}
			if out.Schedule, err = tx.Schedule(ctx, id); err != nil {
				return err
			}
			return audit(ctx, tx, cid, "LOAN_FORECLOSED", "employee_loans", id.String(), map[string]any{"outstanding_paise": l.Outstanding},
				map[string]any{"outstanding_paise": 0, "paid_paise": payoff, "interest_waived_paise": max(l.Outstanding-payoff, 0)}, in.Note)
		}
		amt := in.AmountPaise
		if amt <= 0 || amt >= payoff {
			return domerr.Validation(map[string]string{"amount_paise": fmt.Sprintf("must be between 1 and less than the payoff amount of Rs %d.%02d; foreclose to settle the loan", payoff/100, payoff%100)})
		}
		ps, err := tx.PendingInstalments(ctx, id)
		if err != nil {
			return err
		}
		rem := amt
		for _, x := range ps {
			if rem == 0 {
				break
			}
			take := x.Left
			if take > rem {
				take = rem
			}
			rem -= take
			if err := tx.ApplyPrepayment(ctx, id, x.No, take); err != nil {
				return err
			}
		}
		left := l.Outstanding - amt
		if err := tx.SetLoanOutstanding(ctx, id, left, "DISBURSED"); err != nil {
			return err
		}
		if out, err = tx.Loan(ctx, id); err != nil {
			return err
		}
		if out.Schedule, err = tx.Schedule(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "LOAN_PREPAID", "employee_loans", id.String(), map[string]any{"outstanding_paise": l.Outstanding}, map[string]any{"outstanding_paise": left, "paid_paise": amt}, in.Note)
	})
	return
}

// closeLoan collects the payoff amounts against their instalments and closes the loan.
func closeLoan(ctx context.Context, tx Tx, id uuid.UUID, take map[int]int64) error {
	for no, amt := range take {
		if err := tx.ApplyPrepayment(ctx, id, no, amt); err != nil {
			return err
		}
	}
	if err := tx.ClosePendingInstalments(ctx, id); err != nil {
		return err
	}
	return tx.SetLoanOutstanding(ctx, id, 0, "CLOSED")
}

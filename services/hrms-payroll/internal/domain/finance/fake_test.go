package finance

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
)

// fakeTx is an in-memory Tx. Only the methods a test exercises are implemented; any other call
// panics on the embedded nil interface, which keeps tests honest about their inputs.
type fakeTx struct {
	Tx

	me        uuid.UUID
	emps      map[uuid.UUID]EmpInfo
	loans     map[uuid.UUID]*LoanView
	claims    map[uuid.UUID]*ClaimView
	advances  map[uuid.UUID]*AdvanceView
	heads     map[uuid.UUID]ExpenseHead
	approvals map[uuid.UUID]int64 // line -> approved
	claimed   map[uuid.UUID]int64 // line -> claimed
	audits    []string
	calls     []string

	// settlement inputs
	held, retro []FnfDue
	fnfEmp      FnfEmployee
	salary      Salary
	basicDA     int64
	notice      *int
	leave       []LeaveBalance
	loanBal     []LoanBalance
	advRec      []RecoveryLine
	uniRec      []RecoveryLine
	fnf         map[uuid.UUID]*FnfView
	fnfStatus   map[uuid.UUID]string
	fnfEmpID    map[uuid.UUID]uuid.UUID
	reports     int
	schedules   map[uuid.UUID][]InstallmentView
}

func newFake() *fakeTx {
	return &fakeTx{
		me: uuid.New(), emps: map[uuid.UUID]EmpInfo{}, loans: map[uuid.UUID]*LoanView{}, claims: map[uuid.UUID]*ClaimView{},
		advances: map[uuid.UUID]*AdvanceView{}, heads: map[uuid.UUID]ExpenseHead{}, approvals: map[uuid.UUID]int64{}, claimed: map[uuid.UUID]int64{},
		fnf: map[uuid.UUID]*FnfView{}, fnfStatus: map[uuid.UUID]string{}, fnfEmpID: map[uuid.UUID]uuid.UUID{},
	}
}

func (f *fakeTx) Audit(_ context.Context, e domain.AuditEntry) error {
	f.audits = append(f.audits, e.Action)
	return nil
}
func (f *fakeTx) EmployeeByUser(context.Context, uuid.UUID) (uuid.UUID, error) { return f.me, nil }
func (f *fakeTx) Employee(_ context.Context, id uuid.UUID) (EmpInfo, error) {
	if e, ok := f.emps[id]; ok {
		return e, nil
	}
	return EmpInfo{}, domain.ErrNoRows
}
func (f *fakeTx) Supervisor(_ context.Context, id uuid.UUID) (*uuid.UUID, error) {
	e, ok := f.emps[id]
	if !ok {
		return nil, domain.ErrNoRows
	}
	return e.Supervisor, nil
}

// ---- loans -----------------------------------------------------------------------------------

func (f *fakeTx) LoanForUpdate(ctx context.Context, id uuid.UUID) (LoanView, error) {
	return f.Loan(ctx, id)
}
func (f *fakeTx) Loan(_ context.Context, id uuid.UUID) (LoanView, error) {
	if l, ok := f.loans[id]; ok {
		return *l, nil
	}
	return LoanView{}, domain.ErrNoRows
}
func (f *fakeTx) SetLoanSupervisorReview(_ context.Context, id uuid.UUID, next string, _ uuid.UUID, _ string) error {
	f.loans[id].Status = next
	return nil
}
func (f *fakeTx) SetLoanAdminDecision(_ context.Context, id uuid.UUID, next string, principal int64, tenure int, emi, total int64, _ uuid.UUID, _ string) error {
	l := f.loans[id]
	l.Status, l.Principal, l.Tenure, l.EMI, l.TotalPayable = next, principal, tenure, emi, total
	return nil
}
func (f *fakeTx) LoanHead(context.Context, uuid.UUID) (LoanHead, error) {
	return LoanHead{MaxAmount: 5_000_000, MaxTenure: 24, IsActive: true}, nil
}

// ---- claims & advances ------------------------------------------------------------------------

func (f *fakeTx) ClaimForUpdate(ctx context.Context, id uuid.UUID) (ClaimView, error) {
	return f.Claim(ctx, id)
}
func (f *fakeTx) Claim(_ context.Context, id uuid.UUID) (ClaimView, error) {
	if c, ok := f.claims[id]; ok {
		return *c, nil
	}
	return ClaimView{}, domain.ErrNoRows
}
func (f *fakeTx) ClaimLines(context.Context, uuid.UUID) ([]ClaimLine, error) { return nil, nil }
func (f *fakeTx) ApproveLine(_ context.Context, _, line uuid.UUID, approved int64) (bool, error) {
	if c, ok := f.claimed[line]; !ok || approved > c {
		return false, nil
	}
	f.approvals[line] = approved
	return true, nil
}
func (f *fakeTx) DefaultApprovals(_ context.Context, _ uuid.UUID, except []uuid.UUID) error {
	skip := map[uuid.UUID]bool{}
	for _, e := range except {
		skip[e] = true
	}
	for id, c := range f.claimed {
		if !skip[id] && f.approvals[id] == 0 {
			f.approvals[id] = c
		}
	}
	return nil
}
func (f *fakeTx) ApprovedTotal(context.Context, uuid.UUID) (t int64, _ error) {
	for _, v := range f.approvals {
		t += v
	}
	return
}
func (f *fakeTx) AdvanceForUpdate(ctx context.Context, id uuid.UUID) (AdvanceView, error) {
	return f.Advance(ctx, id)
}
func (f *fakeTx) Advance(_ context.Context, id uuid.UUID) (AdvanceView, error) {
	if a, ok := f.advances[id]; ok {
		return *a, nil
	}
	return AdvanceView{}, domain.ErrNoRows
}
func (f *fakeTx) AdjustAdvance(_ context.Context, id uuid.UUID, adjusted, balance int64, status string) error {
	a := f.advances[id]
	a.Adjusted += adjusted
	a.Balance, a.Status = balance, status
	return nil
}
func (f *fakeTx) ApproveClaim(_ context.Context, id uuid.UUID, status string, total, adjusted, net int64, _ uuid.UUID, _ string) error {
	c := f.claims[id]
	c.Status, c.Approved, c.Adjusted, c.NetPayable = status, total, adjusted, net
	return nil
}
func (f *fakeTx) RejectClaim(_ context.Context, id uuid.UUID, _ uuid.UUID, _ string) error {
	f.claims[id].Status = "REJECTED"
	return nil
}
func (f *fakeTx) SetClaimSupervisorReview(_ context.Context, id uuid.UUID, next string, total int64, _ uuid.UUID, _ string) error {
	f.claims[id].Status, f.claims[id].Approved = next, total
	return nil
}
func (f *fakeTx) ExpenseHead(_ context.Context, id uuid.UUID) (ExpenseHead, error) {
	if h, ok := f.heads[id]; ok {
		return h, nil
	}
	return ExpenseHead{}, domain.ErrNoRows
}

// ---- settlement -------------------------------------------------------------------------------

func (f *fakeTx) FnfEmployee(context.Context, uuid.UUID) (FnfEmployee, error) { return f.fnfEmp, nil }
func (f *fakeTx) SalaryInForce(context.Context, uuid.UUID, time.Time) (Salary, error) {
	if f.salary.Gross == 0 {
		return Salary{}, domain.ErrNoRows
	}
	return f.salary, nil
}
func (f *fakeTx) BasicDA(context.Context, uuid.UUID) (int64, error) { return f.basicDA, nil }
func (f *fakeTx) NoticeDays(context.Context, uuid.UUID) (int, error) {
	if f.notice == nil {
		return 0, domain.ErrNoRows
	}
	return *f.notice, nil
}
func (f *fakeTx) EncashableLeave(context.Context, uuid.UUID, int) ([]LeaveBalance, error) {
	return f.leave, nil
}
func (f *fakeTx) Schedule(_ context.Context, loan uuid.UUID) ([]InstallmentView, error) {
	return f.schedules[loan], nil
}
func (f *fakeTx) RunningLoans(context.Context, uuid.UUID) ([]LoanBalance, error) {
	return f.loanBal, nil
}
func (f *fakeTx) AdvanceRecoveries(context.Context, uuid.UUID) ([]RecoveryLine, error) {
	return f.advRec, nil
}
func (f *fakeTx) UniformRecoveries(context.Context, uuid.UUID) ([]RecoveryLine, error) {
	return f.uniRec, nil
}
func (f *fakeTx) FnfForUpdate(_ context.Context, id uuid.UUID) (string, uuid.UUID, error) {
	st, ok := f.fnfStatus[id]
	if !ok {
		return "", uuid.Nil, domain.ErrNoRows
	}
	return st, f.fnfEmpID[id], nil
}
func (f *fakeTx) Fnf(_ context.Context, id uuid.UUID) (FnfView, error) {
	if v, ok := f.fnf[id]; ok {
		return *v, nil
	}
	return FnfView{}, domain.ErrNoRows
}
func (f *fakeTx) ActiveReports(context.Context, uuid.UUID) (int, error) { return f.reports, nil }
func (f *fakeTx) CloseRecoveries(context.Context, uuid.UUID) error {
	f.calls = append(f.calls, "close")
	return nil
}
func (f *fakeTx) ExitEmployee(context.Context, uuid.UUID, uuid.UUID, time.Time, string) ([]uuid.UUID, error) {
	f.calls = append(f.calls, "exit")
	return []uuid.UUID{uuid.New()}, nil
}
func (f *fakeTx) CompanyName(context.Context) (string, error) { return "Acme", nil }
func (f *fakeTx) MarkFnfPaid(_ context.Context, id, _ uuid.UUID, _ time.Time, _ string, _ FnfPayInput, _ time.Time) error {
	f.calls = append(f.calls, "paid")
	f.fnf[id].Status = "PAID"
	return nil
}
func (f *fakeTx) ReopenFnfRow(context.Context, uuid.UUID) error             { return nil }
func (f *fakeTx) HeldSalaries(context.Context, uuid.UUID) ([]FnfDue, error) { return f.held, nil }
func (f *fakeTx) RetroDues(context.Context, uuid.UUID) ([]FnfDue, error)    { return f.retro, nil }
func (f *fakeTx) PayDues(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, []uuid.UUID, []uuid.UUID, []uuid.UUID) error {
	f.calls = append(f.calls, "dues")
	return nil
}

type fakeUoW struct{ tx Tx }

func (u fakeUoW) Do(ctx context.Context, _ domain.Actor, _ string, fn func(context.Context, Tx) error) error {
	return fn(ctx, u.tx)
}

package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/finance"
	"github.com/SandeepHemba/HRMS/shared/domain"
)

// FinanceUnitOfWork implements finance.UnitOfWork.
type FinanceUnitOfWork struct{ Store *Store }

var _ finance.UnitOfWork = (*FinanceUnitOfWork)(nil)

// Do runs fn in one tenant transaction, seeding the company's payroll defaults first (as every
// payroll-service unit of work does).
func (u *FinanceUnitOfWork) Do(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx finance.Tx) error) error {
	return u.Store.run(ctx, a, what, true, func(ctx context.Context, b base) error { return fn(ctx, &financeTx{b}) })
}

// financeTx implements finance.Tx over one open tenant transaction.
type financeTx struct{ base }

var _ finance.Tx = (*financeTx)(nil)

func (t *financeTx) Employee(ctx context.Context, id uuid.UUID) (e finance.EmpInfo, err error) {
	err = t.tx.QueryRow(ctx, `SELECT id, supervisor_id, doj, status::text FROM employees WHERE id=$1 AND company_id=$2`, id, t.cid).Scan(&e.ID, &e.Supervisor, &e.DOJ, &e.Status)
	return e, nr(err)
}

func (t *financeTx) Supervisor(ctx context.Context, emp uuid.UUID) (sup *uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `SELECT supervisor_id FROM employees WHERE id=$1 AND company_id=$2`, emp, t.cid).Scan(&sup)
	return sup, nr(err)
}

// ---------------------------------------------------------------------------
// Loan and advance types
// ---------------------------------------------------------------------------

const loanHeadCols = `id, code, name, category, max_amount_paise, max_tenure_months, annual_interest_rate_bps, interest_method, min_service_months, is_active`

func scanLoanHead(r pgx.Row) (h finance.LoanHead, err error) {
	err = r.Scan(&h.ID, &h.Code, &h.Name, &h.Category, &h.MaxAmount, &h.MaxTenure, &h.InterestBP, &h.InterestMeth, &h.MinService, &h.IsActive)
	return
}

func (t *financeTx) LoanHeads(ctx context.Context) ([]finance.LoanHead, error) {
	rows, err := t.tx.Query(ctx, `SELECT `+loanHeadCols+` FROM loan_advance_heads WHERE company_id=$1 ORDER BY category, code`, t.cid)
	return collect(rows, err, scanLoanHead)
}

func (t *financeTx) LoanHead(ctx context.Context, id uuid.UUID) (finance.LoanHead, error) {
	h, err := scanLoanHead(t.tx.QueryRow(ctx, `SELECT `+loanHeadCols+` FROM loan_advance_heads WHERE id=$1 AND company_id=$2`, id, t.cid))
	return h, nr(err)
}

func (t *financeTx) LoanHeadForUpdate(ctx context.Context, id uuid.UUID) (finance.LoanHead, error) {
	h, err := scanLoanHead(t.tx.QueryRow(ctx, `SELECT `+loanHeadCols+` FROM loan_advance_heads WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, t.cid))
	return h, nr(err)
}

func (t *financeTx) InsertLoanHead(ctx context.Context, in finance.LoanHeadInput) (finance.LoanHead, error) {
	return scanLoanHead(t.tx.QueryRow(ctx, `INSERT INTO loan_advance_heads (company_id, code, name, category, max_amount_paise, max_tenure_months, annual_interest_rate_bps, interest_method, min_service_months)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING `+loanHeadCols, t.cid, in.Code, in.Name, in.Category, in.MaxAmount, in.MaxTenure, in.InterestBP, in.InterestMeth, in.MinService))
}

func (t *financeTx) UpdateLoanHead(ctx context.Context, id uuid.UUID, in finance.LoanHeadInput, active bool) (finance.LoanHead, error) {
	return scanLoanHead(t.tx.QueryRow(ctx, `UPDATE loan_advance_heads SET name=$3, category=$4, max_amount_paise=$5, max_tenure_months=$6, annual_interest_rate_bps=$7, interest_method=$8, min_service_months=$9, is_active=$10
		WHERE id=$1 AND company_id=$2 RETURNING `+loanHeadCols, id, t.cid, in.Name, in.Category, in.MaxAmount, in.MaxTenure, in.InterestBP, in.InterestMeth, in.MinService, active))
}

// ---------------------------------------------------------------------------
// Loans
// ---------------------------------------------------------------------------

const loanSelect = `SELECT l.id, l.employee_id, e.emp_code, trim(e.first_name||' '||e.last_name), l.head_id, h.code, h.name, h.category, l.requested_paise, l.principal_paise,
	l.interest_rate_bps, l.interest_method, l.tenure_months, l.emi_amount_paise, l.total_payable_paise, l.outstanding_paise, to_char(l.disbursement_date,'YYYY-MM-DD'),
	l.start_deduction_month::int, l.start_deduction_year::int, l.reason, l.status, l.supervisor_notes, l.admin_notes, to_char(l.created_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"')
	FROM employee_loans l JOIN employees e ON e.id=l.employee_id JOIN loan_advance_heads h ON h.id=l.head_id`

func scanLoan(r pgx.Row) (v finance.LoanView, err error) {
	err = r.Scan(&v.ID, &v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.HeadID, &v.HeadCode, &v.HeadName, &v.Category, &v.Requested, &v.Principal, &v.InterestBP, &v.InterestMeth, &v.Tenure,
		&v.EMI, &v.TotalPayable, &v.Outstanding, &v.Disbursed, &v.StartMonth, &v.StartYear, &v.Reason, &v.Status, &v.SupervisorNote, &v.AdminNote, &v.CreatedAt)
	return
}

func (t *financeTx) OpenLoanCount(ctx context.Context, emp, head uuid.UUID) (n int, err error) {
	err = t.tx.QueryRow(ctx, `SELECT count(*) FROM employee_loans WHERE company_id=$1 AND employee_id=$2 AND head_id=$3 AND status IN ('PENDING_SUPERVISOR','PENDING_ADMIN','APPROVED','DISBURSED')`, t.cid, emp, head).Scan(&n)
	return
}

func (t *financeTx) InsertLoan(ctx context.Context, emp, head uuid.UUID, principal int64, bps int, method string, tenure int, emi, total int64, reason, status string) (id uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `INSERT INTO employee_loans (company_id, employee_id, head_id, requested_paise, principal_paise, interest_rate_bps, interest_method, tenure_months, emi_amount_paise, total_payable_paise, reason, status)
		VALUES ($1,$2,$3,$4,$4,$5,$6,$7,$8,$9,NULLIF($10,''),$11) RETURNING id`, t.cid, emp, head, principal, bps, method, tenure, emi, total, reason, status).Scan(&id)
	return
}

func (t *financeTx) Loan(ctx context.Context, id uuid.UUID) (finance.LoanView, error) {
	v, err := scanLoan(t.tx.QueryRow(ctx, loanSelect+` WHERE l.id=$1 AND l.company_id=$2`, id, t.cid))
	return v, nr(err)
}

func (t *financeTx) LoanForUpdate(ctx context.Context, id uuid.UUID) (finance.LoanView, error) {
	if _, err := t.tx.Exec(ctx, `SELECT 1 FROM employee_loans WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, t.cid); err != nil {
		return finance.LoanView{}, err
	}
	return t.Loan(ctx, id)
}

func (t *financeTx) Loans(ctx context.Context, sc finance.Scope, status string) ([]finance.LoanView, error) {
	where, args := ` WHERE l.company_id=$1`, []any{t.cid}
	if sc.Mode != "admin" {
		args = append(args, sc.Me)
		if sc.Mode == "mine" {
			where += ` AND l.employee_id=$2`
		} else {
			where += ` AND e.supervisor_id=$2`
		}
	}
	if status != "" {
		args = append(args, status)
		where += ` AND l.status=$` + itoa(len(args))
	}
	rows, err := t.tx.Query(ctx, loanSelect+where+` ORDER BY l.created_at DESC LIMIT 500`, args...)
	return collect(rows, err, scanLoan)
}

func (t *financeTx) Schedule(ctx context.Context, loan uuid.UUID) ([]finance.InstallmentView, error) {
	rows, err := t.tx.Query(ctx, `SELECT installment_no, due_month, due_year, principal_component_paise, interest_component_paise, emi_paise, paid_paise, status FROM loan_repayment_schedule WHERE loan_id=$1 ORDER BY due_year, due_month, installment_no`, loan)
	return collect(rows, err, func(r pgx.Row) (i finance.InstallmentView, err error) {
		err = r.Scan(&i.No, &i.Month, &i.Year, &i.Principal, &i.Interest, &i.EMI, &i.Paid, &i.Status)
		return
	})
}

func (t *financeTx) SetLoanSupervisorReview(ctx context.Context, id uuid.UUID, next string, by uuid.UUID, notes string) error {
	_, err := t.tx.Exec(ctx, `UPDATE employee_loans SET status=$3, supervisor_reviewed_by=$4, supervisor_reviewed_at=now(), supervisor_notes=NULLIF($5,'') WHERE id=$1 AND company_id=$2`, id, t.cid, next, by, notes)
	return err
}

func (t *financeTx) SetLoanAdminDecision(ctx context.Context, id uuid.UUID, next string, principal int64, tenure int, emi, total int64, by uuid.UUID, notes string) error {
	_, err := t.tx.Exec(ctx, `UPDATE employee_loans SET status=$3, principal_paise=$4, tenure_months=$5, emi_amount_paise=$6, total_payable_paise=$7, admin_reviewed_by=$8, admin_reviewed_at=now(), admin_notes=NULLIF($9,'') WHERE id=$1 AND company_id=$2`,
		id, t.cid, next, principal, tenure, emi, total, by, notes)
	return err
}

func (t *financeTx) InsertInstalment(ctx context.Context, loan, emp uuid.UUID, no, month, year int, it finance.Installment) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO loan_repayment_schedule (company_id, loan_id, employee_id, installment_no, due_month, due_year, principal_component_paise, interest_component_paise, emi_paise)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, t.cid, loan, emp, no, month, year, it.Principal, it.Interest, it.EMI)
	return err
}

func (t *financeTx) MarkLoanDisbursed(ctx context.Context, id uuid.UUID, date string, sm, sy int, emi, total int64) error {
	_, err := t.tx.Exec(ctx, `UPDATE employee_loans SET status='DISBURSED', disbursement_date=$3, start_deduction_month=$4, start_deduction_year=$5, emi_amount_paise=$6, total_payable_paise=$7, outstanding_paise=$7 WHERE id=$1 AND company_id=$2`,
		id, t.cid, date, sm, sy, emi, total)
	return err
}

func (t *financeTx) InstalmentForUpdate(ctx context.Context, loan uuid.UUID, no int) (r finance.ScheduleRow, err error) {
	err = t.tx.QueryRow(ctx, `SELECT principal_component_paise, interest_component_paise, emi_paise, paid_paise, reserved_paise, status FROM loan_repayment_schedule WHERE loan_id=$1 AND installment_no=$2 FOR UPDATE`, loan, no).
		Scan(&r.Principal, &r.Interest, &r.EMI, &r.Paid, &r.Reserved, &r.Status)
	return r, nr(err)
}

func (t *financeTx) LastInstalment(ctx context.Context, loan uuid.UUID) (l finance.LastInstalment, err error) {
	err = t.tx.QueryRow(ctx, `SELECT due_month, due_year, installment_no FROM loan_repayment_schedule WHERE loan_id=$1 ORDER BY due_year DESC, due_month DESC, installment_no DESC LIMIT 1`, loan).Scan(&l.Month, &l.Year, &l.No)
	return
}

func (t *financeTx) SkipInstalment(ctx context.Context, loan uuid.UUID, no int) error {
	_, err := t.tx.Exec(ctx, `UPDATE loan_repayment_schedule SET status='SKIPPED' WHERE loan_id=$1 AND installment_no=$2`, loan, no)
	return err
}

func (t *financeTx) ExtendTenure(ctx context.Context, loan uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `UPDATE employee_loans SET tenure_months = tenure_months + 1 WHERE id=$1`, loan)
	return err
}

func (t *financeTx) HeldByPayroll(ctx context.Context, loan uuid.UUID) (held int64, err error) {
	err = t.tx.QueryRow(ctx, `SELECT COALESCE(sum(reserved_paise),0) FROM loan_repayment_schedule WHERE loan_id=$1`, loan).Scan(&held)
	return
}

func (t *financeTx) PendingInstalments(ctx context.Context, loan uuid.UUID) ([]finance.PendingInstalment, error) {
	rows, err := t.tx.Query(ctx, `SELECT installment_no, emi_paise - paid_paise FROM loan_repayment_schedule WHERE loan_id=$1 AND status='PENDING' ORDER BY due_year, due_month, installment_no FOR UPDATE`, loan)
	return collect(rows, err, func(r pgx.Row) (x finance.PendingInstalment, err error) {
		err = r.Scan(&x.No, &x.Left)
		return
	})
}

func (t *financeTx) ApplyPrepayment(ctx context.Context, loan uuid.UUID, no int, take int64) error {
	_, err := t.tx.Exec(ctx, `UPDATE loan_repayment_schedule SET paid_paise = paid_paise + $3, status = CASE WHEN paid_paise + $3 >= emi_paise THEN 'PREPAID' ELSE 'PENDING' END WHERE loan_id=$1 AND installment_no=$2`, loan, no, take)
	return err
}

func (t *financeTx) ClosePendingInstalments(ctx context.Context, loan uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `UPDATE loan_repayment_schedule SET status='PREPAID' WHERE company_id=$1 AND loan_id=$2 AND status='PENDING'`, t.cid, loan)
	return err
}

func (t *financeTx) SetLoanOutstanding(ctx context.Context, id uuid.UUID, left int64, status string) error {
	_, err := t.tx.Exec(ctx, `UPDATE employee_loans SET outstanding_paise=$3, status=$4, closed_at = CASE WHEN $4='CLOSED' THEN now() END WHERE id=$1 AND company_id=$2`, id, t.cid, left, status)
	return err
}

// ---------------------------------------------------------------------------
// Program advances
// ---------------------------------------------------------------------------

const advSelect = `SELECT a.id, a.employee_id, e.emp_code, trim(e.first_name||' '||e.last_name), a.program_name, a.purpose, a.requested_paise, a.approved_paise, a.adjusted_paise, a.balance_paise,
	a.status, a.settlement_mode, a.payment_ref, a.supervisor_notes, a.admin_notes, to_char(a.created_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"')
	FROM program_advances a JOIN employees e ON e.id=a.employee_id`

func scanAdv(r pgx.Row) (v finance.AdvanceView, err error) {
	err = r.Scan(&v.ID, &v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.Program, &v.Purpose, &v.Requested, &v.Approved, &v.Adjusted, &v.Balance, &v.Status, &v.Mode, &v.PaymentRef, &v.SupNotes, &v.AdminNotes, &v.CreatedAt)
	return
}

func (t *financeTx) InsertAdvance(ctx context.Context, emp uuid.UUID, program, purpose string, requested int64, status string) (id uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `INSERT INTO program_advances (company_id, employee_id, program_name, purpose, requested_paise, status) VALUES ($1,$2,$3,NULLIF($4,''),$5,$6) RETURNING id`,
		t.cid, emp, program, purpose, requested, status).Scan(&id)
	return
}

func (t *financeTx) Advance(ctx context.Context, id uuid.UUID) (finance.AdvanceView, error) {
	v, err := scanAdv(t.tx.QueryRow(ctx, advSelect+` WHERE a.id=$1 AND a.company_id=$2`, id, t.cid))
	return v, nr(err)
}

func (t *financeTx) AdvanceForUpdate(ctx context.Context, id uuid.UUID) (finance.AdvanceView, error) {
	if _, err := t.tx.Exec(ctx, `SELECT 1 FROM program_advances WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, t.cid); err != nil {
		return finance.AdvanceView{}, err
	}
	return t.Advance(ctx, id)
}

func (t *financeTx) Advances(ctx context.Context, sc finance.Scope, status string) ([]finance.AdvanceView, error) {
	args := []any{t.cid}
	w := ""
	if sc.Mode != "admin" {
		args = append(args, sc.Me)
		if sc.Mode == "mine" {
			w = ` AND a.employee_id=$2`
		} else {
			w = ` AND e.supervisor_id=$2`
		}
	}
	if sc.Project != nil {
		args = append(args, *sc.Project)
		w += ` AND e.project_id=$` + itoa(len(args))
	}
	if status != "" {
		args = append(args, status)
		w += ` AND a.status=$` + itoa(len(args))
	}
	rows, err := t.tx.Query(ctx, advSelect+` WHERE a.company_id=$1`+w+` ORDER BY a.created_at DESC LIMIT 500`, args...)
	return collect(rows, err, scanAdv)
}

func (t *financeTx) SetAdvanceSupervisorReview(ctx context.Context, id uuid.UUID, next string, by uuid.UUID, notes string) error {
	_, err := t.tx.Exec(ctx, `UPDATE program_advances SET status=$3, supervisor_reviewed_by=$4, supervisor_reviewed_at=now(), supervisor_notes=NULLIF($5,'') WHERE id=$1 AND company_id=$2`, id, t.cid, next, by, notes)
	return err
}

func (t *financeTx) DisburseAdvance(ctx context.Context, id uuid.UUID, amount int64, date, ref string, by uuid.UUID, notes string) error {
	_, err := t.tx.Exec(ctx, `UPDATE program_advances SET status='DISBURSED', approved_paise=$3, balance_paise=$3, disbursed_at=$4, payment_ref=NULLIF($5,''), admin_reviewed_by=$6, admin_reviewed_at=now(), admin_notes=NULLIF($7,'') WHERE id=$1 AND company_id=$2`,
		id, t.cid, amount, date, ref, by, notes)
	return err
}

func (t *financeTx) RejectAdvance(ctx context.Context, id, by uuid.UUID, notes string) error {
	_, err := t.tx.Exec(ctx, `UPDATE program_advances SET status='REJECTED', admin_reviewed_by=$3, admin_reviewed_at=now(), admin_notes=NULLIF($4,'') WHERE id=$1 AND company_id=$2`, id, t.cid, by, notes)
	return err
}

func (t *financeTx) QueueRecovery(ctx context.Context, emp uuid.UUID, sourceType string, source uuid.UUID, amount int64, note string) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO finance_recoveries (company_id, employee_id, source_type, source_id, amount_paise, note) VALUES ($1,$2,$3,$4,$5,NULLIF($6,''))`, t.cid, emp, sourceType, source, amount, note)
	return err
}

func (t *financeTx) SettleAdvanceRow(ctx context.Context, id uuid.UUID, mode string) error {
	_, err := t.tx.Exec(ctx, `UPDATE program_advances SET status='SETTLED', balance_paise=0, settlement_mode=$3, settled_at=now() WHERE id=$1 AND company_id=$2`, id, t.cid, mode)
	return err
}

func (t *financeTx) AdjustAdvance(ctx context.Context, id uuid.UUID, adjusted, balance int64, status string) error {
	_, err := t.tx.Exec(ctx, `UPDATE program_advances SET adjusted_paise = adjusted_paise + $3, balance_paise=$4, status=$5, settled_at = CASE WHEN $5='SETTLED' THEN now() ELSE settled_at END WHERE id=$1 AND company_id=$2`, id, t.cid, adjusted, balance, status)
	return err
}

func (t *financeTx) AdvanceStatusOf(ctx context.Context, id, emp uuid.UUID) (st string, err error) {
	err = t.tx.QueryRow(ctx, `SELECT status FROM program_advances WHERE id=$1 AND company_id=$2 AND employee_id=$3`, id, t.cid, emp).Scan(&st)
	return st, nr(err)
}

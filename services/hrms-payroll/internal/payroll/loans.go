package payroll

import (
	"context"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// ---- EMI maths (integer paise; rational arithmetic only inside the reducing-balance formula) ----

type installment struct{ Principal, Interest, EMI int64 }

func roundRat(r *big.Rat) int64 { // half-up to the nearest integer
	n, d := new(big.Int).Set(r.Num()), r.Denom()
	n.Mul(n, big.NewInt(2))
	n.Add(n, d)
	d2 := new(big.Int).Mul(d, big.NewInt(2))
	return n.Div(n, d2).Int64()
}

// buildSchedule returns one entry per month. FLAT charges interest on the full principal for
// the whole tenure; REDUCING charges it on the outstanding balance. The last instalment absorbs
// rounding so the principal components always sum to the principal.
func buildSchedule(principal int64, bps, months int, method string) []installment {
	out := make([]installment, 0, months)
	if months < 1 || principal < 1 {
		return out
	}
	switch {
	case bps == 0:
		per := principal / int64(months)
		for i := 0; i < months; i++ {
			p := per
			if i == months-1 {
				p = principal - per*int64(months-1)
			}
			out = append(out, installment{p, 0, p})
		}
	case method == "FLAT":
		totalInt := roundRat(new(big.Rat).SetFrac(big.NewInt(principal*int64(bps)*int64(months)), big.NewInt(10000*12)))
		pp, ip := principal/int64(months), totalInt/int64(months)
		for i := 0; i < months; i++ {
			p, in := pp, ip
			if i == months-1 {
				p, in = principal-pp*int64(months-1), totalInt-ip*int64(months-1)
			}
			out = append(out, installment{p, in, p + in})
		}
	default:
		r := new(big.Rat).SetFrac(big.NewInt(int64(bps)), big.NewInt(10000*12))
		pow := big.NewRat(1, 1)
		onePlus := new(big.Rat).Add(big.NewRat(1, 1), r)
		for i := 0; i < months; i++ {
			pow.Mul(pow, onePlus)
		}
		// emi = P*r*pow / (pow-1)
		num := new(big.Rat).Mul(new(big.Rat).Mul(big.NewRat(principal, 1), r), pow)
		emi := roundRat(num.Quo(num, new(big.Rat).Sub(pow, big.NewRat(1, 1))))
		bal := principal
		for i := 0; i < months; i++ {
			in := roundRat(new(big.Rat).Mul(big.NewRat(bal, 1), r))
			p := emi - in
			if i == months-1 || p > bal {
				p = bal
			}
			if p < 0 {
				p = 0
			}
			out = append(out, installment{p, in, p + in})
			bal -= p
		}
	}
	return out
}

func totalOf(s []installment) (t int64) {
	for _, i := range s {
		t += i.EMI
	}
	return
}

// ---- heads ----

type LoanHead struct {
	ID           uuid.UUID `json:"id"`
	Code         string    `json:"code"`
	Name         string    `json:"name"`
	Category     string    `json:"category"`
	MaxAmount    int64     `json:"max_amount_paise"`
	MaxTenure    int       `json:"max_tenure_months"`
	InterestBP   int       `json:"annual_interest_rate_bps"`
	InterestMeth string    `json:"interest_method"`
	MinService   int       `json:"min_service_months"`
	IsActive     bool      `json:"is_active"`
}
type LoanHeadInput struct {
	Code         string `json:"code" binding:"omitempty,max=20"`
	Name         string `json:"name" binding:"required,max=80"`
	Category     string `json:"category" binding:"required,oneof=LOAN SALARY_ADVANCE"`
	MaxAmount    int64  `json:"max_amount_paise" binding:"required,min=1,max=10000000000"`
	MaxTenure    int    `json:"max_tenure_months" binding:"required,min=1,max=120"`
	InterestBP   int    `json:"annual_interest_rate_bps" binding:"min=0,max=6000"`
	InterestMeth string `json:"interest_method" binding:"omitempty,oneof=FLAT REDUCING"`
	MinService   int    `json:"min_service_months" binding:"min=0"`
	IsActive     *bool  `json:"is_active"`
}

const loanHeadCols = `id, code, name, category, max_amount_paise, max_tenure_months, annual_interest_rate_bps, interest_method, min_service_months, is_active`

func scanLoanHead(r pgx.Row) (h LoanHead, err error) {
	err = r.Scan(&h.ID, &h.Code, &h.Name, &h.Category, &h.MaxAmount, &h.MaxTenure, &h.InterestBP, &h.InterestMeth, &h.MinService, &h.IsActive)
	return
}

func (s *Service) ListLoanHeads(ctx context.Context, p middleware.Principal) (out []LoanHead, err error) {
	out = []LoanHead{}
	err = s.tx(ctx, p, "loan head", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		rows, err := tx.Query(ctx, `SELECT `+loanHeadCols+` FROM loan_advance_heads WHERE company_id=$1 ORDER BY category, code`, cid)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			h, err := scanLoanHead(rows)
			if err != nil {
				return err
			}
			out = append(out, h)
		}
		return rows.Err()
	})
	return
}

func (s *Service) SaveLoanHead(ctx context.Context, p middleware.Principal, id *uuid.UUID, in LoanHeadInput) (out LoanHead, err error) {
	if in.InterestMeth == "" {
		in.InterestMeth = "REDUCING"
	}
	err = s.tx(ctx, p, "loan head", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		if id == nil {
			if in.Code == "" {
				return httpx.Validation(map[string]string{"code": "is required"})
			}
			out, err = scanLoanHead(tx.QueryRow(ctx, `INSERT INTO loan_advance_heads (company_id, code, name, category, max_amount_paise, max_tenure_months, annual_interest_rate_bps, interest_method, min_service_months)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING `+loanHeadCols, cid, in.Code, in.Name, in.Category, in.MaxAmount, in.MaxTenure, in.InterestBP, in.InterestMeth, in.MinService))
			if err != nil {
				return err
			}
			return auditLog(ctx, q, cid, "LOAN_HEAD_CREATED", "loan_advance_heads", out.ID.String(), nil, out, "")
		}
		prev, err := scanLoanHead(tx.QueryRow(ctx, `SELECT `+loanHeadCols+` FROM loan_advance_heads WHERE id=$1 AND company_id=$2 FOR UPDATE`, *id, cid))
		if err == pgx.ErrNoRows {
			return httpx.NotFound("loan or advance head not found")
		} else if err != nil {
			return err
		}
		active := prev.IsActive
		if in.IsActive != nil {
			active = *in.IsActive
		}
		out, err = scanLoanHead(tx.QueryRow(ctx, `UPDATE loan_advance_heads SET name=$3, category=$4, max_amount_paise=$5, max_tenure_months=$6, annual_interest_rate_bps=$7, interest_method=$8, min_service_months=$9, is_active=$10
			WHERE id=$1 AND company_id=$2 RETURNING `+loanHeadCols, *id, cid, in.Name, in.Category, in.MaxAmount, in.MaxTenure, in.InterestBP, in.InterestMeth, in.MinService, active))
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "LOAN_HEAD_UPDATED", "loan_advance_heads", out.ID.String(), prev, out, "")
	})
	return
}

// ---- loans ----

type InstallmentView struct {
	No        int    `json:"installment_no"`
	Month     int    `json:"due_month"`
	Year      int    `json:"due_year"`
	Principal int64  `json:"principal_component_paise"`
	Interest  int64  `json:"interest_component_paise"`
	EMI       int64  `json:"emi_paise"`
	Paid      int64  `json:"paid_paise"`
	Status    string `json:"status"`
}

type LoanView struct {
	ID             uuid.UUID         `json:"id"`
	EmployeeID     uuid.UUID         `json:"employee_id"`
	EmpCode        string            `json:"emp_code"`
	EmployeeName   string            `json:"employee_name"`
	HeadID         uuid.UUID         `json:"head_id"`
	HeadCode       string            `json:"head_code"`
	HeadName       string            `json:"head_name"`
	Category       string            `json:"category"`
	Requested      int64             `json:"requested_paise"`
	Principal      int64             `json:"principal_paise"`
	InterestBP     int               `json:"interest_rate_bps"`
	InterestMeth   string            `json:"interest_method"`
	Tenure         int               `json:"tenure_months"`
	EMI            int64             `json:"emi_amount_paise"`
	TotalPayable   int64             `json:"total_payable_paise"`
	Outstanding    int64             `json:"outstanding_paise"`
	Disbursed      *string           `json:"disbursement_date"`
	StartMonth     *int              `json:"start_deduction_month"`
	StartYear      *int              `json:"start_deduction_year"`
	Reason         *string           `json:"reason"`
	Status         string            `json:"status"`
	SupervisorNote *string           `json:"supervisor_notes"`
	AdminNote      *string           `json:"admin_notes"`
	CreatedAt      string            `json:"created_at"`
	Schedule       []InstallmentView `json:"schedule,omitempty"`
}

const loanSelect = `SELECT l.id, l.employee_id, e.emp_code, trim(e.first_name||' '||e.last_name), l.head_id, h.code, h.name, h.category, l.requested_paise, l.principal_paise,
	l.interest_rate_bps, l.interest_method, l.tenure_months, l.emi_amount_paise, l.total_payable_paise, l.outstanding_paise, to_char(l.disbursement_date,'YYYY-MM-DD'),
	l.start_deduction_month::int, l.start_deduction_year::int, l.reason, l.status, l.supervisor_notes, l.admin_notes, to_char(l.created_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"')
	FROM employee_loans l JOIN employees e ON e.id=l.employee_id JOIN loan_advance_heads h ON h.id=l.head_id`

func scanLoan(r pgx.Row) (v LoanView, err error) {
	err = r.Scan(&v.ID, &v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.HeadID, &v.HeadCode, &v.HeadName, &v.Category, &v.Requested, &v.Principal, &v.InterestBP, &v.InterestMeth, &v.Tenure,
		&v.EMI, &v.TotalPayable, &v.Outstanding, &v.Disbursed, &v.StartMonth, &v.StartYear, &v.Reason, &v.Status, &v.SupervisorNote, &v.AdminNote, &v.CreatedAt)
	return
}

type ApplyInput struct {
	HeadID    uuid.UUID `json:"head_id" binding:"required"`
	Principal int64     `json:"principal_paise" binding:"required,min=1,max=10000000000"`
	Tenure    int       `json:"tenure_months" binding:"required,min=1,max=120"`
	Reason    string    `json:"reason" binding:"max=300"`
}

// empInfo is what the approval flows need to know about an employee.
type empInfo struct {
	ID         uuid.UUID
	Supervisor *uuid.UUID
	DOJ        time.Time
	Status     string
}

func loadEmp(ctx context.Context, tx pgx.Tx, cid, id uuid.UUID) (e empInfo, err error) {
	err = tx.QueryRow(ctx, `SELECT id, supervisor_id, doj, status::text FROM employees WHERE id=$1 AND company_id=$2`, id, cid).Scan(&e.ID, &e.Supervisor, &e.DOJ, &e.Status)
	if err == pgx.ErrNoRows {
		return e, httpx.NotFound("employee not found")
	}
	return
}

func (s *Service) ApplyLoan(ctx context.Context, p middleware.Principal, in ApplyInput) (out LoanView, err error) {
	err = s.tx(ctx, p, "loan", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		me, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		e, err := loadEmp(ctx, tx, cid, me)
		if err != nil {
			return err
		}
		if e.Status != "ACTIVE" {
			return httpx.Conflict("only active employees can apply")
		}
		h, err := scanLoanHead(tx.QueryRow(ctx, `SELECT `+loanHeadCols+` FROM loan_advance_heads WHERE id=$1 AND company_id=$2`, in.HeadID, cid))
		if err == pgx.ErrNoRows || (err == nil && !h.IsActive) {
			return httpx.Validation(map[string]string{"head_id": "choose an active loan or advance type"})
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
			return httpx.Validation(errs)
		}
		var open int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM employee_loans WHERE company_id=$1 AND employee_id=$2 AND head_id=$3 AND status IN ('PENDING_SUPERVISOR','PENDING_ADMIN','APPROVED','DISBURSED')`, cid, me, h.ID).Scan(&open); err != nil {
			return err
		}
		if open > 0 {
			return httpx.Conflict("an application or running balance already exists for this type")
		}
		status := "PENDING_ADMIN"
		if e.Supervisor != nil {
			status = "PENDING_SUPERVISOR"
		}
		sched := buildSchedule(in.Principal, h.InterestBP, in.Tenure, h.InterestMeth)
		var id uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO employee_loans (company_id, employee_id, head_id, requested_paise, principal_paise, interest_rate_bps, interest_method, tenure_months, emi_amount_paise, total_payable_paise, reason, status)
			VALUES ($1,$2,$3,$4,$4,$5,$6,$7,$8,$9,NULLIF($10,''),$11) RETURNING id`, cid, me, h.ID, in.Principal, h.InterestBP, h.InterestMeth, in.Tenure, sched[0].EMI, totalOf(sched), in.Reason, status).Scan(&id); err != nil {
			return err
		}
		out, err = scanLoan(tx.QueryRow(ctx, loanSelect+` WHERE l.id=$1`, id))
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "LOAN_APPLIED", "employee_loans", id.String(), nil, out, "")
	})
	return
}

// ListLoans: mode "mine" (own), "team" (direct reports) or "admin" (all).
func (s *Service) ListLoans(ctx context.Context, p middleware.Principal, mode, status string) (out []LoanView, err error) {
	out = []LoanView{}
	err = s.tx(ctx, p, "loan", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		where, args := ` WHERE l.company_id=$1`, []any{cid}
		if mode != "admin" {
			me, err := employeeOf(ctx, tx, p)
			if err != nil {
				return err
			}
			args = append(args, me)
			if mode == "mine" {
				where += ` AND l.employee_id=$2`
			} else {
				where += ` AND e.supervisor_id=$2`
			}
		}
		if status != "" {
			args = append(args, status)
			where += ` AND l.status=$` + itoa(len(args))
		}
		rows, err := tx.Query(ctx, loanSelect+where+` ORDER BY l.created_at DESC LIMIT 500`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v, err := scanLoan(rows)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

// canSee reports whether the principal may read/act on an employee's records, and whether
// they are that employee's supervisor.
func canSee(ctx context.Context, tx pgx.Tx, cid uuid.UUID, p middleware.Principal, emp uuid.UUID) (ok, supervisor bool, err error) {
	if p.Role == "COMPANY_ADMIN" {
		return true, false, nil
	}
	me, err := employeeOf(ctx, tx, p)
	if err != nil {
		return false, false, err
	}
	if me == emp {
		return true, false, nil
	}
	var sup *uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT supervisor_id FROM employees WHERE id=$1 AND company_id=$2`, emp, cid).Scan(&sup); err != nil && err != pgx.ErrNoRows {
		return false, false, err
	}
	if sup != nil && *sup == me && p.Role == "SUPERVISOR" {
		return true, true, nil
	}
	return false, false, nil
}

func loadSchedule(ctx context.Context, tx pgx.Tx, loan uuid.UUID) ([]InstallmentView, error) {
	rows, err := tx.Query(ctx, `SELECT installment_no, due_month, due_year, principal_component_paise, interest_component_paise, emi_paise, paid_paise, status FROM loan_repayment_schedule WHERE loan_id=$1 ORDER BY due_year, due_month, installment_no`, loan)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []InstallmentView{}
	for rows.Next() {
		var i InstallmentView
		if err := rows.Scan(&i.No, &i.Month, &i.Year, &i.Principal, &i.Interest, &i.EMI, &i.Paid, &i.Status); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (s *Service) GetLoan(ctx context.Context, p middleware.Principal, id uuid.UUID) (out LoanView, err error) {
	err = s.tx(ctx, p, "loan", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		out, err = scanLoan(tx.QueryRow(ctx, loanSelect+` WHERE l.id=$1 AND l.company_id=$2`, id, cid))
		if err == pgx.ErrNoRows {
			return httpx.NotFound("loan not found")
		} else if err != nil {
			return err
		}
		if ok, _, err := canSee(ctx, tx, cid, p, out.EmployeeID); err != nil {
			return err
		} else if !ok {
			return httpx.NotFound("loan not found")
		}
		out.Schedule, err = loadSchedule(ctx, tx, id)
		return err
	})
	return
}

type ReviewIn struct {
	Approve bool   `json:"approve"`
	Notes   string `json:"notes" binding:"max=300"`
}

// SupervisorReviewLoan recommends (to the admin queue) or rejects a direct report's application.
func (s *Service) SupervisorReviewLoan(ctx context.Context, p middleware.Principal, id uuid.UUID, in ReviewIn) (out LoanView, err error) {
	err = s.tx(ctx, p, "loan", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		prev, err := lockLoan(ctx, tx, cid, id)
		if err != nil {
			return err
		}
		_, sup, err := canSee(ctx, tx, cid, p, prev.EmployeeID)
		if err != nil {
			return err
		}
		if !sup {
			return httpx.NotFound("loan not found")
		}
		if prev.Status != "PENDING_SUPERVISOR" {
			return httpx.Conflict("this application is not waiting for supervisor review")
		}
		if !in.Approve && in.Notes == "" {
			return httpx.Validation(map[string]string{"notes": "required when rejecting"})
		}
		next := "PENDING_ADMIN"
		if !in.Approve {
			next = "REJECTED"
		}
		if _, err := tx.Exec(ctx, `UPDATE employee_loans SET status=$3, supervisor_reviewed_by=$4, supervisor_reviewed_at=now(), supervisor_notes=NULLIF($5,'') WHERE id=$1 AND company_id=$2`, id, cid, next, p.UserID, in.Notes); err != nil {
			return err
		}
		out, err = scanLoan(tx.QueryRow(ctx, loanSelect+` WHERE l.id=$1`, id))
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "LOAN_SUPERVISOR_REVIEWED", "employee_loans", id.String(), map[string]any{"status": prev.Status}, map[string]any{"status": next, "notes": in.Notes}, "")
	})
	return
}

func lockLoan(ctx context.Context, tx pgx.Tx, cid, id uuid.UUID) (v LoanView, err error) {
	if _, err = tx.Exec(ctx, `SELECT 1 FROM employee_loans WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, cid); err != nil {
		return
	}
	v, err = scanLoan(tx.QueryRow(ctx, loanSelect+` WHERE l.id=$1 AND l.company_id=$2`, id, cid))
	if err == pgx.ErrNoRows {
		err = httpx.NotFound("loan not found")
	}
	return
}

type AdminLoanDecision struct {
	Approve   bool   `json:"approve"`
	Principal *int64 `json:"principal_paise" binding:"omitempty,min=1,max=10000000000"`
	Tenure    *int   `json:"tenure_months" binding:"omitempty,min=1,max=120"`
	Notes     string `json:"notes" binding:"max=300"`
}

// AdminDecideLoan approves (optionally with a lower amount or other tenure) or rejects.
func (s *Service) AdminDecideLoan(ctx context.Context, p middleware.Principal, id uuid.UUID, in AdminLoanDecision) (out LoanView, err error) {
	err = s.tx(ctx, p, "loan", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		prev, err := lockLoan(ctx, tx, cid, id)
		if err != nil {
			return err
		}
		if prev.Status != "PENDING_ADMIN" && !(prev.Status == "PENDING_SUPERVISOR" && !in.Approve) {
			return httpx.Conflict("this application is not waiting for admin review")
		}
		if !in.Approve && in.Notes == "" {
			return httpx.Validation(map[string]string{"notes": "required when rejecting"})
		}
		principal, tenure := prev.Principal, prev.Tenure
		if in.Approve {
			if in.Principal != nil {
				principal = *in.Principal
			}
			if in.Tenure != nil {
				tenure = *in.Tenure
			}
			var maxAmt int64
			var maxTen int
			if err := tx.QueryRow(ctx, `SELECT max_amount_paise, max_tenure_months FROM loan_advance_heads WHERE id=$1`, prev.HeadID).Scan(&maxAmt, &maxTen); err != nil {
				return err
			}
			if principal > maxAmt || tenure > maxTen {
				return httpx.Validation(map[string]string{"principal_paise": "amount or tenure is outside the limits of this type"})
			}
		}
		next := "APPROVED"
		if !in.Approve {
			next = "REJECTED"
		}
		sched := buildSchedule(principal, prev.InterestBP, tenure, prev.InterestMeth)
		if _, err := tx.Exec(ctx, `UPDATE employee_loans SET status=$3, principal_paise=$4, tenure_months=$5, emi_amount_paise=$6, total_payable_paise=$7, admin_reviewed_by=$8, admin_reviewed_at=now(), admin_notes=NULLIF($9,'') WHERE id=$1 AND company_id=$2`,
			id, cid, next, principal, tenure, sched[0].EMI, totalOf(sched), p.UserID, in.Notes); err != nil {
			return err
		}
		out, err = scanLoan(tx.QueryRow(ctx, loanSelect+` WHERE l.id=$1`, id))
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "LOAN_ADMIN_DECIDED", "employee_loans", id.String(), prev, out, in.Notes)
	})
	return
}

type DisburseInput struct {
	Date       string `json:"disbursement_date"`
	StartMonth int    `json:"start_deduction_month" binding:"omitempty,min=1,max=12"`
	StartYear  int    `json:"start_deduction_year" binding:"omitempty,min=2000,max=2100"`
}

// DisburseLoan records the payout, builds the repayment schedule and makes the loan live.
func (s *Service) DisburseLoan(ctx context.Context, p middleware.Principal, id uuid.UUID, in DisburseInput) (out LoanView, err error) {
	err = s.tx(ctx, p, "loan", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		prev, err := lockLoan(ctx, tx, cid, id)
		if err != nil {
			return err
		}
		if prev.Status != "APPROVED" {
			return httpx.Conflict("only an approved application can be disbursed")
		}
		d := s.now()
		if in.Date != "" {
			if d, err = time.Parse("2006-01-02", in.Date); err != nil {
				return httpx.Validation(map[string]string{"disbursement_date": "use YYYY-MM-DD"})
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
			if _, err := tx.Exec(ctx, `INSERT INTO loan_repayment_schedule (company_id, loan_id, employee_id, installment_no, due_month, due_year, principal_component_paise, interest_component_paise, emi_paise)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, cid, id, prev.EmployeeID, i+1, int(m.Month()), m.Year(), it.Principal, it.Interest, it.EMI); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE employee_loans SET status='DISBURSED', disbursement_date=$3, start_deduction_month=$4, start_deduction_year=$5, emi_amount_paise=$6, total_payable_paise=$7, outstanding_paise=$7 WHERE id=$1 AND company_id=$2`,
			id, cid, d.Format("2006-01-02"), sm, sy, sched[0].EMI, totalOf(sched)); err != nil {
			return err
		}
		out, err = scanLoan(tx.QueryRow(ctx, loanSelect+` WHERE l.id=$1`, id))
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "LOAN_DISBURSED", "employee_loans", id.String(), prev, out, "")
	})
	return
}

type SkipInput struct {
	Reason string `json:"reason" binding:"required,max=200"`
}

// SkipInstallment pauses one month's deduction; the instalment is repeated after the last one,
// so the tenure grows by a month and nothing is forgiven.
func (s *Service) SkipInstallment(ctx context.Context, p middleware.Principal, id uuid.UUID, no int, in SkipInput) (out LoanView, err error) {
	err = s.tx(ctx, p, "loan", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		l, err := lockLoan(ctx, tx, cid, id)
		if err != nil {
			return err
		}
		if l.Status != "DISBURSED" {
			return httpx.Conflict("only a running loan can be paused")
		}
		var prin, intr, emi, paid, reserved int64
		var status string
		if err := tx.QueryRow(ctx, `SELECT principal_component_paise, interest_component_paise, emi_paise, paid_paise, reserved_paise, status FROM loan_repayment_schedule WHERE loan_id=$1 AND installment_no=$2 FOR UPDATE`, id, no).Scan(&prin, &intr, &emi, &paid, &reserved, &status); err == pgx.ErrNoRows {
			return httpx.NotFound("instalment not found")
		} else if err != nil {
			return err
		}
		if status != "PENDING" || paid > 0 {
			return httpx.Conflict("only an untouched pending instalment can be skipped")
		}
		if reserved > 0 {
			return httpx.Conflict("this instalment is held by an open payroll run")
		}
		var lm, ly, last int
		if err := tx.QueryRow(ctx, `SELECT due_month, due_year, installment_no FROM loan_repayment_schedule WHERE loan_id=$1 ORDER BY due_year DESC, due_month DESC, installment_no DESC LIMIT 1`, id).Scan(&lm, &ly, &last); err != nil {
			return err
		}
		nx := time.Date(ly, time.Month(lm)+1, 1, 0, 0, 0, 0, time.UTC)
		if _, err := tx.Exec(ctx, `UPDATE loan_repayment_schedule SET status='SKIPPED' WHERE loan_id=$1 AND installment_no=$2`, id, no); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO loan_repayment_schedule (company_id, loan_id, employee_id, installment_no, due_month, due_year, principal_component_paise, interest_component_paise, emi_paise)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, cid, id, l.EmployeeID, last+1, int(nx.Month()), nx.Year(), prin, intr, emi); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE employee_loans SET tenure_months = tenure_months + 1 WHERE id=$1`, id); err != nil {
			return err
		}
		out, err = scanLoan(tx.QueryRow(ctx, loanSelect+` WHERE l.id=$1`, id))
		if err != nil {
			return err
		}
		out.Schedule, err = loadSchedule(ctx, tx, id)
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "LOAN_INSTALLMENT_SKIPPED", "employee_loans", id.String(), map[string]any{"installment_no": no}, map[string]any{"new_installment_no": last + 1}, in.Reason)
	})
	return
}

type PrepayInput struct {
	AmountPaise int64  `json:"amount_paise" binding:"min=0,max=10000000000"`
	Foreclose   bool   `json:"foreclose"`
	Note        string `json:"note" binding:"max=200"`
}

// Prepay applies money received outside payroll to the next instalments in order, or closes
// the loan when Foreclose is set (the whole outstanding amount is taken; interest is not rebated).
func (s *Service) Prepay(ctx context.Context, p middleware.Principal, id uuid.UUID, in PrepayInput) (out LoanView, err error) {
	err = s.tx(ctx, p, "loan", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		l, err := lockLoan(ctx, tx, cid, id)
		if err != nil {
			return err
		}
		if l.Status != "DISBURSED" {
			return httpx.Conflict("only a running loan can be prepaid")
		}
		var held int64
		if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(reserved_paise),0) FROM loan_repayment_schedule WHERE loan_id=$1`, id).Scan(&held); err != nil {
			return err
		}
		if held > 0 {
			return httpx.Conflict("an open payroll run holds an instalment of this loan; lock or regenerate it first")
		}
		amt := in.AmountPaise
		if in.Foreclose {
			amt = l.Outstanding
		}
		if amt <= 0 || amt > l.Outstanding {
			return httpx.Validation(map[string]string{"amount_paise": "must be between 1 and the outstanding balance"})
		}
		rows, err := tx.Query(ctx, `SELECT installment_no, emi_paise - paid_paise FROM loan_repayment_schedule WHERE loan_id=$1 AND status='PENDING' ORDER BY due_year, due_month, installment_no FOR UPDATE`, id)
		if err != nil {
			return err
		}
		type pend struct {
			no   int
			left int64
		}
		var ps []pend
		for rows.Next() {
			var x pend
			if err := rows.Scan(&x.no, &x.left); err != nil {
				rows.Close()
				return err
			}
			ps = append(ps, x)
		}
		rows.Close()
		rem := amt
		for _, x := range ps {
			if rem == 0 {
				break
			}
			take := x.left
			if take > rem {
				take = rem
			}
			rem -= take
			if _, err := tx.Exec(ctx, `UPDATE loan_repayment_schedule SET paid_paise = paid_paise + $3, status = CASE WHEN paid_paise + $3 >= emi_paise THEN 'PREPAID' ELSE 'PENDING' END WHERE loan_id=$1 AND installment_no=$2`, id, x.no, take); err != nil {
				return err
			}
		}
		left := l.Outstanding - amt
		status := "DISBURSED"
		if left == 0 {
			status = "CLOSED"
		}
		if _, err := tx.Exec(ctx, `UPDATE employee_loans SET outstanding_paise=$3, status=$4, closed_at = CASE WHEN $4='CLOSED' THEN now() END WHERE id=$1 AND company_id=$2`, id, cid, left, status); err != nil {
			return err
		}
		out, err = scanLoan(tx.QueryRow(ctx, loanSelect+` WHERE l.id=$1`, id))
		if err != nil {
			return err
		}
		out.Schedule, err = loadSchedule(ctx, tx, id)
		if err != nil {
			return err
		}
		action := "LOAN_PREPAID"
		if in.Foreclose {
			action = "LOAN_FORECLOSED"
		}
		return auditLog(ctx, q, cid, action, "employee_loans", id.String(), map[string]any{"outstanding_paise": l.Outstanding}, map[string]any{"outstanding_paise": left, "paid_paise": amt}, in.Note)
	})
	return
}

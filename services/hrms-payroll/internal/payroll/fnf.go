package payroll

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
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

type FnfInput struct {
	EmployeeID             uuid.UUID `json:"employee_id" binding:"required"`
	LastWorkingDay         string    `json:"last_working_day" binding:"required"`
	ExitReason             string    `json:"exit_reason" binding:"required,min=5,max=500"`
	NoticeServedDays       *int      `json:"notice_served_days" binding:"omitempty,min=0,max=365"`
	EncashmentBasis        string    `json:"encashment_basis" binding:"omitempty,oneof=BASIC_26 GROSS_30"`
	ManualAdjustmentPaise  int64     `json:"manual_adjustment_paise"`
	ManualAdjustmentReason string    `json:"manual_adjustment_reason" binding:"max=500"`
}

type FnfView struct {
	ID                     uuid.UUID       `json:"id"`
	EmployeeID             uuid.UUID       `json:"employee_id"`
	EmpCode                string          `json:"emp_code"`
	EmployeeName           string          `json:"employee_name"`
	Designation            string          `json:"designation"`
	DOJ                    string          `json:"doj"`
	Status                 string          `json:"status"`
	LastWorkingDay         string          `json:"last_working_day"`
	ExitReason             string          `json:"exit_reason"`
	EncashmentBasis        string          `json:"encashment_basis"`
	MonthlyGrossPaise      int64           `json:"monthly_gross_paise"`
	MonthlyBasicDAPaise    int64           `json:"monthly_basic_da_paise"`
	RequiredNoticeDays     int             `json:"required_notice_days"`
	NoticeServedDays       int             `json:"notice_served_days"`
	NoticeShortfallDays    int             `json:"notice_shortfall_days"`
	NoticeRecoveryPaise    int64           `json:"notice_recovery_paise"`
	CompletedYears         int             `json:"completed_years"`
	GratuityEligible       bool            `json:"gratuity_eligible"`
	GratuityPaise          int64           `json:"gratuity_paise"`
	LeaveEncashmentDays    float64         `json:"leave_encashment_days"`
	LeaveEncashmentPaise   int64           `json:"leave_encashment_paise"`
	LoanRecoveryPaise      int64           `json:"loan_recovery_paise"`
	AdvanceRecoveryPaise   int64           `json:"advance_recovery_paise"`
	UniformRecoveryPaise   int64           `json:"uniform_recovery_paise"`
	ManualAdjustmentPaise  int64           `json:"manual_adjustment_paise"`
	ManualAdjustmentReason string          `json:"manual_adjustment_reason"`
	TotalEarningsPaise     int64           `json:"total_earnings_paise"`
	TotalRecoveriesPaise   int64           `json:"total_recoveries_paise"`
	NetPayablePaise        int64           `json:"net_payable_paise"`
	Breakdown              json.RawMessage `json:"breakdown"`
	ApprovedAt             *time.Time      `json:"approved_at"`
	SettledAt              *time.Time      `json:"settled_at"`
	HasPDF                 bool            `json:"has_pdf"`
	CreatedAt              time.Time       `json:"created_at"`
}

type fnfLeaveLine struct {
	Code        string  `json:"code"`
	Name        string  `json:"name"`
	BalanceDays float64 `json:"balance_days"`
	MaxDays     float64 `json:"max_encashable_days"`
	Days        float64 `json:"encashed_days"`
	AmountPaise int64   `json:"amount_paise"`
}
type fnfLoanLine struct {
	ID            uuid.UUID `json:"id"`
	Head          string    `json:"head"`
	OutstandPaise int64     `json:"outstanding_paise"`
}
type fnfAdvanceLine struct {
	Label       string `json:"label"`
	AmountPaise int64  `json:"amount_paise"`
}
type fnfBreakdown struct {
	Leave    []fnfLeaveLine   `json:"leave"`
	Loans    []fnfLoanLine    `json:"loans"`
	Advances []fnfAdvanceLine `json:"advances"`
	Uniform  []fnfAdvanceLine `json:"uniform"`
}

// ratio is round-half-up of a*num/den in integer arithmetic.
func ratio(a, num, den int64) int64 { return (a*num + den/2) / den }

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

type fnfCalc struct {
	v        FnfView
	bd       fnfBreakdown
	lwd      time.Time
	userID   uuid.UUID
	reserved bool
}

// calc derives every settlement figure from the masters and the employee's open balances.
func (s *Service) calc(ctx context.Context, tx pgx.Tx, cid uuid.UUID, in FnfInput) (c fnfCalc, err error) {
	lwd, err := parseDate("last_working_day", in.LastWorkingDay)
	if err != nil {
		return c, err
	}
	in.ManualAdjustmentReason = strings.TrimSpace(in.ManualAdjustmentReason)
	if in.ManualAdjustmentPaise != 0 && len([]rune(in.ManualAdjustmentReason)) < 5 {
		return c, httpx.Validation(map[string]string{"manual_adjustment_reason": "a reason of at least 5 characters is required for a manual adjustment"})
	}
	if in.ManualAdjustmentPaise > 10_000_000_000 || in.ManualAdjustmentPaise < -10_000_000_000 {
		return c, httpx.Validation(map[string]string{"manual_adjustment_paise": "is out of range"})
	}
	basis := in.EncashmentBasis
	if basis == "" {
		basis = encashmentBasisBasic
	}

	var status string
	var doj time.Time
	var desg uuid.UUID
	var v FnfView
	if err := tx.QueryRow(ctx, `SELECT e.status::text, e.doj, e.designation_id, e.user_id, e.emp_code, trim(e.first_name||' '||e.last_name), COALESCE(g.name,'')
		FROM employees e LEFT JOIN designations g ON g.company_id=e.company_id AND g.id=e.designation_id WHERE e.id=$1 AND e.company_id=$2`, in.EmployeeID, cid).
		Scan(&status, &doj, &desg, &c.userID, &v.EmpCode, &v.EmployeeName, &v.Designation); err != nil {
		if err == pgx.ErrNoRows {
			return c, httpx.NotFound("employee not found")
		}
		return c, err
	}
	if status == "EXITED" {
		return c, httpx.Conflict("this employee has already exited")
	}
	if lwd.Before(doj) {
		return c, httpx.Validation(map[string]string{"last_working_day": "cannot be before the date of joining"})
	}
	v.EmployeeID, v.DOJ, v.LastWorkingDay, v.ExitReason, v.EncashmentBasis = in.EmployeeID, doj.Format("2006-01-02"), lwd.Format("2006-01-02"), strings.TrimSpace(in.ExitReason), basis

	// salary in force on the last working day
	var structure uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT id, monthly_gross_paise FROM employee_salary_structures WHERE company_id=$1 AND employee_id=$2 AND is_active AND effective_from <= $3
		ORDER BY effective_from DESC LIMIT 1`, cid, in.EmployeeID, lwd).Scan(&structure, &v.MonthlyGrossPaise); err != nil {
		if err == pgx.ErrNoRows {
			return c, httpx.Conflict("this employee has no salary structure; set one before settling")
		}
		return c, err
	}
	if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(c.amount_paise),0)::bigint FROM employee_salary_components c JOIN salary_heads h ON h.company_id=c.company_id AND h.id=c.salary_head_id
		WHERE c.company_id=$1 AND c.structure_id=$2 AND h.code IN ('BASIC','DA')`, cid, structure).Scan(&v.MonthlyBasicDAPaise); err != nil {
		return c, err
	}

	// notice period: from the designation master, 30 days when none is set
	v.RequiredNoticeDays = defaultNoticeDays
	if err := tx.QueryRow(ctx, `SELECT required_notice_days FROM fnf_notice_policies WHERE company_id=$1 AND designation_id=$2`, cid, desg).Scan(&v.RequiredNoticeDays); err != nil && err != pgx.ErrNoRows {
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

	// gratuity: (Basic + DA) x 15/26 x completed years once the minimum service is met
	v.CompletedYears = completedYears(doj, lwd)
	if v.GratuityEligible = v.CompletedYears >= gratuityMinYears; v.GratuityEligible {
		v.GratuityPaise = ratio(v.MonthlyBasicDAPaise, int64(gratuityDaysPerYear*v.CompletedYears), gratuityDivisor)
		if v.GratuityPaise > gratuityCapPaise {
			v.GratuityPaise = gratuityCapPaise
		}
	}

	// leave encashment: encashable types only, capped per type
	rows, err := tx.Query(ctx, `SELECT t.code, t.name, r.max_encashable_days::float8,
			GREATEST(COALESCE((SELECT sum(l.qty) FROM leave_ledger l WHERE l.company_id=t.company_id AND l.employee_id=$2 AND l.leave_type_id=t.id AND l.year=$3), 0), 0)::float8
		FROM fnf_encashment_rules r JOIN leave_types t ON t.company_id=r.company_id AND t.id=r.leave_type_id
		WHERE r.company_id=$1 ORDER BY t.code`, cid, in.EmployeeID, lwd.Year())
	if err != nil {
		return c, err
	}
	for rows.Next() {
		var l fnfLeaveLine
		if err := rows.Scan(&l.Code, &l.Name, &l.MaxDays, &l.BalanceDays); err != nil {
			rows.Close()
			return c, err
		}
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
	rows.Close()
	if err := rows.Err(); err != nil {
		return c, err
	}

	// recoveries: running loans, unadjusted program advances, pending uniform recoveries
	lr, err := tx.Query(ctx, `SELECT l.id, h.name, l.outstanding_paise, EXISTS (SELECT 1 FROM loan_repayment_schedule x WHERE x.loan_id=l.id AND x.reserved_paise>0)
		FROM employee_loans l JOIN loan_advance_heads h ON h.company_id=l.company_id AND h.id=l.head_id
		WHERE l.company_id=$1 AND l.employee_id=$2 AND l.status='DISBURSED' AND l.outstanding_paise>0 ORDER BY l.created_at`, cid, in.EmployeeID)
	if err != nil {
		return c, err
	}
	for lr.Next() {
		var l fnfLoanLine
		var held bool
		if err := lr.Scan(&l.ID, &l.Head, &l.OutstandPaise, &held); err != nil {
			lr.Close()
			return c, err
		}
		c.reserved = c.reserved || held
		v.LoanRecoveryPaise += l.OutstandPaise
		c.bd.Loans = append(c.bd.Loans, l)
	}
	lr.Close()
	if err := lr.Err(); err != nil {
		return c, err
	}
	ar, err := tx.Query(ctx, `SELECT program_name, balance_paise, false FROM program_advances WHERE company_id=$1 AND employee_id=$2 AND status IN ('DISBURSED','PARTIALLY_ADJUSTED') AND balance_paise>0
		UNION ALL SELECT 'Advance recovery', amount_paise - recovered_paise, reserved_paise>0 FROM finance_recoveries WHERE company_id=$1 AND employee_id=$2 AND status='PENDING' AND amount_paise > recovered_paise`, cid, in.EmployeeID)
	if err != nil {
		return c, err
	}
	for ar.Next() {
		var l fnfAdvanceLine
		var held bool
		if err := ar.Scan(&l.Label, &l.AmountPaise, &held); err != nil {
			ar.Close()
			return c, err
		}
		c.reserved = c.reserved || held
		v.AdvanceRecoveryPaise += l.AmountPaise
		c.bd.Advances = append(c.bd.Advances, l)
	}
	ar.Close()
	if err := ar.Err(); err != nil {
		return c, err
	}
	ur, err := tx.Query(ctx, `SELECT COALESCE(note, source_type), amount_paise - recovered_paise, reserved_paise>0 FROM inv_salary_recoveries
		WHERE company_id=$1 AND employee_id=$2 AND status='PENDING' AND amount_paise > recovered_paise ORDER BY created_at`, cid, in.EmployeeID)
	if err != nil {
		return c, err
	}
	for ur.Next() {
		var l fnfAdvanceLine
		var held bool
		if err := ur.Scan(&l.Label, &l.AmountPaise, &held); err != nil {
			ur.Close()
			return c, err
		}
		c.reserved = c.reserved || held
		v.UniformRecoveryPaise += l.AmountPaise
		c.bd.Uniform = append(c.bd.Uniform, l)
	}
	ur.Close()
	if err := ur.Err(); err != nil {
		return c, err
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

const fnfSelect = `SELECT f.id, f.employee_id, e.emp_code, trim(e.first_name||' '||e.last_name), COALESCE(g.name,''), to_char(e.doj,'YYYY-MM-DD'), f.status,
	to_char(f.last_working_day,'YYYY-MM-DD'), f.exit_reason, f.encashment_basis, f.monthly_gross_paise, f.monthly_basic_da_paise, f.required_notice_days, f.notice_served_days,
	f.notice_shortfall_days, f.notice_recovery_paise, f.completed_years, f.gratuity_eligible, f.gratuity_paise, f.leave_encashment_days::float8, f.leave_encashment_paise,
	f.loan_recovery_paise, f.advance_recovery_paise, f.uniform_recovery_paise, f.manual_adjustment_paise, f.manual_adjustment_reason,
	f.total_earnings_paise, f.total_recoveries_paise, f.net_payable_paise, f.breakdown_json, f.approved_at, f.settled_at, f.settlement_pdf_minio_key IS NOT NULL, f.created_at
	FROM fnf_settlements f JOIN employees e ON e.company_id=f.company_id AND e.id=f.employee_id
	LEFT JOIN designations g ON g.company_id=e.company_id AND g.id=e.designation_id`

func scanFnf(r pgx.Row) (v FnfView, err error) {
	err = r.Scan(&v.ID, &v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.Designation, &v.DOJ, &v.Status, &v.LastWorkingDay, &v.ExitReason, &v.EncashmentBasis,
		&v.MonthlyGrossPaise, &v.MonthlyBasicDAPaise, &v.RequiredNoticeDays, &v.NoticeServedDays, &v.NoticeShortfallDays, &v.NoticeRecoveryPaise, &v.CompletedYears,
		&v.GratuityEligible, &v.GratuityPaise, &v.LeaveEncashmentDays, &v.LeaveEncashmentPaise, &v.LoanRecoveryPaise, &v.AdvanceRecoveryPaise, &v.UniformRecoveryPaise,
		&v.ManualAdjustmentPaise, &v.ManualAdjustmentReason, &v.TotalEarningsPaise, &v.TotalRecoveriesPaise, &v.NetPayablePaise, &v.Breakdown,
		&v.ApprovedAt, &v.SettledAt, &v.HasPDF, &v.CreatedAt)
	return
}

func nilEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func (s *Service) writeFnf(ctx context.Context, tx pgx.Tx, cid uuid.UUID, id *uuid.UUID, c fnfCalc, by uuid.UUID) (uuid.UUID, error) {
	v := c.v
	bd := jsonb(map[string]any{"leave": nilEmpty(c.bd.Leave), "loans": nilEmpty(c.bd.Loans), "advances": nilEmpty(c.bd.Advances), "uniform": nilEmpty(c.bd.Uniform)})
	args := []any{cid, v.EmployeeID, c.lwd, v.ExitReason, v.EncashmentBasis, v.MonthlyGrossPaise, v.MonthlyBasicDAPaise, v.RequiredNoticeDays, v.NoticeServedDays, v.NoticeShortfallDays,
		v.NoticeRecoveryPaise, v.CompletedYears, v.GratuityEligible, v.GratuityPaise, v.LeaveEncashmentDays, v.LeaveEncashmentPaise, v.LoanRecoveryPaise, v.AdvanceRecoveryPaise,
		v.UniformRecoveryPaise, v.ManualAdjustmentPaise, v.ManualAdjustmentReason, v.TotalEarningsPaise, v.TotalRecoveriesPaise, v.NetPayablePaise, bd}
	if id == nil {
		var nid uuid.UUID
		err := tx.QueryRow(ctx, `INSERT INTO fnf_settlements (company_id, employee_id, last_working_day, exit_reason, encashment_basis, monthly_gross_paise, monthly_basic_da_paise,
			required_notice_days, notice_served_days, notice_shortfall_days, notice_recovery_paise, completed_years, gratuity_eligible, gratuity_paise, leave_encashment_days,
			leave_encashment_paise, loan_recovery_paise, advance_recovery_paise, uniform_recovery_paise, manual_adjustment_paise, manual_adjustment_reason,
			total_earnings_paise, total_recoveries_paise, net_payable_paise, breakdown_json, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26) RETURNING id`, append(args, by)...).Scan(&nid)
		return nid, err
	}
	_, err := tx.Exec(ctx, `UPDATE fnf_settlements SET last_working_day=$3, exit_reason=$4, encashment_basis=$5, monthly_gross_paise=$6, monthly_basic_da_paise=$7,
		required_notice_days=$8, notice_served_days=$9, notice_shortfall_days=$10, notice_recovery_paise=$11, completed_years=$12, gratuity_eligible=$13, gratuity_paise=$14,
		leave_encashment_days=$15, leave_encashment_paise=$16, loan_recovery_paise=$17, advance_recovery_paise=$18, uniform_recovery_paise=$19, manual_adjustment_paise=$20,
		manual_adjustment_reason=$21, total_earnings_paise=$22, total_recoveries_paise=$23, net_payable_paise=$24, breakdown_json=$25, status='DRAFT', approved_by=NULL, approved_at=NULL
		WHERE id=$26 AND company_id=$1 AND employee_id=$2`, append(args, *id)...)
	return *id, err
}

// CreateFnf calculates and saves a draft settlement for an employee who has none yet.
func (s *Service) CreateFnf(ctx context.Context, p middleware.Principal, in FnfInput) (out FnfView, err error) {
	err = s.tx(ctx, p, "settlement", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		c, err := s.calc(ctx, tx, cid, in)
		if err != nil {
			return err
		}
		if c.userID == p.UserID {
			return httpx.Forbidden("you cannot settle your own account")
		}
		id, err := s.writeFnf(ctx, tx, cid, nil, c, p.UserID)
		if err != nil {
			return err
		}
		if err := auditLog(ctx, q, cid, "fnf.create", "fnf_settlement", id.String(), nil, map[string]any{"employee_id": in.EmployeeID, "net_payable_paise": c.v.NetPayablePaise}, in.ManualAdjustmentReason); err != nil {
			return err
		}
		out, err = scanFnf(tx.QueryRow(ctx, fnfSelect+` WHERE f.id=$1 AND f.company_id=$2`, id, cid))
		return err
	})
	return
}

func lockFnf(ctx context.Context, tx pgx.Tx, cid, id uuid.UUID) (status string, emp uuid.UUID, err error) {
	err = tx.QueryRow(ctx, `SELECT status, employee_id FROM fnf_settlements WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, cid).Scan(&status, &emp)
	if err == pgx.ErrNoRows {
		err = httpx.NotFound("settlement not found")
	}
	return
}

// RecalculateFnf re-derives the figures (new inputs or changed balances) and returns the settlement to DRAFT.
func (s *Service) RecalculateFnf(ctx context.Context, p middleware.Principal, id uuid.UUID, in FnfInput) (out FnfView, err error) {
	err = s.tx(ctx, p, "settlement", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		status, emp, err := lockFnf(ctx, tx, cid, id)
		if err != nil {
			return err
		}
		if status == "SETTLED" {
			return httpx.Conflict("a settled full-and-final record cannot be changed")
		}
		if emp != in.EmployeeID {
			return httpx.Validation(map[string]string{"employee_id": "cannot be changed on an existing settlement"})
		}
		c, err := s.calc(ctx, tx, cid, in)
		if err != nil {
			return err
		}
		if _, err := s.writeFnf(ctx, tx, cid, &id, c, p.UserID); err != nil {
			return err
		}
		if err := auditLog(ctx, q, cid, "fnf.recalculate", "fnf_settlement", id.String(), map[string]string{"status": status}, map[string]any{"net_payable_paise": c.v.NetPayablePaise}, in.ManualAdjustmentReason); err != nil {
			return err
		}
		out, err = scanFnf(tx.QueryRow(ctx, fnfSelect+` WHERE f.id=$1 AND f.company_id=$2`, id, cid))
		return err
	})
	return
}

func (s *Service) ApproveFnf(ctx context.Context, p middleware.Principal, id uuid.UUID) (out FnfView, err error) {
	err = s.tx(ctx, p, "settlement", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		status, _, err := lockFnf(ctx, tx, cid, id)
		if err != nil {
			return err
		}
		if status != "DRAFT" {
			return httpx.Conflict("only a draft settlement can be approved")
		}
		if _, err := tx.Exec(ctx, `UPDATE fnf_settlements SET status='APPROVED', approved_by=$3, approved_at=now() WHERE id=$1 AND company_id=$2`, id, cid, p.UserID); err != nil {
			return err
		}
		if err := auditLog(ctx, q, cid, "fnf.approve", "fnf_settlement", id.String(), nil, nil, ""); err != nil {
			return err
		}
		out, err = scanFnf(tx.QueryRow(ctx, fnfSelect+` WHERE f.id=$1 AND f.company_id=$2`, id, cid))
		return err
	})
	return
}

func (s *Service) ListFnf(ctx context.Context, p middleware.Principal, status string, page, size int) (out []FnfView, err error) {
	out = []FnfView{}
	if status != "" && status != "DRAFT" && status != "APPROVED" && status != "SETTLED" {
		return out, httpx.Validation(map[string]string{"status": "unknown status"})
	}
	err = s.tx(ctx, p, "settlement", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		rows, err := tx.Query(ctx, fnfSelect+` WHERE f.company_id=$1 AND ($2='' OR f.status=$2) ORDER BY f.created_at DESC LIMIT $3 OFFSET $4`, cid, status, size, (page-1)*size)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v, err := scanFnf(rows)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

func (s *Service) GetFnf(ctx context.Context, p middleware.Principal, id uuid.UUID) (out FnfView, err error) {
	err = s.tx(ctx, p, "settlement", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		out, err = scanFnf(tx.QueryRow(ctx, fnfSelect+` WHERE f.id=$1 AND f.company_id=$2`, id, cid))
		if err == pgx.ErrNoRows {
			err = httpx.NotFound("settlement not found")
		}
		return err
	})
	return
}

// SettleFnf finalises an approved settlement: balances are re-checked, recoveries are closed, the
// employee exits (account disabled, sessions revoked), the PDF is stored and the action is audited.
func (s *Service) SettleFnf(ctx context.Context, p middleware.Principal, id uuid.UUID) (out FnfView, err error) {
	if s.Store == nil {
		return out, httpx.Conflict("file storage is not configured")
	}
	err = s.tx(ctx, p, "settlement", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		status, emp, err := lockFnf(ctx, tx, cid, id)
		if err != nil {
			return err
		}
		if status != "APPROVED" {
			return httpx.Conflict("only an approved settlement can be settled")
		}
		stored, err := scanFnf(tx.QueryRow(ctx, fnfSelect+` WHERE f.id=$1 AND f.company_id=$2`, id, cid))
		if err != nil {
			return err
		}
		served := stored.NoticeServedDays
		c, err := s.calc(ctx, tx, cid, FnfInput{EmployeeID: emp, LastWorkingDay: stored.LastWorkingDay, ExitReason: stored.ExitReason, NoticeServedDays: &served,
			EncashmentBasis: stored.EncashmentBasis, ManualAdjustmentPaise: stored.ManualAdjustmentPaise, ManualAdjustmentReason: stored.ManualAdjustmentReason})
		if err != nil {
			return err
		}
		if c.v.NetPayablePaise != stored.NetPayablePaise || c.v.TotalRecoveriesPaise != stored.TotalRecoveriesPaise || c.v.TotalEarningsPaise != stored.TotalEarningsPaise {
			return httpx.Conflict("balances changed since this settlement was approved; recalculate and approve it again")
		}
		if c.reserved {
			return httpx.Conflict("an open payroll run holds a deduction for this employee; lock or regenerate it first")
		}
		if c.userID == p.UserID {
			return httpx.Forbidden("you cannot settle your own account")
		}
		var reports int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM employees WHERE company_id=$1 AND supervisor_id=$2 AND status<>'EXITED'`, cid, emp).Scan(&reports); err != nil {
			return err
		}
		if reports > 0 {
			return httpx.Conflict("this employee still has direct reports; reassign them first")
		}

		// 1. close what was recovered
		if _, err := tx.Exec(ctx, `UPDATE loan_repayment_schedule SET paid_paise=emi_paise, status='PREPAID' WHERE company_id=$1 AND employee_id=$2 AND status='PENDING'
			AND loan_id IN (SELECT id FROM employee_loans WHERE company_id=$1 AND employee_id=$2 AND status='DISBURSED' AND outstanding_paise>0)`, cid, emp); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE employee_loans SET outstanding_paise=0, status='CLOSED', closed_at=now() WHERE company_id=$1 AND employee_id=$2 AND status='DISBURSED' AND outstanding_paise>0`, cid, emp); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE program_advances SET adjusted_paise=adjusted_paise+balance_paise, balance_paise=0, status='SETTLED', settlement_mode='PAYROLL', settled_at=now()
			WHERE company_id=$1 AND employee_id=$2 AND status IN ('DISBURSED','PARTIALLY_ADJUSTED') AND balance_paise>0`, cid, emp); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE finance_recoveries SET recovered_paise=amount_paise, status='DEDUCTED' WHERE company_id=$1 AND employee_id=$2 AND status='PENDING' AND amount_paise>recovered_paise`, cid, emp); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE inv_salary_recoveries SET recovered_paise=amount_paise, status='DEDUCTED' WHERE company_id=$1 AND employee_id=$2 AND status='PENDING' AND amount_paise>recovered_paise`, cid, emp); err != nil {
			return err
		}

		// 2. exit: status, account, sessions
		reason := stored.ExitReason
		exit := c.lwd
		if _, err := q.SetEmployeeExit(ctx, db.SetEmployeeExitParams{ID: emp, Status: db.EmployeeStatusEXITED, ExitDate: &exit, ExitReason: &reason}); err != nil {
			return err
		}
		if err := q.SetUserStatus(ctx, db.SetUserStatusParams{ID: c.userID, Status: db.UserStatusDISABLED}); err != nil {
			return err
		}
		why := "full-and-final settlement"
		sess, err := q.RevokeUserSessions(ctx, db.RevokeUserSessionsParams{UserID: c.userID, RevokedReason: &why})
		if err != nil {
			return err
		}
		if s.Redis != nil {
			ids := make([]string, len(sess))
			for i, sid := range sess {
				ids[i] = sid.String()
			}
			if err := s.Redis.DropSessions(ctx, ids...); err != nil {
				return httpx.Unavailable("session store is unavailable", err)
			}
		}

		// 3. statement of account
		var company string
		if err := tx.QueryRow(ctx, `SELECT legal_name FROM companies WHERE id=$1`, cid).Scan(&company); err != nil {
			return err
		}
		now := s.now()
		doc, err := RenderFnf(company, c.v, c.bd, now)
		if err != nil {
			return httpx.Internal(err)
		}
		key := fmt.Sprintf("fnf/%s/%s.pdf", cid, id)
		if err := s.Store.Put(ctx, key, bytes.NewReader(doc), int64(len(doc)), "application/pdf"); err != nil {
			return httpx.Unavailable("file storage is unavailable", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE fnf_settlements SET status='SETTLED', settled_by=$3, settled_at=$4, settlement_pdf_minio_key=$5 WHERE id=$1 AND company_id=$2`, id, cid, p.UserID, now, key); err != nil {
			return err
		}
		if err := auditLog(ctx, q, cid, "fnf.settle", "fnf_settlement", id.String(), map[string]string{"status": "APPROVED"},
			map[string]any{"status": "SETTLED", "employee_id": emp, "net_payable_paise": stored.NetPayablePaise, "last_working_day": stored.LastWorkingDay}, stored.ManualAdjustmentReason); err != nil {
			return err
		}
		out, err = scanFnf(tx.QueryRow(ctx, fnfSelect+` WHERE f.id=$1 AND f.company_id=$2`, id, cid))
		return err
	})
	return
}

func (s *Service) FnfPDFURL(ctx context.Context, p middleware.Principal, id uuid.UUID) (url string, exp time.Time, err error) {
	if s.Store == nil {
		return "", exp, httpx.Conflict("file storage is not configured")
	}
	err = s.tx(ctx, p, "settlement", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		var key *string
		var code string
		if err := tx.QueryRow(ctx, `SELECT f.settlement_pdf_minio_key, e.emp_code FROM fnf_settlements f JOIN employees e ON e.company_id=f.company_id AND e.id=f.employee_id WHERE f.id=$1 AND f.company_id=$2`, id, cid).Scan(&key, &code); err != nil {
			if err == pgx.ErrNoRows {
				return httpx.NotFound("settlement not found")
			}
			return err
		}
		if key == nil {
			return httpx.NotFound("the statement is produced when the settlement is settled")
		}
		url, exp, err = s.Store.PresignGet(ctx, *key, "FNF-"+code+".pdf")
		return err
	})
	return
}

// ---- masters: notice period per designation, encashable leave types ----

type NoticePolicyView struct {
	DesignationID      uuid.UUID `json:"designation_id"`
	Code               string    `json:"code"`
	Name               string    `json:"name"`
	RequiredNoticeDays int       `json:"required_notice_days"`
	IsDefault          bool      `json:"is_default"`
}
type NoticePolicyInput struct {
	RequiredNoticeDays int `json:"required_notice_days" binding:"min=0,max=365"`
}
type EncashmentRuleView struct {
	LeaveTypeID       uuid.UUID `json:"leave_type_id"`
	Code              string    `json:"code"`
	Name              string    `json:"name"`
	MaxEncashableDays float64   `json:"max_encashable_days"`
}
type EncashmentRuleInput struct {
	MaxEncashableDays float64 `json:"max_encashable_days" binding:"min=0,max=366"`
}

func (s *Service) ListNoticePolicies(ctx context.Context, p middleware.Principal) (out []NoticePolicyView, err error) {
	out = []NoticePolicyView{}
	err = s.tx(ctx, p, "notice policy", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		rows, err := tx.Query(ctx, `SELECT d.id, d.code, d.name, COALESCE(n.required_notice_days, $2), n.id IS NULL FROM designations d
			LEFT JOIN fnf_notice_policies n ON n.company_id=d.company_id AND n.designation_id=d.id WHERE d.company_id=$1 ORDER BY d.code`, cid, defaultNoticeDays)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v NoticePolicyView
			if err := rows.Scan(&v.DesignationID, &v.Code, &v.Name, &v.RequiredNoticeDays, &v.IsDefault); err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

func (s *Service) SetNoticePolicy(ctx context.Context, p middleware.Principal, desg uuid.UUID, in NoticePolicyInput) (out NoticePolicyView, err error) {
	err = s.tx(ctx, p, "notice policy", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM designations WHERE id=$1 AND company_id=$2)`, desg, cid).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return httpx.NotFound("designation not found")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO fnf_notice_policies (company_id, designation_id, required_notice_days) VALUES ($1,$2,$3)
			ON CONFLICT (company_id, designation_id) DO UPDATE SET required_notice_days=EXCLUDED.required_notice_days, updated_at=now()`, cid, desg, in.RequiredNoticeDays); err != nil {
			return err
		}
		if err := auditLog(ctx, q, cid, "fnf.notice_policy", "designation", desg.String(), nil, in, ""); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT d.id, d.code, d.name, n.required_notice_days, false FROM designations d JOIN fnf_notice_policies n ON n.company_id=d.company_id AND n.designation_id=d.id
			WHERE d.id=$1 AND d.company_id=$2`, desg, cid).Scan(&out.DesignationID, &out.Code, &out.Name, &out.RequiredNoticeDays, &out.IsDefault)
	})
	return
}

func (s *Service) ListEncashmentRules(ctx context.Context, p middleware.Principal) (out []EncashmentRuleView, err error) {
	out = []EncashmentRuleView{}
	err = s.tx(ctx, p, "encashment rule", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		rows, err := tx.Query(ctx, `SELECT t.id, t.code, t.name, COALESCE(r.max_encashable_days,0)::float8 FROM leave_types t
			LEFT JOIN fnf_encashment_rules r ON r.company_id=t.company_id AND r.leave_type_id=t.id WHERE t.company_id=$1 AND t.tracked ORDER BY t.code`, cid)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v EncashmentRuleView
			if err := rows.Scan(&v.LeaveTypeID, &v.Code, &v.Name, &v.MaxEncashableDays); err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

// SetEncashmentRule sets the encashable day cap of a leave type; zero removes the rule.
func (s *Service) SetEncashmentRule(ctx context.Context, p middleware.Principal, lt uuid.UUID, in EncashmentRuleInput) (out EncashmentRuleView, err error) {
	err = s.tx(ctx, p, "encashment rule", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		var tracked bool
		if err := tx.QueryRow(ctx, `SELECT tracked FROM leave_types WHERE id=$1 AND company_id=$2`, lt, cid).Scan(&tracked); err != nil {
			if err == pgx.ErrNoRows {
				return httpx.NotFound("leave type not found")
			}
			return err
		}
		if !tracked {
			return httpx.Conflict("an untracked leave type has no balance to encash")
		}
		if in.MaxEncashableDays == 0 {
			if _, err := tx.Exec(ctx, `DELETE FROM fnf_encashment_rules WHERE company_id=$1 AND leave_type_id=$2`, cid, lt); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `INSERT INTO fnf_encashment_rules (company_id, leave_type_id, max_encashable_days) VALUES ($1,$2,$3)
			ON CONFLICT (company_id, leave_type_id) DO UPDATE SET max_encashable_days=EXCLUDED.max_encashable_days, updated_at=now()`, cid, lt, in.MaxEncashableDays); err != nil {
			return err
		}
		if err := auditLog(ctx, q, cid, "fnf.encashment_rule", "leave_type", lt.String(), nil, in, ""); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT t.id, t.code, t.name, COALESCE(r.max_encashable_days,0)::float8 FROM leave_types t
			LEFT JOIN fnf_encashment_rules r ON r.company_id=t.company_id AND r.leave_type_id=t.id WHERE t.id=$1 AND t.company_id=$2`, lt, cid).Scan(&out.LeaveTypeID, &out.Code, &out.Name, &out.MaxEncashableDays)
	})
	return
}

// RenderFnf draws the F&F statement of account.
func RenderFnf(company string, v FnfView, bd fnfBreakdown, at time.Time) ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(14, 14, 14)
	pdf.SetAutoPageBreak(true, 14)
	pdf.SetTitle("Full and final settlement "+v.EmpCode, false)
	pdf.AddPage()
	tr := pdf.UnicodeTranslatorFromDescriptor("")
	pdf.SetFillColor(30, 64, 175)
	pdf.SetTextColor(255, 255, 255)
	pdf.SetFont("Helvetica", "B", 15)
	pdf.CellFormat(182, 10, tr(company), "", 1, "L", true, 0, "")
	pdf.SetTextColor(20, 20, 20)
	pdf.Ln(2)
	pdf.SetFont("Helvetica", "B", 12)
	pdf.CellFormat(182, 8, "Full and Final Settlement", "", 1, "C", false, 0, "")
	row := func(l, r string) {
		pdf.SetFont("Helvetica", "", 9)
		pdf.SetTextColor(100, 100, 100)
		pdf.CellFormat(46, 5.5, l, "", 0, "L", false, 0, "")
		pdf.SetTextColor(20, 20, 20)
		pdf.SetFont("Helvetica", "B", 9)
		pdf.CellFormat(136, 5.5, tr(r), "", 1, "L", false, 0, "")
	}
	row("Employee", v.EmployeeName+" ("+v.EmpCode+")")
	row("Designation", v.Designation)
	row("Date of joining", v.DOJ)
	row("Last working day", v.LastWorkingDay)
	row("Completed service", fmt.Sprintf("%d year(s)", v.CompletedYears))
	row("Reason for exit", v.ExitReason)
	pdf.Ln(2)
	line := func(label, note string, amt int64, bold bool) {
		st := ""
		if bold {
			st = "B"
		}
		pdf.SetFont("Helvetica", st, 9)
		pdf.CellFormat(100, 6, tr(label), "B", 0, "L", false, 0, "")
		pdf.SetFont("Helvetica", "", 8)
		pdf.CellFormat(42, 6, tr(note), "B", 0, "L", false, 0, "")
		pdf.SetFont("Helvetica", st, 9)
		pdf.CellFormat(40, 6, "Rs. "+inr(amt), "B", 1, "R", false, 0, "")
	}
	head := func(t string) {
		pdf.Ln(1.5)
		pdf.SetFont("Helvetica", "B", 10)
		pdf.SetFillColor(238, 242, 255)
		pdf.CellFormat(182, 6.5, t, "", 1, "L", true, 0, "")
	}
	head("Payable to the employee")
	line("Gratuity", fmt.Sprintf("%d yrs, 15/26 of Basic+DA", v.CompletedYears), v.GratuityPaise, false)
	for _, l := range bd.Leave {
		if l.AmountPaise > 0 || l.Days > 0 {
			line("Leave encashment - "+l.Name, fmt.Sprintf("%.1f day(s)", l.Days), l.AmountPaise, false)
		}
	}
	if v.ManualAdjustmentPaise > 0 {
		line("Adjustment", v.ManualAdjustmentReason, v.ManualAdjustmentPaise, false)
	}
	line("Total payable", "", v.TotalEarningsPaise, true)
	head("Recovered from the employee")
	line("Notice period shortfall", fmt.Sprintf("%d of %d day(s) served", v.NoticeServedDays, v.RequiredNoticeDays), v.NoticeRecoveryPaise, false)
	for _, l := range bd.Loans {
		line("Loan - "+l.Head, "outstanding", l.OutstandPaise, false)
	}
	for _, l := range bd.Advances {
		line("Advance - "+l.Label, "", l.AmountPaise, false)
	}
	for _, l := range bd.Uniform {
		line("Uniform - "+l.Label, "", l.AmountPaise, false)
	}
	if v.ManualAdjustmentPaise < 0 {
		line("Adjustment", v.ManualAdjustmentReason, -v.ManualAdjustmentPaise, false)
	}
	line("Total recovered", "", v.TotalRecoveriesPaise, true)
	pdf.Ln(2)
	pdf.SetFont("Helvetica", "B", 11)
	label := "Net amount payable to the employee"
	if v.NetPayablePaise < 0 {
		label = "Net amount recoverable from the employee"
	}
	pdf.CellFormat(142, 8, label, "", 0, "L", false, 0, "")
	n := v.NetPayablePaise
	if n < 0 {
		n = -n
	}
	pdf.CellFormat(40, 8, "Rs. "+inr(n), "", 1, "R", false, 0, "")
	pdf.Ln(4)
	pdf.SetFont("Helvetica", "I", 8)
	pdf.SetTextColor(110, 110, 110)
	pdf.CellFormat(182, 5, "Final month's salary is paid through the regular payroll run up to the last working day. Generated "+at.Format("02 Jan 2006 15:04 MST")+".", "", 1, "L", false, 0, "")
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

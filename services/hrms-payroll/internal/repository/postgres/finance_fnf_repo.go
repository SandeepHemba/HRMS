package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/finance"
	"github.com/SandeepHemba/HRMS/shared/db"
)

func (t *financeTx) FnfEmployee(ctx context.Context, id uuid.UUID) (e finance.FnfEmployee, err error) {
	err = t.tx.QueryRow(ctx, `SELECT e.status::text, e.doj, e.designation_id, e.user_id, e.emp_code, trim(e.first_name||' '||e.last_name), COALESCE(g.name,'')
		FROM employees e LEFT JOIN designations g ON g.company_id=e.company_id AND g.id=e.designation_id WHERE e.id=$1 AND e.company_id=$2`, id, t.cid).
		Scan(&e.Status, &e.DOJ, &e.DesignationID, &e.UserID, &e.Code, &e.Name, &e.DesignationName)
	return e, nr(err)
}

func (t *financeTx) SalaryInForce(ctx context.Context, emp uuid.UUID, on time.Time) (s finance.Salary, err error) {
	err = t.tx.QueryRow(ctx, `SELECT id, monthly_gross_paise FROM employee_salary_structures WHERE company_id=$1 AND employee_id=$2 AND is_active AND effective_from <= $3
		ORDER BY effective_from DESC LIMIT 1`, t.cid, emp, on).Scan(&s.StructureID, &s.Gross)
	return s, nr(err)
}

func (t *financeTx) BasicDA(ctx context.Context, structure uuid.UUID) (n int64, err error) {
	err = t.tx.QueryRow(ctx, `SELECT COALESCE(sum(c.amount_paise),0)::bigint FROM employee_salary_components c JOIN salary_heads h ON h.company_id=c.company_id AND h.id=c.salary_head_id
		WHERE c.company_id=$1 AND c.structure_id=$2 AND h.code IN ('BASIC','DA')`, t.cid, structure).Scan(&n)
	return
}

func (t *financeTx) NoticeDays(ctx context.Context, designation uuid.UUID) (n int, err error) {
	err = t.tx.QueryRow(ctx, `SELECT required_notice_days FROM fnf_notice_policies WHERE company_id=$1 AND designation_id=$2`, t.cid, designation).Scan(&n)
	return n, nr(err)
}

func (t *financeTx) EncashableLeave(ctx context.Context, emp uuid.UUID, year int) ([]finance.LeaveBalance, error) {
	rows, err := t.tx.Query(ctx, `SELECT t.code, t.name, r.max_encashable_days::float8,
			GREATEST(COALESCE((SELECT sum(l.qty) FROM leave_ledger l WHERE l.company_id=t.company_id AND l.employee_id=$2 AND l.leave_type_id=t.id AND l.year=$3), 0), 0)::float8
		FROM fnf_encashment_rules r JOIN leave_types t ON t.company_id=r.company_id AND t.id=r.leave_type_id
		WHERE r.company_id=$1 ORDER BY t.code`, t.cid, emp, year)
	return collect(rows, err, func(r pgx.Row) (l finance.LeaveBalance, err error) {
		err = r.Scan(&l.Code, &l.Name, &l.Max, &l.Balance)
		return
	})
}

func (t *financeTx) RunningLoans(ctx context.Context, emp uuid.UUID) ([]finance.LoanBalance, error) {
	rows, err := t.tx.Query(ctx, `SELECT l.id, h.name, l.outstanding_paise, EXISTS (SELECT 1 FROM loan_repayment_schedule x WHERE x.loan_id=l.id AND x.reserved_paise>0)
		FROM employee_loans l JOIN loan_advance_heads h ON h.company_id=l.company_id AND h.id=l.head_id
		WHERE l.company_id=$1 AND l.employee_id=$2 AND l.status='DISBURSED' AND l.outstanding_paise>0 ORDER BY l.created_at`, t.cid, emp)
	return collect(rows, err, func(r pgx.Row) (l finance.LoanBalance, err error) {
		err = r.Scan(&l.ID, &l.Head, &l.OutstandPaise, &l.Held)
		return
	})
}

func scanRecovery(r pgx.Row) (l finance.RecoveryLine, err error) {
	err = r.Scan(&l.Label, &l.Amount, &l.Held)
	return
}

func (t *financeTx) AdvanceRecoveries(ctx context.Context, emp uuid.UUID) ([]finance.RecoveryLine, error) {
	rows, err := t.tx.Query(ctx, `SELECT program_name, balance_paise, false FROM program_advances WHERE company_id=$1 AND employee_id=$2 AND status IN ('DISBURSED','PARTIALLY_ADJUSTED') AND balance_paise>0
		UNION ALL SELECT 'Advance recovery', amount_paise - recovered_paise, reserved_paise>0 FROM finance_recoveries WHERE company_id=$1 AND employee_id=$2 AND status='PENDING' AND amount_paise > recovered_paise`, t.cid, emp)
	return collect(rows, err, scanRecovery)
}

func (t *financeTx) UniformRecoveries(ctx context.Context, emp uuid.UUID) ([]finance.RecoveryLine, error) {
	rows, err := t.tx.Query(ctx, `SELECT COALESCE(note, source_type), amount_paise - recovered_paise, reserved_paise>0 FROM inv_salary_recoveries
		WHERE company_id=$1 AND employee_id=$2 AND status='PENDING' AND amount_paise > recovered_paise ORDER BY created_at`, t.cid, emp)
	return collect(rows, err, scanRecovery)
}

// ---------------------------------------------------------------------------
// Settlements
// ---------------------------------------------------------------------------

const fnfSelect = `SELECT f.id, f.employee_id, e.emp_code, trim(e.first_name||' '||e.last_name), COALESCE(g.name,''), to_char(e.doj,'YYYY-MM-DD'), f.status,
	to_char(f.last_working_day,'YYYY-MM-DD'), f.exit_reason, f.encashment_basis, f.monthly_gross_paise, f.monthly_basic_da_paise, f.required_notice_days, f.notice_served_days,
	f.notice_shortfall_days, f.notice_recovery_paise, f.completed_years, f.gratuity_eligible, f.gratuity_paise, f.leave_encashment_days::float8, f.leave_encashment_paise,
	f.loan_recovery_paise, f.advance_recovery_paise, f.uniform_recovery_paise, f.manual_adjustment_paise, f.manual_adjustment_reason,
	f.total_earnings_paise, f.total_recoveries_paise, f.net_payable_paise, f.breakdown_json, f.approved_at, f.settled_at, f.settlement_pdf_minio_key IS NOT NULL, f.created_at
	FROM fnf_settlements f JOIN employees e ON e.company_id=f.company_id AND e.id=f.employee_id
	LEFT JOIN designations g ON g.company_id=e.company_id AND g.id=e.designation_id`

func scanFnf(r pgx.Row) (v finance.FnfView, err error) {
	err = r.Scan(&v.ID, &v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.Designation, &v.DOJ, &v.Status, &v.LastWorkingDay, &v.ExitReason, &v.EncashmentBasis,
		&v.MonthlyGrossPaise, &v.MonthlyBasicDAPaise, &v.RequiredNoticeDays, &v.NoticeServedDays, &v.NoticeShortfallDays, &v.NoticeRecoveryPaise, &v.CompletedYears,
		&v.GratuityEligible, &v.GratuityPaise, &v.LeaveEncashmentDays, &v.LeaveEncashmentPaise, &v.LoanRecoveryPaise, &v.AdvanceRecoveryPaise, &v.UniformRecoveryPaise,
		&v.ManualAdjustmentPaise, &v.ManualAdjustmentReason, &v.TotalEarningsPaise, &v.TotalRecoveriesPaise, &v.NetPayablePaise, &v.Breakdown,
		&v.ApprovedAt, &v.SettledAt, &v.HasPDF, &v.CreatedAt)
	return
}

func fnfArgs(cid uuid.UUID, w finance.FnfWrite) []any {
	v := w.View
	return []any{cid, v.EmployeeID, w.LWD, v.ExitReason, v.EncashmentBasis, v.MonthlyGrossPaise, v.MonthlyBasicDAPaise, v.RequiredNoticeDays, v.NoticeServedDays, v.NoticeShortfallDays,
		v.NoticeRecoveryPaise, v.CompletedYears, v.GratuityEligible, v.GratuityPaise, v.LeaveEncashmentDays, v.LeaveEncashmentPaise, v.LoanRecoveryPaise, v.AdvanceRecoveryPaise,
		v.UniformRecoveryPaise, v.ManualAdjustmentPaise, v.ManualAdjustmentReason, v.TotalEarningsPaise, v.TotalRecoveriesPaise, v.NetPayablePaise, w.Breakdown}
}

func (t *financeTx) InsertFnf(ctx context.Context, w finance.FnfWrite) (id uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `INSERT INTO fnf_settlements (company_id, employee_id, last_working_day, exit_reason, encashment_basis, monthly_gross_paise, monthly_basic_da_paise,
		required_notice_days, notice_served_days, notice_shortfall_days, notice_recovery_paise, completed_years, gratuity_eligible, gratuity_paise, leave_encashment_days,
		leave_encashment_paise, loan_recovery_paise, advance_recovery_paise, uniform_recovery_paise, manual_adjustment_paise, manual_adjustment_reason,
		total_earnings_paise, total_recoveries_paise, net_payable_paise, breakdown_json, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26) RETURNING id`, append(fnfArgs(t.cid, w), w.By)...).Scan(&id)
	return
}

func (t *financeTx) UpdateFnf(ctx context.Context, id uuid.UUID, w finance.FnfWrite) error {
	_, err := t.tx.Exec(ctx, `UPDATE fnf_settlements SET last_working_day=$3, exit_reason=$4, encashment_basis=$5, monthly_gross_paise=$6, monthly_basic_da_paise=$7,
		required_notice_days=$8, notice_served_days=$9, notice_shortfall_days=$10, notice_recovery_paise=$11, completed_years=$12, gratuity_eligible=$13, gratuity_paise=$14,
		leave_encashment_days=$15, leave_encashment_paise=$16, loan_recovery_paise=$17, advance_recovery_paise=$18, uniform_recovery_paise=$19, manual_adjustment_paise=$20,
		manual_adjustment_reason=$21, total_earnings_paise=$22, total_recoveries_paise=$23, net_payable_paise=$24, breakdown_json=$25, status='DRAFT', approved_by=NULL, approved_at=NULL
		WHERE id=$26 AND company_id=$1 AND employee_id=$2`, append(fnfArgs(t.cid, w), id)...)
	return err
}

func (t *financeTx) Fnf(ctx context.Context, id uuid.UUID) (finance.FnfView, error) {
	v, err := scanFnf(t.tx.QueryRow(ctx, fnfSelect+` WHERE f.id=$1 AND f.company_id=$2`, id, t.cid))
	return v, nr(err)
}

func (t *financeTx) Fnfs(ctx context.Context, status string, size, offset int) ([]finance.FnfView, error) {
	rows, err := t.tx.Query(ctx, fnfSelect+` WHERE f.company_id=$1 AND ($2='' OR f.status=$2) ORDER BY f.created_at DESC LIMIT $3 OFFSET $4`, t.cid, status, size, offset)
	return collect(rows, err, scanFnf)
}

func (t *financeTx) FnfForUpdate(ctx context.Context, id uuid.UUID) (status string, emp uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `SELECT status, employee_id FROM fnf_settlements WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, t.cid).Scan(&status, &emp)
	return status, emp, nr(err)
}

func (t *financeTx) ApproveFnfRow(ctx context.Context, id, by uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `UPDATE fnf_settlements SET status='APPROVED', approved_by=$3, approved_at=now() WHERE id=$1 AND company_id=$2`, id, t.cid, by)
	return err
}

func (t *financeTx) ActiveReports(ctx context.Context, emp uuid.UUID) (n int, err error) {
	err = t.tx.QueryRow(ctx, `SELECT count(*) FROM employees WHERE company_id=$1 AND supervisor_id=$2 AND status<>'EXITED'`, t.cid, emp).Scan(&n)
	return
}

// CloseRecoveries closes what the settlement recovers: running loans (and their open
// instalments), unadjusted program advances, and pending finance and uniform recoveries.
func (t *financeTx) CloseRecoveries(ctx context.Context, emp uuid.UUID) error {
	for _, q := range []string{
		`UPDATE loan_repayment_schedule SET paid_paise=emi_paise, status='PREPAID' WHERE company_id=$1 AND employee_id=$2 AND status='PENDING'
			AND loan_id IN (SELECT id FROM employee_loans WHERE company_id=$1 AND employee_id=$2 AND status='DISBURSED' AND outstanding_paise>0)`,
		`UPDATE employee_loans SET outstanding_paise=0, status='CLOSED', closed_at=now() WHERE company_id=$1 AND employee_id=$2 AND status='DISBURSED' AND outstanding_paise>0`,
		`UPDATE program_advances SET adjusted_paise=adjusted_paise+balance_paise, balance_paise=0, status='SETTLED', settlement_mode='PAYROLL', settled_at=now()
			WHERE company_id=$1 AND employee_id=$2 AND status IN ('DISBURSED','PARTIALLY_ADJUSTED') AND balance_paise>0`,
		`UPDATE finance_recoveries SET recovered_paise=amount_paise, status='DEDUCTED' WHERE company_id=$1 AND employee_id=$2 AND status='PENDING' AND amount_paise>recovered_paise`,
		`UPDATE inv_salary_recoveries SET recovered_paise=amount_paise, status='DEDUCTED' WHERE company_id=$1 AND employee_id=$2 AND status='PENDING' AND amount_paise>recovered_paise`,
	} {
		if _, err := t.tx.Exec(ctx, q, t.cid, emp); err != nil {
			return err
		}
	}
	return nil
}

func (t *financeTx) ExitEmployee(ctx context.Context, emp, user uuid.UUID, lwd time.Time, reason string) ([]uuid.UUID, error) {
	if _, err := t.q.SetEmployeeExit(ctx, db.SetEmployeeExitParams{ID: emp, Status: db.EmployeeStatusEXITED, ExitDate: &lwd, ExitReason: &reason}); err != nil {
		return nil, err
	}
	if err := t.q.SetUserStatus(ctx, db.SetUserStatusParams{ID: user, Status: db.UserStatusDISABLED}); err != nil {
		return nil, err
	}
	why := "full-and-final settlement"
	return t.q.RevokeUserSessions(ctx, db.RevokeUserSessionsParams{UserID: user, RevokedReason: &why})
}

func (t *financeTx) CompanyName(ctx context.Context) (name string, err error) {
	err = t.tx.QueryRow(ctx, `SELECT legal_name FROM companies WHERE id=$1`, t.cid).Scan(&name)
	return
}

func (t *financeTx) MarkFnfSettled(ctx context.Context, id, by uuid.UUID, at time.Time, key string) error {
	_, err := t.tx.Exec(ctx, `UPDATE fnf_settlements SET status='SETTLED', settled_by=$3, settled_at=$4, settlement_pdf_minio_key=$5 WHERE id=$1 AND company_id=$2`, id, t.cid, by, at, key)
	return err
}

func (t *financeTx) FnfPDFKey(ctx context.Context, id uuid.UUID) (key *string, code string, err error) {
	err = t.tx.QueryRow(ctx, `SELECT f.settlement_pdf_minio_key, e.emp_code FROM fnf_settlements f JOIN employees e ON e.company_id=f.company_id AND e.id=f.employee_id WHERE f.id=$1 AND f.company_id=$2`, id, t.cid).Scan(&key, &code)
	return key, code, nr(err)
}

// ---------------------------------------------------------------------------
// Masters: notice period per designation, encashable leave types
// ---------------------------------------------------------------------------

func (t *financeTx) NoticePolicies(ctx context.Context, defaultDays int) ([]finance.NoticePolicyView, error) {
	rows, err := t.tx.Query(ctx, `SELECT d.id, d.code, d.name, COALESCE(n.required_notice_days, $2), n.id IS NULL FROM designations d
		LEFT JOIN fnf_notice_policies n ON n.company_id=d.company_id AND n.designation_id=d.id WHERE d.company_id=$1 ORDER BY d.code`, t.cid, defaultDays)
	return collect(rows, err, func(r pgx.Row) (v finance.NoticePolicyView, err error) {
		err = r.Scan(&v.DesignationID, &v.Code, &v.Name, &v.RequiredNoticeDays, &v.IsDefault)
		return
	})
}

func (t *financeTx) DesignationExists(ctx context.Context, id uuid.UUID) (ok bool, err error) {
	err = t.tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM designations WHERE id=$1 AND company_id=$2)`, id, t.cid).Scan(&ok)
	return
}

func (t *financeTx) UpsertNoticePolicy(ctx context.Context, desg uuid.UUID, days int) (v finance.NoticePolicyView, err error) {
	if _, err = t.tx.Exec(ctx, `INSERT INTO fnf_notice_policies (company_id, designation_id, required_notice_days) VALUES ($1,$2,$3)
		ON CONFLICT (company_id, designation_id) DO UPDATE SET required_notice_days=EXCLUDED.required_notice_days, updated_at=now()`, t.cid, desg, days); err != nil {
		return
	}
	err = t.tx.QueryRow(ctx, `SELECT d.id, d.code, d.name, n.required_notice_days, false FROM designations d JOIN fnf_notice_policies n ON n.company_id=d.company_id AND n.designation_id=d.id
		WHERE d.id=$1 AND d.company_id=$2`, desg, t.cid).Scan(&v.DesignationID, &v.Code, &v.Name, &v.RequiredNoticeDays, &v.IsDefault)
	return
}

func (t *financeTx) EncashmentRules(ctx context.Context) ([]finance.EncashmentRuleView, error) {
	rows, err := t.tx.Query(ctx, `SELECT t.id, t.code, t.name, COALESCE(r.max_encashable_days,0)::float8 FROM leave_types t
		LEFT JOIN fnf_encashment_rules r ON r.company_id=t.company_id AND r.leave_type_id=t.id WHERE t.company_id=$1 AND t.tracked ORDER BY t.code`, t.cid)
	return collect(rows, err, func(r pgx.Row) (v finance.EncashmentRuleView, err error) {
		err = r.Scan(&v.LeaveTypeID, &v.Code, &v.Name, &v.MaxEncashableDays)
		return
	})
}

func (t *financeTx) LeaveTypeTracked(ctx context.Context, id uuid.UUID) (tracked bool, err error) {
	err = t.tx.QueryRow(ctx, `SELECT tracked FROM leave_types WHERE id=$1 AND company_id=$2`, id, t.cid).Scan(&tracked)
	return tracked, nr(err)
}

func (t *financeTx) DeleteEncashmentRule(ctx context.Context, lt uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `DELETE FROM fnf_encashment_rules WHERE company_id=$1 AND leave_type_id=$2`, t.cid, lt)
	return err
}

func (t *financeTx) UpsertEncashmentRule(ctx context.Context, lt uuid.UUID, maxDays float64) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO fnf_encashment_rules (company_id, leave_type_id, max_encashable_days) VALUES ($1,$2,$3)
		ON CONFLICT (company_id, leave_type_id) DO UPDATE SET max_encashable_days=EXCLUDED.max_encashable_days, updated_at=now()`, t.cid, lt, maxDays)
	return err
}

func (t *financeTx) EncashmentRule(ctx context.Context, lt uuid.UUID) (v finance.EncashmentRuleView, err error) {
	err = t.tx.QueryRow(ctx, `SELECT t.id, t.code, t.name, COALESCE(r.max_encashable_days,0)::float8 FROM leave_types t
		LEFT JOIN fnf_encashment_rules r ON r.company_id=t.company_id AND r.leave_type_id=t.id WHERE t.id=$1 AND t.company_id=$2`, lt, t.cid).Scan(&v.LeaveTypeID, &v.Code, &v.Name, &v.MaxEncashableDays)
	return
}

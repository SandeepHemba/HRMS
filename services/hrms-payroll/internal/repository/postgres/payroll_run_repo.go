package postgres

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
	"github.com/SandeepHemba/HRMS/shared/domain"
)

const runCols = `id, pay_month, pay_year, to_char(cutoff_start_date,'YYYY-MM-DD'), to_char(cutoff_end_date,'YYYY-MM-DD'), status, total_employees, total_gross_paise, total_deductions_paise, total_net_paise,
	to_char(processed_at,'YYYY-MM-DD"T"HH24:MI:SS"Z"'), to_char(locked_at,'YYYY-MM-DD"T"HH24:MI:SS"Z"'), to_char(paid_at,'YYYY-MM-DD"T"HH24:MI:SS"Z"')`

func scanRun(r pgx.Row) (v payroll.RunView, err error) {
	err = r.Scan(&v.ID, &v.PayMonth, &v.PayYear, &v.CutoffStart, &v.CutoffEnd, &v.Status, &v.TotalEmployees, &v.TotalGross, &v.TotalDeduct, &v.TotalNet, &v.ProcessedAt, &v.LockedAt, &v.PaidAt)
	return
}

func (t *payrollTx) OtherOpenRuns(ctx context.Context, month, year int) (n int, err error) {
	err = t.tx.QueryRow(ctx, `SELECT count(*) FROM payroll_runs WHERE company_id=$1 AND status IN ('DRAFT','PROCESSED') AND NOT (pay_month=$2 AND pay_year=$3)`, t.cid, month, year).Scan(&n)
	return
}

func (t *payrollTx) RunForPeriodUpdate(ctx context.Context, month, year int) (*payroll.RunKey, error) {
	var k payroll.RunKey
	err := t.tx.QueryRow(ctx, `SELECT id, status FROM payroll_runs WHERE company_id=$1 AND pay_month=$2 AND pay_year=$3 FOR UPDATE`, t.cid, month, year).Scan(&k.ID, &k.Status)
	if nr(err) == domain.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &k, nil
}

// ReleaseReservations frees everything a (re)generated run had reserved.
func (t *payrollTx) ReleaseReservations(ctx context.Context, rid uuid.UUID) error {
	if _, err := t.tx.Exec(ctx, `UPDATE payroll_salary_holds SET release_run_id=NULL WHERE company_id=$1 AND release_run_id=$2 AND paid_at IS NULL`, t.cid, rid); err != nil {
		return err
	}
	if _, err := t.tx.Exec(ctx, `UPDATE payroll_arrears SET applied_run_id=NULL WHERE company_id=$1 AND applied_run_id=$2 AND status='PENDING'`, t.cid, rid); err != nil {
		return err
	}
	if _, err := t.tx.Exec(ctx, `UPDATE inv_salary_recoveries SET reserved_paise=0, payroll_run_id=NULL WHERE company_id=$1 AND payroll_run_id=$2 AND status='PENDING'`, t.cid, rid); err != nil {
		return err
	}
	// queued missed-attendance pay stays queued and becomes available to the regenerated run again
	if _, err := t.tx.Exec(ctx, `UPDATE payroll_retro_adjustments SET applied_run_id=NULL WHERE company_id=$1 AND applied_run_id=$2 AND status='QUEUED_NEXT_RUN'`, t.cid, rid); err != nil {
		return err
	}
	for _, tbl := range []string{payroll.ReserveLoanSchedule, payroll.ReserveFinanceRecovery} {
		if _, err := t.tx.Exec(ctx, `UPDATE `+tbl+` SET reserved_paise=0, payroll_run_id=NULL WHERE company_id=$1 AND payroll_run_id=$2 AND status='PENDING'`, t.cid, rid); err != nil {
			return err
		}
	}
	return nil
}

func (t *payrollTx) InsertDraftRun(ctx context.Context, id uuid.UUID, month, year int) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO payroll_runs (id, company_id, pay_month, pay_year, cutoff_start_date, cutoff_end_date, status)
		VALUES ($1,$2,$3,$4,CURRENT_DATE,CURRENT_DATE,'DRAFT')`, id, t.cid, month, year)
	return err
}

func (t *payrollTx) ClearItems(ctx context.Context, runID uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `DELETE FROM payroll_items WHERE run_id=$1`, runID)
	return err
}

func (t *payrollTx) SetRunTotals(ctx context.Context, runID uuid.UUID, start, end time.Time, employees int, gross, deduct, net int64, settings []payroll.SettingsView) error {
	_, err := t.tx.Exec(ctx, `UPDATE payroll_runs SET cutoff_start_date=$2, cutoff_end_date=$3, total_employees=$4, total_gross_paise=$5, total_deductions_paise=$6, total_net_paise=$7, settings_json=$8
		WHERE id=$1`, runID, start, end, employees, gross, deduct, net, jsonb(settings))
	return err
}

// SaveItem stores one computed item with its pay lines.
func (t *payrollTx) SaveItem(ctx context.Context, runID uuid.UUID, it payroll.CalcItem) error {
	var iid uuid.UUID
	if err := t.tx.QueryRow(ctx, `INSERT INTO payroll_items (company_id, run_id, employee_id, paid_days, lop_days, overtime_minutes, basis_days, gross_paise, taxable_gross_paise,
		total_deductions_paise, net_paise, tds_paise, employer_cost_paise, snapshot) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) RETURNING id`,
		t.cid, runID, it.Emp.ID, it.PaidDays, it.LOPDays, it.OTMinutes, it.Basis, it.Gross, it.Taxable, it.Deduct, it.Net, it.TDS, it.EmployerCost, jsonb(it.Snapshot)).Scan(&iid); err != nil {
		return err
	}
	for _, l := range it.Lines {
		if _, err := t.tx.Exec(ctx, `INSERT INTO payroll_item_lines (company_id, item_id, head_code, head_name, head_type, amount_paise, note, display_order) VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),$8)`,
			t.cid, iid, l.Code, l.Name, l.Type, l.Amount, l.Note, l.Order); err != nil {
			return err
		}
	}
	return nil
}

func (t *payrollTx) Run(ctx context.Context, id uuid.UUID) (payroll.RunView, error) {
	v, err := scanRun(t.tx.QueryRow(ctx, `SELECT `+runCols+` FROM payroll_runs WHERE id=$1 AND company_id=$2`, id, t.cid))
	return v, nr(err)
}

func (t *payrollTx) RunForUpdate(ctx context.Context, id uuid.UUID) (payroll.RunView, error) {
	v, err := scanRun(t.tx.QueryRow(ctx, `SELECT `+runCols+` FROM payroll_runs WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, t.cid))
	return v, nr(err)
}

func (t *payrollTx) RunPeriod(ctx context.Context, id uuid.UUID) (status string, month, year int, err error) {
	err = t.tx.QueryRow(ctx, `SELECT status, pay_month, pay_year FROM payroll_runs WHERE id=$1 AND company_id=$2`, id, t.cid).Scan(&status, &month, &year)
	return status, month, year, nr(err)
}

func (t *payrollTx) Runs(ctx context.Context) ([]payroll.RunView, error) {
	rows, err := t.tx.Query(ctx, `SELECT `+runCols+` FROM payroll_runs WHERE company_id=$1 ORDER BY pay_year DESC, pay_month DESC LIMIT 60`, t.cid)
	return collect(rows, err, scanRun)
}

func (t *payrollTx) RunItems(ctx context.Context, runID uuid.UUID) ([]payroll.ItemView, error) {
	rows, err := t.tx.Query(ctx, `SELECT i.id, i.employee_id, e.emp_code, trim(e.first_name || ' ' || e.last_name), i.paid_days::float8, i.lop_days::float8, i.overtime_minutes, i.basis_days,
			i.gross_paise, i.total_deductions_paise, i.net_paise, i.tds_paise, i.employer_cost_paise, i.status, i.payslip_minio_key IS NOT NULL,
			COALESCE(i.snapshot->'warnings', '[]'::jsonb), i.payout_status, COALESCE(i.hold_reason,''), COALESCE(h.release_method,''), h.released_at, h.paid_at IS NOT NULL, COALESCE(i.snapshot->'segments', 'null'::jsonb), e.project_id, COALESCE(pr.code,'')
		FROM payroll_items i JOIN employees e ON e.id=i.employee_id
		LEFT JOIN projects pr ON pr.id=e.project_id
		LEFT JOIN payroll_salary_holds h ON h.run_id=i.run_id AND h.employee_id=i.employee_id WHERE i.company_id=$1 AND i.run_id=$2 ORDER BY e.emp_code`, t.cid, runID)
	return collect(rows, err, func(r pgx.Row) (v payroll.ItemView, err error) {
		var id uuid.UUID
		var warnings, segments []byte
		if err = r.Scan(&id, &v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.PaidDays, &v.LOPDays, &v.OTMinutes, &v.BasisDays, &v.Gross, &v.Deductions, &v.Net, &v.TDS, &v.EmployerCost, &v.Status, &v.HasPayslip, &warnings, &v.PayoutStatus, &v.HoldReason, &v.ReleaseMethod, &v.ReleasedAt, &v.ReleasePaid, &segments, &v.ProjectID, &v.ProjectCode); err != nil {
			return
		}
		v.ID, v.Warnings = &id, []string{}
		_ = json.Unmarshal(warnings, &v.Warnings)
		_ = json.Unmarshal(segments, &v.Segments)
		return
	})
}

func (t *payrollTx) ItemLines(ctx context.Context, itemID uuid.UUID) ([]payroll.LineView, error) {
	rows, err := t.tx.Query(ctx, `SELECT head_code, head_name, head_type, amount_paise, COALESCE(note,'') FROM payroll_item_lines WHERE item_id=$1 ORDER BY head_type = 'EMPLOYER_CONTRIBUTION', head_type = 'DEDUCTION', display_order, head_code`, itemID)
	return collect(rows, err, func(r pgx.Row) (l payroll.LineView, err error) {
		err = r.Scan(&l.Code, &l.Name, &l.Type, &l.AmountPaise, &l.Note)
		return
	})
}

// MarkProcessed moves a DRAFT run to PROCESSED; domain.ErrNoRows when it is no longer a DRAFT.
func (t *payrollTx) MarkProcessed(ctx context.Context, id, by uuid.UUID) (payroll.RunView, error) {
	v, err := scanRun(t.tx.QueryRow(ctx, `UPDATE payroll_runs SET status='PROCESSED', processed_by=$3, processed_at=now() WHERE id=$1 AND company_id=$2 AND status='DRAFT' RETURNING `+runCols, id, t.cid, by))
	return v, nr(err)
}

func (t *payrollTx) Company(ctx context.Context) (co payroll.CompanyInfo, err error) {
	err = t.tx.QueryRow(ctx, `SELECT legal_name, gstin, registered_address, COALESCE(city,'') FROM companies WHERE id=$1`, t.cid).Scan(&co.Name, &co.GSTIN, &co.Address, &co.City)
	return
}

func (t *payrollTx) LockItems(ctx context.Context, runID uuid.UUID) ([]payroll.LockItem, error) {
	rows, err := t.tx.Query(ctx, `SELECT i.id, i.employee_id, e.emp_code, i.paid_days::float8, i.lop_days::float8, i.overtime_minutes, i.basis_days, i.gross_paise, i.total_deductions_paise, i.net_paise, i.snapshot
		FROM payroll_items i JOIN employees e ON e.id=i.employee_id WHERE i.run_id=$1`, runID)
	return collect(rows, err, func(r pgx.Row) (x payroll.LockItem, err error) {
		err = r.Scan(&x.ID, &x.Emp, &x.Code, &x.PaidDays, &x.LOPDays, &x.OT, &x.Basis, &x.Gross, &x.Deduct, &x.Net, &x.Snapshot)
		return
	})
}

func (t *payrollTx) FinalizeItem(ctx context.Context, itemID uuid.UUID, key string) error {
	_, err := t.tx.Exec(ctx, `UPDATE payroll_items SET payslip_minio_key=$2, status='FINAL' WHERE id=$1`, itemID, key)
	return err
}

// SettleReservations converts what the run reserved into recoveries, in one ordered step:
// uniform recoveries, loan balances (a loan with nothing left closes), loan instalments,
// program-advance recoveries, then arrears become APPLIED.
func (t *payrollTx) SettleReservations(ctx context.Context, id uuid.UUID) error {
	if _, err := t.tx.Exec(ctx, `UPDATE inv_salary_recoveries SET recovered_paise = recovered_paise + reserved_paise, reserved_paise = 0,
			status = CASE WHEN recovered_paise + reserved_paise >= amount_paise THEN 'DEDUCTED' ELSE 'PENDING' END, payroll_run_id = NULL
		WHERE company_id=$1 AND payroll_run_id=$2 AND status='PENDING'`, t.cid, id); err != nil {
		return err
	}
	// Loan instalments: the loan balance falls by what this run deducted; a loan with nothing left closes.
	if _, err := t.tx.Exec(ctx, `UPDATE employee_loans l SET outstanding_paise = l.outstanding_paise - x.r,
			status = CASE WHEN l.outstanding_paise - x.r <= 0 THEN 'CLOSED' ELSE l.status END, closed_at = CASE WHEN l.outstanding_paise - x.r <= 0 THEN now() ELSE l.closed_at END
		FROM (SELECT loan_id, sum(reserved_paise) r FROM loan_repayment_schedule WHERE company_id=$1 AND payroll_run_id=$2 AND reserved_paise > 0 GROUP BY loan_id) x
		WHERE l.id = x.loan_id AND l.company_id=$1`, t.cid, id); err != nil {
		return err
	}
	if _, err := t.tx.Exec(ctx, `UPDATE loan_repayment_schedule SET paid_paise = paid_paise + reserved_paise, reserved_paise = 0,
			status = CASE WHEN paid_paise + reserved_paise >= emi_paise THEN 'DEDUCTED' ELSE 'PENDING' END, payroll_run_id = NULL
		WHERE company_id=$1 AND payroll_run_id=$2 AND status='PENDING'`, t.cid, id); err != nil {
		return err
	}
	if _, err := t.tx.Exec(ctx, `UPDATE finance_recoveries SET recovered_paise = recovered_paise + reserved_paise, reserved_paise = 0,
			status = CASE WHEN recovered_paise + reserved_paise >= amount_paise THEN 'DEDUCTED' ELSE 'PENDING' END, payroll_run_id = NULL
		WHERE company_id=$1 AND payroll_run_id=$2 AND status='PENDING'`, t.cid, id); err != nil {
		return err
	}
	_, err := t.tx.Exec(ctx, `UPDATE payroll_arrears SET status='APPLIED' WHERE company_id=$1 AND applied_run_id=$2 AND status='PENDING'`, t.cid, id)
	return err
}

func (t *payrollTx) MarkLocked(ctx context.Context, id, by uuid.UUID) (payroll.RunView, error) {
	v, err := scanRun(t.tx.QueryRow(ctx, `UPDATE payroll_runs SET status='LOCKED', locked_by=$3, locked_at=now() WHERE id=$1 AND company_id=$2 RETURNING `+runCols, id, t.cid, by))
	return v, nr(err)
}

func (t *payrollTx) MarkPaid(ctx context.Context, id uuid.UUID) (payroll.RunView, error) {
	v, err := scanRun(t.tx.QueryRow(ctx, `UPDATE payroll_runs SET status='PAID', paid_at=now() WHERE id=$1 RETURNING `+runCols, id))
	return v, nr(err)
}

// ---------------------------------------------------------------------------
// Employee self-service payslips
// ---------------------------------------------------------------------------

const slipCols = `i.id, r.pay_month, r.pay_year, i.paid_days::float8, i.lop_days::float8, i.gross_paise, i.total_deductions_paise, i.net_paise, i.payslip_minio_key IS NOT NULL`

func scanSlip(r pgx.Row) (v payroll.PayslipSummary, err error) {
	err = r.Scan(&v.ID, &v.PayMonth, &v.PayYear, &v.PaidDays, &v.LOPDays, &v.Gross, &v.Deductions, &v.Net, &v.HasPDF)
	return
}

func (t *payrollTx) MyPayslips(ctx context.Context, emp uuid.UUID) ([]payroll.PayslipSummary, error) {
	rows, err := t.tx.Query(ctx, `SELECT `+slipCols+`
		FROM payroll_items i JOIN payroll_runs r ON r.id=i.run_id WHERE i.company_id=$1 AND i.employee_id=$2 AND r.status IN ('LOCKED','PAID') ORDER BY r.pay_year DESC, r.pay_month DESC`, t.cid, emp)
	return collect(rows, err, scanSlip)
}

func (t *payrollTx) MyPayslip(ctx context.Context, itemID, emp uuid.UUID) (payroll.PayslipSummary, error) {
	v, err := scanSlip(t.tx.QueryRow(ctx, `SELECT `+slipCols+`
		FROM payroll_items i JOIN payroll_runs r ON r.id=i.run_id WHERE i.id=$1 AND i.company_id=$2 AND i.employee_id=$3 AND r.status IN ('LOCKED','PAID')`, itemID, t.cid, emp))
	if err != nil {
		return v, nr(err)
	}
	var segments []byte
	err = t.tx.QueryRow(ctx, `SELECT COALESCE(snapshot->'segments', 'null'::jsonb) FROM payroll_items WHERE id=$1 AND company_id=$2`, itemID, t.cid).Scan(&segments)
	_ = json.Unmarshal(segments, &v.Segments)
	return v, err
}

func (t *payrollTx) PayslipFile(ctx context.Context, itemID, emp uuid.UUID) (key, code string, month, year int, err error) {
	err = t.tx.QueryRow(ctx, `SELECT i.payslip_minio_key, e.emp_code, r.pay_month, r.pay_year FROM payroll_items i JOIN payroll_runs r ON r.id=i.run_id JOIN employees e ON e.id=i.employee_id
		WHERE i.id=$1 AND i.company_id=$2 AND i.employee_id=$3 AND r.status IN ('LOCKED','PAID') AND i.payslip_minio_key IS NOT NULL`, itemID, t.cid, emp).Scan(&key, &code, &month, &year)
	return key, code, month, year, nr(err)
}

// ---------------------------------------------------------------------------
// Statutory exports, bonus register and annual statement
// ---------------------------------------------------------------------------

func (t *payrollTx) ExportRows(ctx context.Context, runID uuid.UUID) ([]payroll.ExportRow, error) {
	rows, err := t.tx.Query(ctx, `SELECT i.id, i.employee_id, e.emp_code, trim(e.first_name || ' ' || e.last_name), i.paid_days::float8, i.lop_days::float8, i.gross_paise,
			i.total_deductions_paise, i.net_paise, i.tds_paise, i.snapshot, p.bank_account_enc, e.status::text, e.exit_date, i.payout_status, e.project_id
		FROM payroll_items i JOIN employees e ON e.id=i.employee_id LEFT JOIN employee_payroll_profiles p ON p.employee_id=i.employee_id
		WHERE i.run_id=$1 ORDER BY e.emp_code`, runID)
	return collect(rows, err, func(r pgx.Row) (x payroll.ExportRow, err error) {
		err = r.Scan(&x.ID, &x.EmpID, &x.Code, &x.Name, &x.PaidDays, &x.LOPDays, &x.Gross, &x.Deduct, &x.Net, &x.TDS, &x.Snapshot, &x.EncryptedAccount, &x.Status, &x.ExitDate, &x.Payout, &x.ProjectID)
		return
	})
}

func (t *payrollTx) BonusRows(ctx context.Context, from, to int) ([]payroll.BonusRow, error) {
	rows, err := t.tx.Query(ctx, `SELECT e.emp_code, trim(e.first_name || ' ' || e.last_name), COALESCE(d.name,''),
			count(DISTINCT i.id),
			count(DISTINCT i.id) FILTER (WHERE l.head_code='BONUS_ACCRUAL' AND l.amount_paise>0),
			COALESCE(sum(l.amount_paise) FILTER (WHERE l.head_code='BONUS_ACCRUAL'),0)::bigint,
			COALESCE(sum(l.amount_paise) FILTER (WHERE l.head_code='BONUS' AND l.head_type='EARNING'),0)::bigint
		FROM payroll_items i
		JOIN payroll_runs r ON r.id=i.run_id AND r.company_id=i.company_id
		JOIN employees e ON e.id=i.employee_id AND e.company_id=i.company_id
		LEFT JOIN designations d ON d.id=e.designation_id AND d.company_id=e.company_id
		LEFT JOIN payroll_item_lines l ON l.item_id=i.id AND l.company_id=i.company_id
		WHERE i.company_id=$1 AND r.status <> 'DRAFT' AND r.pay_year*100 + r.pay_month BETWEEN $2 AND $3
		GROUP BY e.id, e.emp_code, 2, 3 ORDER BY e.emp_code`, t.cid, from, to)
	return collect(rows, err, func(r pgx.Row) (x payroll.BonusRow, err error) {
		err = r.Scan(&x.Code, &x.Name, &x.Designation, &x.Months, &x.Eligible, &x.Accrued, &x.Paid)
		return
	})
}

func (t *payrollTx) AnnualEmployee(ctx context.Context, emp uuid.UUID) (e payroll.AnnualEmployee, err error) {
	err = t.tx.QueryRow(ctx, `SELECT e.emp_code, trim(e.first_name || ' ' || e.last_name), e.doj, COALESCE(d.name,'')
		FROM employees e LEFT JOIN designations d ON d.id=e.designation_id AND d.company_id=e.company_id WHERE e.id=$1 AND e.company_id=$2`, emp, t.cid).Scan(&e.Code, &e.Name, &e.DOJ, &e.Designation)
	return e, nr(err)
}

func (t *payrollTx) Letterhead(ctx context.Context) (ci payroll.CompanyInfo, err error) {
	err = t.tx.QueryRow(ctx, `SELECT COALESCE(trade_name, legal_name), COALESCE(gstin,''), COALESCE(registered_address,'') FROM companies WHERE id=$1`, t.cid).Scan(&ci.Name, &ci.GSTIN, &ci.Address)
	return
}

func (t *payrollTx) AnnualItems(ctx context.Context, emp uuid.UUID, from, to int) ([]payroll.AnnualItem, error) {
	rows, err := t.tx.Query(ctx, `SELECT i.id, r.pay_month, r.pay_year, i.paid_days::float8, i.lop_days::float8, i.gross_paise, i.total_deductions_paise, i.net_paise, i.tds_paise, i.taxable_gross_paise, i.snapshot
		FROM payroll_items i JOIN payroll_runs r ON r.id=i.run_id AND r.company_id=i.company_id
		WHERE i.company_id=$1 AND i.employee_id=$2 AND r.status IN ('LOCKED','PAID') AND r.pay_year*100 + r.pay_month BETWEEN $3 AND $4
		ORDER BY r.pay_year, r.pay_month`, t.cid, emp, from, to)
	return collect(rows, err, func(r pgx.Row) (x payroll.AnnualItem, err error) {
		m := &x.Month
		err = r.Scan(&x.ID, &m.PayMonth, &m.PayYear, &m.PaidDays, &m.LOPDays, &m.Gross, &m.Deductions, &m.Net, &m.TDS, &x.Taxable, &x.Snapshot)
		return
	})
}

func (t *payrollTx) Arrears(ctx context.Context, status string) ([]payroll.ArrearView, error) {
	rows, err := t.tx.Query(ctx, `SELECT a.id, a.employee_id, e.emp_code, trim(e.first_name || ' ' || e.last_name), a.kind, a.source_month, a.source_year, a.reason, a.lop_delta::float8, a.delta_paise, a.status
		FROM payroll_arrears a JOIN employees e ON e.id=a.employee_id WHERE a.company_id=$1 AND ($2='' OR a.status=$2) ORDER BY a.created_at DESC LIMIT 300`, t.cid, status)
	return collect(rows, err, func(r pgx.Row) (v payroll.ArrearView, err error) {
		err = r.Scan(&v.ID, &v.EmployeeID, &v.EmpCode, &v.Name, &v.Kind, &v.SourceMonth, &v.SourceYear, &v.Reason, &v.LOPDelta, &v.DeltaPaise, &v.Status)
		return
	})
}

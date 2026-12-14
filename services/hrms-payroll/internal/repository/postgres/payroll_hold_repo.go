package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
)

func (t *payrollTx) flagPayslip(ctx context.Context, run, emp uuid.UUID, status, reason string) error {
	_, err := t.tx.Exec(ctx, `UPDATE payroll_items SET payout_status=$4, hold_reason=NULLIF($5,'') WHERE company_id=$1 AND run_id=$2 AND employee_id=$3`, t.cid, run, emp, status, reason)
	return err
}

func (t *payrollTx) Hold(ctx context.Context, run, emp, by uuid.UUID, reason string) error {
	if _, err := t.tx.Exec(ctx, `INSERT INTO payroll_salary_holds (company_id, run_id, employee_id, reason, held_by) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (run_id, employee_id) DO UPDATE SET reason=EXCLUDED.reason, held_by=EXCLUDED.held_by, held_at=now()
		WHERE payroll_salary_holds.status='ON_HOLD'`, t.cid, run, emp, reason, by); err != nil {
		return err
	}
	return t.flagPayslip(ctx, run, emp, payroll.PayoutOnHold, reason)
}

func (t *payrollTx) Unhold(ctx context.Context, run, emp uuid.UUID) error {
	if _, err := t.tx.Exec(ctx, `DELETE FROM payroll_salary_holds WHERE company_id=$1 AND run_id=$2 AND employee_id=$3 AND status='ON_HOLD'`, t.cid, run, emp); err != nil {
		return err
	}
	return t.flagPayslip(ctx, run, emp, payroll.PayoutPayable, "")
}

func (t *payrollTx) HoldOf(ctx context.Context, run, emp uuid.UUID) (h payroll.HoldRecord, err error) {
	err = t.tx.QueryRow(ctx, `SELECT status, reason, paid_at IS NOT NULL FROM payroll_salary_holds WHERE company_id=$1 AND run_id=$2 AND employee_id=$3`, t.cid, run, emp).
		Scan(&h.Status, &h.Reason, &h.Paid)
	return h, nr(err)
}

func (t *payrollTx) ApplyHolds(ctx context.Context, run uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `UPDATE payroll_items i SET payout_status=h.status, hold_reason=h.reason FROM payroll_salary_holds h
		WHERE i.company_id=$1 AND i.run_id=$2 AND h.company_id=i.company_id AND h.run_id=i.run_id AND h.employee_id=i.employee_id`, t.cid, run)
	return err
}

func (t *payrollTx) Release(ctx context.Context, run, emp, by uuid.UUID, method string) error {
	if _, err := t.tx.Exec(ctx, `UPDATE payroll_salary_holds SET status='RELEASED', release_method=$4, released_by=$5, released_at=now()
		WHERE company_id=$1 AND run_id=$2 AND employee_id=$3 AND status='ON_HOLD'`, t.cid, run, emp, method, by); err != nil {
		return err
	}
	_, err := t.tx.Exec(ctx, `UPDATE payroll_items SET payout_status='RELEASED' WHERE company_id=$1 AND run_id=$2 AND employee_id=$3`, t.cid, run, emp)
	return err
}

func (t *payrollTx) MarkHoldPaid(ctx context.Context, run, emp uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `UPDATE payroll_salary_holds SET paid_at=now() WHERE company_id=$1 AND run_id=$2 AND employee_id=$3 AND status='RELEASED'`, t.cid, run, emp)
	return err
}

func (t *payrollTx) ReleasedHolds(ctx context.Context, month, year int) ([]payroll.ReleasedHold, error) {
	rows, err := t.tx.Query(ctx, `SELECT h.id, h.employee_id, r.pay_month, r.pay_year, i.net_paise
		FROM payroll_salary_holds h
		JOIN payroll_runs r ON r.id=h.run_id
		JOIN payroll_items i ON i.run_id=h.run_id AND i.employee_id=h.employee_id
		LEFT JOIN payroll_runs c ON c.id=h.release_run_id
		WHERE h.company_id=$1 AND h.release_method='NEXT_RUN' AND h.paid_at IS NULL AND i.net_paise > 0
		  AND r.pay_year*12 + r.pay_month < $3*12 + $2
		  AND (h.release_run_id IS NULL OR (c.pay_month=$2 AND c.pay_year=$3))
		ORDER BY r.pay_year, r.pay_month`, t.cid, month, year)
	return collect(rows, err, func(r pgx.Row) (x payroll.ReleasedHold, err error) {
		err = r.Scan(&x.ID, &x.Emp, &x.SourceMonth, &x.SourceYear, &x.Net)
		return
	})
}

func (t *payrollTx) ReserveHold(ctx context.Context, id, run uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `UPDATE payroll_salary_holds SET release_run_id=$3 WHERE id=$1 AND company_id=$2 AND paid_at IS NULL`, id, t.cid, run)
	return err
}

func (t *payrollTx) SettleHolds(ctx context.Context, run uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `UPDATE payroll_salary_holds h SET paid_at=now() WHERE h.company_id=$1 AND h.release_run_id=$2 AND h.paid_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM payroll_items i WHERE i.run_id=$2 AND i.employee_id=h.employee_id AND i.payout_status='ON_HOLD')`, t.cid, run)
	return err
}

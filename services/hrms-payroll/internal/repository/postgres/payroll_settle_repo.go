package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
)

func (t *payrollTx) ClosedPeriod(ctx context.Context, date time.Time) (p payroll.ClosedPeriod, ok bool, err error) {
	err = t.tx.QueryRow(ctx, `SELECT pay_month, pay_year, status::text FROM payroll_runs WHERE company_id = $1 AND status IN ('PROCESSED', 'LOCKED', 'PAID')
		AND $2::date BETWEEN cutoff_start_date AND cutoff_end_date LIMIT 1`, t.cid, date).Scan(&p.Month, &p.Year, &p.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, false, nil
	}
	return p, err == nil, err
}

func (t *payrollTx) EmployeeRef(ctx context.Context, id *uuid.UUID, code string) (out uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `SELECT id FROM employees WHERE company_id = $1 AND (id = $2 OR ($2::uuid IS NULL AND lower(emp_code) = lower($3)))`,
		t.cid, id, code).Scan(&out)
	return out, nr(err)
}

func (t *payrollTx) Supervises(ctx context.Context, userID, employeeID uuid.UUID) (yes bool, err error) {
	err = t.tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM employees e JOIN employees me ON me.id = e.supervisor_id
		WHERE e.company_id = $1 AND e.id = $3 AND me.user_id = $2 AND e.user_id <> $2)`, t.cid, userID, employeeID).Scan(&yes)
	return yes, err
}

func (t *payrollTx) RetroOfDate(ctx context.Context, employeeID uuid.UUID, date time.Time) (id uuid.UUID, status string, found bool, err error) {
	err = t.tx.QueryRow(ctx, `SELECT a.id, a.status FROM payroll_retro_adjustments a
		JOIN payroll_retro_adjustment_days d ON d.adjustment_id = a.id AND d.business_date = $3
		WHERE a.company_id = $1 AND a.employee_id = $2 AND a.status IN ('PENDING', 'VOID', 'QUEUED_NEXT_RUN')
		ORDER BY a.status = 'QUEUED_NEXT_RUN', a.created_at DESC LIMIT 1`, t.cid, employeeID, date).Scan(&id, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return id, "", false, nil
	}
	return id, status, err == nil, err
}

func (t *payrollTx) SetRetroOffCycle(ctx context.Context, id uuid.UUID) (bool, error) {
	tag, err := t.tx.Exec(ctx, `UPDATE payroll_retro_adjustments SET disbursement = 'OFF_CYCLE', updated_at = now() WHERE company_id = $1 AND id = $2 AND status = 'PENDING'`, t.cid, id)
	return tag.RowsAffected() == 1, err
}

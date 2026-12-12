package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
)

const manualCols = `m.id, m.employee_id, m.line_type, m.head_code, m.label, m.amount_paise, m.note`

func scanManual(r pgx.Row) (x payroll.ManualRecord, err error) {
	err = r.Scan(&x.ID, &x.Emp, &x.Type, &x.Head, &x.Label, &x.Amount, &x.Note)
	return
}

func (t *payrollTx) ManualLines(ctx context.Context, month, year int) ([]payroll.ManualRecord, error) {
	rows, err := t.tx.Query(ctx, `SELECT `+manualCols+` FROM payroll_manual_lines m JOIN payroll_runs r ON r.id=m.run_id AND r.company_id=m.company_id
		WHERE m.company_id=$1 AND r.pay_month=$2 AND r.pay_year=$3 ORDER BY m.created_at, m.id`, t.cid, month, year)
	return collect(rows, err, scanManual)
}

func (t *payrollTx) InsertManualLine(ctx context.Context, run, by uuid.UUID, r payroll.ManualRecord) (id uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `INSERT INTO payroll_manual_lines (company_id, run_id, employee_id, line_type, head_code, label, amount_paise, note, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, t.cid, run, r.Emp, r.Type, r.Head, r.Label, r.Amount, r.Note, by).Scan(&id)
	return
}

func (t *payrollTx) UpdateManualLine(ctx context.Context, run uuid.UUID, r payroll.ManualRecord) (payroll.ManualRecord, error) {
	prev, err := scanManual(t.tx.QueryRow(ctx, `SELECT `+manualCols+` FROM payroll_manual_lines m WHERE m.id=$1 AND m.run_id=$2 AND m.company_id=$3 FOR UPDATE`, r.ID, run, t.cid))
	if err != nil {
		return prev, nr(err)
	}
	_, err = t.tx.Exec(ctx, `UPDATE payroll_manual_lines SET line_type=$4, head_code=$5, label=$6, amount_paise=$7, note=$8 WHERE id=$1 AND run_id=$2 AND company_id=$3`,
		r.ID, run, t.cid, r.Type, r.Head, r.Label, r.Amount, r.Note)
	return prev, err
}

func (t *payrollTx) DeleteManualLine(ctx context.Context, run, id uuid.UUID) (payroll.ManualRecord, error) {
	v, err := scanManual(t.tx.QueryRow(ctx, `DELETE FROM payroll_manual_lines m WHERE m.id=$1 AND m.run_id=$2 AND m.company_id=$3 RETURNING `+manualCols, id, run, t.cid))
	return v, nr(err)
}

// InsertCarriedRecovery queues an over-payment this run could not recover for the next one.
func (t *payrollTx) InsertCarriedRecovery(ctx context.Context, emp uuid.UUID, month, year int, reason string, paise int64, by uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO payroll_arrears (company_id, employee_id, kind, source_month, source_year, reason, delta_paise, created_by)
		VALUES ($1,$2,'MANUAL',$3,$4,$5,$6,$7)`, t.cid, emp, month, year, reason, -paise, by)
	return err
}

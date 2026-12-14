package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
)

// A claim lapses after five minutes, far longer than one send takes (the SMTP client gives up after 30 s).
const dispatchLive = `COALESCE(d.claimed_at > now() - interval '5 minutes', false)`

func (t *payrollTx) DispatchItems(ctx context.Context, run uuid.UUID) ([]payroll.DispatchItem, error) {
	rows, err := t.tx.Query(ctx, `SELECT i.id, i.employee_id, e.emp_code, trim(e.first_name||' '||e.last_name), COALESCE(e.email::text,''), i.payout_status,
			COALESCE(d.status,'NOT_SENT'), `+dispatchLive+`, d.sent_at, COALESCE(d.error,''), COALESCE(d.attempts,0), COALESCE(i.payslip_minio_key,'')
		FROM payroll_items i JOIN employees e ON e.id=i.employee_id
		LEFT JOIN payroll_payslip_dispatch d ON d.run_id=i.run_id AND d.employee_id=i.employee_id
		WHERE i.run_id=$1 AND i.company_id=$2 ORDER BY e.emp_code`, run, t.cid)
	return collect(rows, err, func(r pgx.Row) (v payroll.DispatchItem, err error) {
		err = r.Scan(&v.ItemID, &v.EmployeeID, &v.EmpCode, &v.Name, &v.Email, &v.PayoutStatus, &v.Status, &v.Sending, &v.SentAt, &v.Error, &v.Attempts, &v.Key)
		return
	})
}

func (t *payrollTx) ClaimDispatch(ctx context.Context, run, batch uuid.UUID, emps []uuid.UUID) ([]uuid.UUID, error) {
	rows, err := t.tx.Query(ctx, `INSERT INTO payroll_payslip_dispatch AS d (company_id, run_id, employee_id, batch_id, claimed_at)
		SELECT $1, $2, x, $3, now() FROM unnest($4::uuid[]) x
		ON CONFLICT (run_id, employee_id) DO UPDATE SET batch_id=$3, claimed_at=now()
			WHERE d.status <> 'SENT' AND NOT `+dispatchLive+`
		RETURNING employee_id`, t.cid, run, batch, emps)
	return collect(rows, err, func(r pgx.Row) (id uuid.UUID, err error) {
		err = r.Scan(&id)
		return
	})
}

func (t *payrollTx) HoldClaim(ctx context.Context, run, batch, emp uuid.UUID) (bool, error) {
	tag, err := t.tx.Exec(ctx, `UPDATE payroll_payslip_dispatch SET claimed_at=now() WHERE company_id=$1 AND run_id=$2 AND employee_id=$3 AND batch_id=$4 AND status <> 'SENT'`, t.cid, run, emp, batch)
	return tag.RowsAffected() == 1, err
}

func (t *payrollTx) FinishDispatch(ctx context.Context, run, batch, emp uuid.UUID, status, to, errText string) error {
	_, err := t.tx.Exec(ctx, `UPDATE payroll_payslip_dispatch SET status=$5, sent_to=$6, error=$7, attempts=attempts+1, claimed_at=NULL,
			sent_at=CASE WHEN $5='SENT' THEN now() END
		WHERE company_id=$1 AND run_id=$2 AND employee_id=$3 AND batch_id=$4`, t.cid, run, emp, batch, status, to, errText)
	return err
}

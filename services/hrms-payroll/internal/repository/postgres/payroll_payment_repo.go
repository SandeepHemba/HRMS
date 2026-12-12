package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
)

// Payment ledger and missed-attendance provenance, read for payslips, histories and receipts.

const paymentSelect = `SELECT p.id, p.kind, p.amount_paise, COALESCE(p.payment_mode,''), COALESCE(p.payment_reference,''), COALESCE(to_char(p.paid_on,'YYYY-MM-DD'),''), p.status,
		COALESCE(p.note,''), COALESCE((SELECT u.full_name FROM users u WHERE u.id = p.created_by),''), COALESCE((SELECT u.full_name FROM users u WHERE u.id = p.paid_by),''),
		p.run_id, p.retro_adjustment_id, p.created_at
	FROM payroll_payment_records p`

func scanPayment(r pgx.Row) (v payroll.PaymentView, err error) {
	err = r.Scan(&v.ID, &v.Kind, &v.AmountPaise, &v.PaymentMode, &v.PaymentReference, &v.PaidOn, &v.Status, &v.Note, &v.RecordedBy, &v.PaidBy, &v.RunID, &v.RetroAdjustmentID, &v.CreatedAt)
	return
}

func (t *payrollTx) PayslipPayments(ctx context.Context, itemID uuid.UUID) ([]payroll.PaymentView, error) {
	rows, err := t.tx.Query(ctx, paymentSelect+`, (SELECT run_id, employee_id FROM payroll_items WHERE id=$1 AND company_id=$2) it
		WHERE p.company_id=$2 AND p.employee_id = it.employee_id AND p.status = 'PAID'
		  AND ((p.kind = 'REGULAR_RUN' AND p.run_id = it.run_id)
		    OR (p.kind = 'OFF_CYCLE_RETRO' AND p.retro_adjustment_id IN (SELECT a.id FROM payroll_retro_adjustments a WHERE a.run_id = it.run_id AND a.employee_id = it.employee_id)))
		ORDER BY p.created_at, p.id`, itemID, t.cid)
	return collect(rows, err, scanPayment)
}

func (t *payrollTx) EmployeePayments(ctx context.Context, emp uuid.UUID) ([]payroll.PaymentView, error) {
	rows, err := t.tx.Query(ctx, paymentSelect+` WHERE p.company_id=$1 AND p.employee_id=$2 AND p.status = 'PAID' ORDER BY p.created_at DESC, p.id LIMIT 200`, t.cid, emp)
	return collect(rows, err, scanPayment)
}

const breakdownSelect = `SELECT a.id, a.source_month, a.source_year, a.status,
		CASE WHEN a.disbursement = 'OFF_CYCLE' THEN 'OFF_CYCLE_RETRO' WHEN a.applied_run_id IS NOT NULL THEN 'REGULAR_RUN' ELSE '' END,
		a.payable_days_delta::float8, a.original_net_paise, a.gross_paise, a.statutory_paise, a.tds_paise, a.net_paise, a.taxable_paise, a.applied_run_id,
		COALESCE((SELECT to_char(make_date(r.pay_year, r.pay_month, 1), 'Mon YYYY') FROM payroll_runs r WHERE r.id = a.applied_run_id), ''), a.paid_at,
		a.payment_record_id, a.employee_id`

var monthShort = [...]string{"", "Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}

type breakdownRow struct {
	b       payroll.RetroBreakdown
	payment *uuid.UUID
	emp     uuid.UUID
}

func scanBreakdown(r pgx.Row) (x breakdownRow, err error) {
	err = r.Scan(&x.b.AdjustmentID, &x.b.SourceMonth, &x.b.SourceYear, &x.b.Status, &x.b.Settlement, &x.b.PayableDaysDelta, &x.b.OriginalNet, &x.b.Gross, &x.b.Statutory,
		&x.b.TDS, &x.b.Net, &x.b.Taxable, &x.b.AppliedRunID, &x.b.AppliedPeriod, &x.b.PaidAt, &x.payment, &x.emp)
	return
}

// complete adds the label, the payment and the dates to scanned rows.
func (t *payrollTx) complete(ctx context.Context, rows []breakdownRow) ([]payroll.RetroBreakdown, error) {
	out := make([]payroll.RetroBreakdown, 0, len(rows))
	for _, r := range rows {
		b := r.b
		b.SourcePeriod = monthShort[b.SourceMonth] + " " + itoa(b.SourceYear)
		if r.payment != nil {
			p, err := scanPayment(t.tx.QueryRow(ctx, paymentSelect+` WHERE p.id=$1 AND p.company_id=$2`, *r.payment, t.cid))
			if err != nil {
				return nil, err
			}
			b.Payment = &p
		}
		days, err := t.RetroDays(ctx, b.AdjustmentID)
		if err != nil {
			return nil, err
		}
		b.Days = days
		out = append(out, b)
	}
	return out, nil
}

func (t *payrollTx) PayslipRetro(ctx context.Context, itemID uuid.UUID) ([]payroll.RetroBreakdown, error) {
	rows, err := t.tx.Query(ctx, breakdownSelect+`, CASE WHEN a.applied_run_id = it.run_id THEN 'INCLUDED_IN_THIS_PAYSLIP' ELSE 'SOURCE_OF_THIS_PAYSLIP' END
		FROM payroll_retro_adjustments a, (SELECT run_id, employee_id FROM payroll_items WHERE id=$1 AND company_id=$2) it
		WHERE a.company_id=$2 AND a.employee_id = it.employee_id
		  AND ((a.applied_run_id = it.run_id AND a.status IN ('QUEUED_NEXT_RUN','PAID')) OR (a.run_id = it.run_id AND a.status = 'PAID'))
		ORDER BY a.source_year, a.source_month, a.created_at`, itemID, t.cid)
	scanned, err := collect(rows, err, func(r pgx.Row) (x breakdownRow, err error) {
		var role string
		x2, err := scanBreakdownRole(r, &role)
		x2.b.Role = role
		return x2, err
	})
	if err != nil {
		return nil, err
	}
	return t.complete(ctx, scanned)
}

func scanBreakdownRole(r pgx.Row, role *string) (x breakdownRow, err error) {
	err = r.Scan(&x.b.AdjustmentID, &x.b.SourceMonth, &x.b.SourceYear, &x.b.Status, &x.b.Settlement, &x.b.PayableDaysDelta, &x.b.OriginalNet, &x.b.Gross, &x.b.Statutory,
		&x.b.TDS, &x.b.Net, &x.b.Taxable, &x.b.AppliedRunID, &x.b.AppliedPeriod, &x.b.PaidAt, &x.payment, &x.emp, role)
	return
}

func (t *payrollTx) RetroBreakdownOf(ctx context.Context, id uuid.UUID, emp *uuid.UUID) (payroll.RetroBreakdown, uuid.UUID, error) {
	x, err := scanBreakdown(t.tx.QueryRow(ctx, breakdownSelect+` FROM payroll_retro_adjustments a WHERE a.id=$1 AND a.company_id=$2 AND ($3::uuid IS NULL OR a.employee_id=$3)`, id, t.cid, emp))
	if err != nil {
		return payroll.RetroBreakdown{}, uuid.Nil, nr(err)
	}
	out, err := t.complete(ctx, []breakdownRow{x})
	if err != nil {
		return payroll.RetroBreakdown{}, uuid.Nil, err
	}
	return out[0], x.emp, nil
}

func (t *payrollTx) PayslipSource(ctx context.Context, runID, emp uuid.UUID) (payroll.LockItem, int, int, string, error) {
	var x payroll.LockItem
	var m, y int
	var key *string
	err := t.tx.QueryRow(ctx, `SELECT i.id, i.employee_id, e.emp_code, i.paid_days::float8, i.lop_days::float8, i.overtime_minutes, i.basis_days, i.gross_paise, i.total_deductions_paise, i.net_paise, i.snapshot,
			r.pay_month, r.pay_year, i.payslip_minio_key
		FROM payroll_items i JOIN employees e ON e.id=i.employee_id JOIN payroll_runs r ON r.id=i.run_id WHERE i.run_id=$1 AND i.employee_id=$2 AND i.company_id=$3`, runID, emp, t.cid).
		Scan(&x.ID, &x.Emp, &x.Code, &x.PaidDays, &x.LOPDays, &x.OT, &x.Basis, &x.Gross, &x.Deduct, &x.Net, &x.Snapshot, &m, &y, &key)
	if err != nil {
		return x, 0, 0, "", nr(err)
	}
	k := ""
	if key != nil {
		k = *key
	}
	return x, m, y, k, nil
}

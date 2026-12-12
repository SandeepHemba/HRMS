package postgres

import (
	"time"

	"context"
	"encoding/json"
	"github.com/SandeepHemba/HRMS/shared/domerr"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
	"github.com/SandeepHemba/HRMS/shared/domain"
)

func (t *payrollTx) RetroForUpdate(ctx context.Context, id uuid.UUID) (payroll.RetroRecord, error) {
	var r payroll.RetroRecord
	err := t.tx.QueryRow(ctx, `SELECT id, employee_id, run_id, status, payable_days_delta::float8, source_month, source_year, gross_paise, statutory_paise, tds_paise, net_paise
		FROM payroll_retro_adjustments WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, t.cid).
		Scan(&r.ID, &r.EmployeeID, &r.RunID, &r.Status, &r.DaysDelta, &r.SourceMonth, &r.SourceYear, &r.Gross, &r.Statutory, &r.TDS, &r.Net)
	return r, nr(err)
}

func (t *payrollTx) StaleRetroIDs(ctx context.Context, limit int) ([]uuid.UUID, error) {
	rows, err := t.tx.Query(ctx, `SELECT id FROM payroll_retro_adjustments
		WHERE company_id=$1 AND status IN ('PENDING','VOID') AND (priced_at IS NULL OR priced_at < updated_at)
		ORDER BY created_at LIMIT $2`, t.cid, limit)
	return collect(rows, err, func(r pgx.Row) (id uuid.UUID, err error) {
		err = r.Scan(&id)
		return
	})
}

func (t *payrollTx) RetroSource(ctx context.Context, runID, employeeID uuid.UUID) (payroll.RetroSource, error) {
	var src payroll.RetroSource
	var settings []byte
	err := t.tx.QueryRow(ctx, `SELECT status, pay_month, pay_year, cutoff_start_date, cutoff_end_date, settings_json FROM payroll_runs WHERE id=$1 AND company_id=$2`, runID, t.cid).
		Scan(&src.Status, &src.Month, &src.Year, &src.CutoffStart, &src.CutoffEnd, &settings)
	if err != nil {
		return src, nr(err)
	}
	if len(settings) > 0 {
		_ = json.Unmarshal(settings, &src.Settings) // an object or an empty run settings document simply yields none
	}
	var it payroll.PaidItem
	var snap []byte
	err = t.tx.QueryRow(ctx, `SELECT id, lop_days::float8, overtime_minutes, basis_days, gross_paise, net_paise, snapshot FROM payroll_items WHERE run_id=$1 AND employee_id=$2 AND company_id=$3`,
		runID, employeeID, t.cid).Scan(&it.ID, &it.LOPDays, &it.OTMinutes, &it.BasisDays, &it.Gross, &it.Net, &snap)
	if err == pgx.ErrNoRows {
		return src, nil
	}
	if err != nil {
		return src, err
	}
	_ = json.Unmarshal(snap, &it.Snapshot)
	rows, err := t.tx.Query(ctx, `SELECT head_code, sum(amount_paise)::bigint FROM payroll_item_lines WHERE item_id=$1 AND company_id=$2 GROUP BY head_code`, it.ID, t.cid)
	type kv struct {
		k string
		v int64
	}
	lines, err := collect(rows, err, func(r pgx.Row) (x kv, err error) {
		err = r.Scan(&x.k, &x.v)
		return
	})
	if err != nil {
		return src, err
	}
	it.LineAmounts = map[string]int64{}
	for _, l := range lines {
		it.LineAmounts[l.k] = l.v
	}
	src.Item = &it
	return src, nil
}

func (t *payrollTx) RetroRecovered(ctx context.Context, runID, employeeID, except uuid.UUID) (yes bool, err error) {
	err = t.tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM payroll_retro_adjustments WHERE company_id=$1 AND run_id=$2 AND employee_id=$3 AND id<>$4
		AND status IN ('QUEUED_NEXT_RUN','PAID') AND payable_days_delta>0)`, t.cid, runID, employeeID, except).Scan(&yes)
	return
}

func (t *payrollTx) RetroEmployee(ctx context.Context, id uuid.UUID) (payroll.EmpRow, error) {
	var e payroll.EmpRow
	err := t.tx.QueryRow(ctx, `SELECT e.id, e.emp_code, trim(e.first_name || ' ' || e.last_name), COALESCE(e.gender::text,''), e.location_id, COALESCE(p.state_code::text,''),
			e.doj, e.exit_date, COALESCE(sh.weekly_off, '{0}'::smallint[]), COALESCE(sh.full_day_min, 480)
		FROM employees e
		LEFT JOIN employee_payroll_profiles p ON p.employee_id = e.id
		LEFT JOIN shifts sh ON sh.id = e.shift_id
		WHERE e.id=$1 AND e.company_id=$2`, id, t.cid).
		Scan(&e.ID, &e.Code, &e.Name, &e.Gender, &e.LocationID, &e.State, &e.DOJ, &e.ExitDate, &e.WeeklyOff, &e.FullDayMin)
	return e, nr(err)
}

func (t *payrollTx) SaveRetroPricing(ctx context.Context, id uuid.UUID, p payroll.RetroPricing) (bool, error) {
	tag, err := t.tx.Exec(ctx, `UPDATE payroll_retro_adjustments SET status=$2, original_net_paise=$3, gross_paise=$4, statutory_paise=$5, tds_paise=$6, net_paise=$7,
		taxable_paise=$8, employer_cost_paise=$9, pricing_json=$10, priced_at=now()
		WHERE id=$1 AND company_id=$11 AND status IN ('PENDING','VOID')`,
		id, p.Status, p.OriginalNet, p.Gross, p.Statutory, p.TDS, p.Net, p.Taxable, p.EmployerCost, jsonb(p.Detail), t.cid)
	return tag.RowsAffected() == 1, err
}

const retroCols = `a.id, a.employee_id, e.emp_code, trim(e.first_name || ' ' || e.last_name), a.run_id, a.source_month, a.source_year, a.status,
	a.payable_days_delta::float8, a.dates_count, a.original_net_paise, a.gross_paise, a.statutory_paise, a.tds_paise, a.net_paise, a.taxable_paise,
	a.employer_cost_paise, a.pricing_json, a.priced_at, (a.status IN ('PENDING','VOID') AND (a.priced_at IS NULL OR a.priced_at < a.updated_at)),
	a.last_verified_by, a.last_verified_at, COALESCE(a.disbursement,''), a.applied_run_id, a.payment_record_id, a.paid_at,
	COALESCE((SELECT r.status FROM payroll_runs r WHERE r.id = a.applied_run_id), ''), COALESCE(a.cancel_reason, '')`

func (t *payrollTx) ListRetro(ctx context.Context, status string, id *uuid.UUID) ([]payroll.RetroView, error) {
	rows, err := t.tx.Query(ctx, `SELECT `+retroCols+` FROM payroll_retro_adjustments a JOIN employees e ON e.id = a.employee_id
		WHERE a.company_id=$1 AND ($2 = '' OR a.status = $2) AND ($3::uuid IS NULL OR a.id = $3)
		ORDER BY a.source_year DESC, a.source_month DESC, e.emp_code LIMIT 500`, t.cid, status, id)
	return collect(rows, err, func(r pgx.Row) (v payroll.RetroView, err error) {
		var pj []byte
		err = r.Scan(&v.ID, &v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.RunID, &v.SourceMonth, &v.SourceYear, &v.Status, &v.PayableDaysDelta, &v.DatesCount,
			&v.OriginalNet, &v.Gross, &v.Statutory, &v.TDS, &v.Net, &v.Taxable, &v.EmployerCost, &pj, &v.PricedAt, &v.Stale, &v.LastVerifiedBy, &v.LastVerifiedAt, &v.Disbursement, &v.AppliedRunID, &v.PaymentRecordID, &v.PaidAt, &v.HeldRunStatus, &v.CancelReason)
		v.Pricing = pj
		return
	})
}

func (t *payrollTx) RetroDays(ctx context.Context, id uuid.UUID) ([]payroll.RetroDayView, error) {
	rows, err := t.tx.Query(ctx, `SELECT to_char(business_date,'YYYY-MM-DD'), old_status, new_status, orig_lop::float8, new_lop::float8, payable_delta::float8, source,
			verified_by, COALESCE((SELECT u.full_name FROM users u WHERE u.id = verified_by),''), verified_at, COALESCE(verification_note,''), COALESCE(client_reference,'')
		FROM payroll_retro_adjustment_days WHERE adjustment_id=$1 AND company_id=$2 ORDER BY business_date`, id, t.cid)
	return collect(rows, err, func(r pgx.Row) (d payroll.RetroDayView, err error) {
		err = r.Scan(&d.Date, &d.OldStatus, &d.NewStatus, &d.PaidLOP, &d.NowLOP, &d.PayableDelta, &d.Source, &d.VerifiedBy, &d.VerifiedByName, &d.VerifiedAt, &d.Note, &d.ClientRef)
		return
	})
}

// ---- disbursement ----

func (t *payrollTx) QueuedRetro(ctx context.Context, reserve *uuid.UUID) ([]payroll.RetroApply, error) {
	rows, err := t.tx.Query(ctx, `SELECT id, employee_id, source_month, source_year, COALESCE(gross_paise,0), COALESCE(statutory_paise,0), COALESCE(net_paise,0)
		FROM payroll_retro_adjustments WHERE company_id=$1 AND status='QUEUED_NEXT_RUN' AND (applied_run_id IS NULL OR applied_run_id IS NOT DISTINCT FROM $2)
		ORDER BY source_year, source_month, created_at`, t.cid, reserve)
	return collect(rows, err, scanRetroApply)
}

func scanRetroApply(r pgx.Row) (x payroll.RetroApply, err error) {
	err = r.Scan(&x.ID, &x.Emp, &x.SourceMonth, &x.SourceYear, &x.Gross, &x.Statutory, &x.Net)
	return
}

func (t *payrollTx) RetroIncluded(ctx context.Context, run uuid.UUID) ([]payroll.RetroApply, error) {
	rows, err := t.tx.Query(ctx, `SELECT id, employee_id, source_month, source_year, COALESCE(gross_paise,0), COALESCE(statutory_paise,0), COALESCE(net_paise,0)
		FROM payroll_retro_adjustments WHERE company_id=$1 AND applied_run_id=$2 AND status='QUEUED_NEXT_RUN' ORDER BY source_year, source_month, created_at`, t.cid, run)
	return collect(rows, err, scanRetroApply)
}

func (t *payrollTx) ReserveRetro(ctx context.Context, id, run uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `UPDATE payroll_retro_adjustments SET applied_run_id=$2 WHERE id=$1 AND company_id=$3 AND status='QUEUED_NEXT_RUN'`, id, run, t.cid)
	return err
}

func (t *payrollTx) SetRetroQueued(ctx context.Context, id, by uuid.UUID) (bool, error) {
	tag, err := t.tx.Exec(ctx, `UPDATE payroll_retro_adjustments SET status='QUEUED_NEXT_RUN', disbursement='NEXT_RUN', queued_by=$2, queued_at=now(), updated_at=now()
		WHERE id=$1 AND company_id=$3 AND status='PENDING'`, id, by, t.cid)
	return tag.RowsAffected() == 1, err
}

func (t *payrollTx) SetRetroUnqueued(ctx context.Context, id uuid.UUID) (*uuid.UUID, bool, error) {
	var holder *uuid.UUID
	err := t.tx.QueryRow(ctx, `UPDATE payroll_retro_adjustments a SET status='PENDING', disbursement=NULL, queued_by=NULL, queued_at=NULL, applied_run_id=NULL, updated_at=now()
		FROM (SELECT id, applied_run_id FROM payroll_retro_adjustments WHERE id=$1 AND company_id=$2 FOR UPDATE) old
		WHERE a.id=old.id AND a.company_id=$2 AND a.status='QUEUED_NEXT_RUN'
		  AND (a.applied_run_id IS NULL OR EXISTS (SELECT 1 FROM payroll_runs r WHERE r.id=a.applied_run_id AND r.company_id=$2 AND r.status='DRAFT'))
		RETURNING old.applied_run_id`, id, t.cid).Scan(&holder)
	if nr(err) == domain.ErrNoRows {
		return nil, false, nil
	}
	return holder, err == nil, err
}

func (t *payrollTx) SetRetroDismissed(ctx context.Context, id uuid.UUID, reason string) (bool, error) {
	tag, err := t.tx.Exec(ctx, `UPDATE payroll_retro_adjustments SET status='CANCELLED', cancel_reason=$3, updated_at=now()
		WHERE id=$1 AND company_id=$2 AND status='PENDING'`, id, t.cid, reason)
	return tag.RowsAffected() == 1, err
}

func (t *payrollTx) PayRetroOffCycle(ctx context.Context, p payroll.RetroPayout) (uuid.UUID, error) {
	var pay uuid.UUID
	if err := t.tx.QueryRow(ctx, `INSERT INTO payroll_payment_records (company_id, employee_id, kind, retro_adjustment_id, amount_paise, payment_mode, payment_reference, paid_on, status, note, created_by, paid_by)
		VALUES ($1,$2,'OFF_CYCLE_RETRO',$3,$4,$5,$6,$7,'PAID',NULLIF($8,''),$9,$9) RETURNING id`,
		t.cid, p.Employee, p.AdjustmentID, p.Amount, p.Mode, p.Reference, p.PaidOn, p.Note, p.By).Scan(&pay); err != nil {
		return pay, err
	}
	tag, err := t.tx.Exec(ctx, `UPDATE payroll_retro_adjustments SET status='PAID', disbursement='OFF_CYCLE', paid_at=now(), paid_by=$2, payment_record_id=$3, updated_at=now()
		WHERE id=$1 AND company_id=$4 AND status='PENDING'`, p.AdjustmentID, p.By, pay, t.cid)
	if err != nil {
		return pay, err
	}
	if tag.RowsAffected() != 1 {
		return pay, domerr.Conflict("the adjustment is no longer pending")
	}
	return pay, nil
}

func (t *payrollTx) RecordRunPayments(ctx context.Context, run, by uuid.UUID, mode, reference string, paidOn time.Time, note string) (int, error) {
	tag, err := t.tx.Exec(ctx, `INSERT INTO payroll_payment_records (company_id, employee_id, kind, run_id, amount_paise, payment_mode, payment_reference, paid_on, status, note, created_by, paid_by)
		SELECT i.company_id, i.employee_id, 'REGULAR_RUN', i.run_id, i.net_paise, $3, $4, $5, 'PAID', NULLIF($6,''), $7, $7
		FROM payroll_items i WHERE i.run_id=$1 AND i.company_id=$2 AND i.net_paise > 0 AND i.payout_status <> 'ON_HOLD'
		ON CONFLICT (run_id, employee_id) WHERE kind = 'REGULAR_RUN' AND status <> 'FAILED' DO NOTHING`, run, t.cid, mode, reference, paidOn, note, by)
	return int(tag.RowsAffected()), err
}

func (t *payrollTx) SettleRetroForRun(ctx context.Context, run, by uuid.UUID) ([]payroll.RetroSettled, error) {
	scan := func(r pgx.Row) (x payroll.RetroSettled, err error) {
		err = r.Scan(&x.ID, &x.Emp, &x.SourceMonth, &x.SourceYear, &x.Gross, &x.Net, &x.SourceRun)
		return
	}
	rows, err := t.tx.Query(ctx, `UPDATE payroll_retro_adjustments a SET status='PAID', paid_at=now(), paid_by=$3, payment_record_id=p.id, updated_at=now()
		FROM payroll_payment_records p
		WHERE a.company_id=$1 AND a.applied_run_id=$2 AND a.status='QUEUED_NEXT_RUN' AND p.company_id=a.company_id AND p.run_id=$2 AND p.employee_id=a.employee_id AND p.kind='REGULAR_RUN' AND p.status='PAID'
		RETURNING a.id, a.employee_id, a.source_month, a.source_year, COALESCE(a.gross_paise,0), COALESCE(a.net_paise,0), a.run_id`, t.cid, run, by)
	out, err := collect(rows, err, scan)
	if err != nil {
		return nil, err
	}
	// a payslip with no net pay has no payment record, but the adjustment it carried was still settled by that run
	rows, err = t.tx.Query(ctx, `UPDATE payroll_retro_adjustments SET status='PAID', paid_at=now(), paid_by=$3, updated_at=now()
		WHERE company_id=$1 AND applied_run_id=$2 AND status='QUEUED_NEXT_RUN'
		  AND NOT EXISTS (SELECT 1 FROM payroll_items i WHERE i.run_id=$2 AND i.employee_id=payroll_retro_adjustments.employee_id AND i.payout_status='ON_HOLD')
		RETURNING id, employee_id, source_month, source_year, COALESCE(gross_paise,0), COALESCE(net_paise,0), run_id`, t.cid, run, by)
	rest, err := collect(rows, err, scan)
	return append(out, rest...), err
}

package postgres

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
)

func (t *payrollTx) RetroForUpdate(ctx context.Context, id uuid.UUID) (payroll.RetroRecord, error) {
	var r payroll.RetroRecord
	err := t.tx.QueryRow(ctx, `SELECT id, employee_id, run_id, status, payable_days_delta::float8, source_month, source_year
		FROM payroll_retro_adjustments WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, t.cid).
		Scan(&r.ID, &r.EmployeeID, &r.RunID, &r.Status, &r.DaysDelta, &r.SourceMonth, &r.SourceYear)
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
	a.last_verified_by, a.last_verified_at`

func (t *payrollTx) ListRetro(ctx context.Context, status string, id *uuid.UUID) ([]payroll.RetroView, error) {
	rows, err := t.tx.Query(ctx, `SELECT `+retroCols+` FROM payroll_retro_adjustments a JOIN employees e ON e.id = a.employee_id
		WHERE a.company_id=$1 AND ($2 = '' OR a.status = $2) AND ($3::uuid IS NULL OR a.id = $3)
		ORDER BY a.source_year DESC, a.source_month DESC, e.emp_code LIMIT 500`, t.cid, status, id)
	return collect(rows, err, func(r pgx.Row) (v payroll.RetroView, err error) {
		var pj []byte
		err = r.Scan(&v.ID, &v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.RunID, &v.SourceMonth, &v.SourceYear, &v.Status, &v.PayableDaysDelta, &v.DatesCount,
			&v.OriginalNet, &v.Gross, &v.Statutory, &v.TDS, &v.Net, &v.Taxable, &v.EmployerCost, &pj, &v.PricedAt, &v.Stale, &v.LastVerifiedBy, &v.LastVerifiedAt)
		v.Pricing = pj
		return
	})
}

func (t *payrollTx) RetroDays(ctx context.Context, id uuid.UUID) ([]payroll.RetroDayView, error) {
	rows, err := t.tx.Query(ctx, `SELECT to_char(business_date,'YYYY-MM-DD'), old_status, new_status, orig_lop::float8, new_lop::float8, payable_delta::float8, source,
			verified_by, verified_at, COALESCE(verification_note,''), COALESCE(client_reference,'')
		FROM payroll_retro_adjustment_days WHERE adjustment_id=$1 AND company_id=$2 ORDER BY business_date`, id, t.cid)
	return collect(rows, err, func(r pgx.Row) (d payroll.RetroDayView, err error) {
		err = r.Scan(&d.Date, &d.OldStatus, &d.NewStatus, &d.PaidLOP, &d.NowLOP, &d.PayableDelta, &d.Source, &d.VerifiedBy, &d.VerifiedAt, &d.Note, &d.ClientRef)
		return
	})
}

package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
	"github.com/SandeepHemba/HRMS/shared/domain"
)

// PayrollUnitOfWork implements payroll.UnitOfWork.
type PayrollUnitOfWork struct{ Store *Store }

var _ payroll.UnitOfWork = (*PayrollUnitOfWork)(nil)

// Do runs fn in one tenant transaction, seeding the company's payroll defaults first.
func (u *PayrollUnitOfWork) Do(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx payroll.Tx) error) error {
	return u.Store.run(ctx, a, what, true, func(ctx context.Context, b base) error { return fn(ctx, &payrollTx{b}) })
}

// payrollTx implements payroll.Tx over one open tenant transaction.
type payrollTx struct{ base }

var _ payroll.Tx = (*payrollTx)(nil)

// ---------------------------------------------------------------------------
// Settings
// ---------------------------------------------------------------------------

const settingsCols = `id, location_id, days_basis, rounding_mode, attendance_cutoff_day, default_tax_regime, ot_multiplier_bp`

func scanSettings(r pgx.Row) (v payroll.SettingsView, err error) {
	err = r.Scan(&v.ID, &v.LocationID, &v.DaysBasis, &v.RoundingMode, &v.AttendanceCutoffDay, &v.DefaultTaxRegime, &v.OTMultiplierBP)
	return
}

func (t *payrollTx) Settings(ctx context.Context) ([]payroll.SettingsView, error) {
	rows, err := t.tx.Query(ctx, `SELECT `+settingsCols+` FROM payroll_settings WHERE company_id=$1 ORDER BY location_id NULLS FIRST`, t.cid)
	return collect(rows, err, scanSettings)
}

func (t *payrollTx) SettingsAt(ctx context.Context, location *uuid.UUID) (*payroll.SettingsView, error) {
	v, err := scanSettings(t.tx.QueryRow(ctx, `SELECT `+settingsCols+` FROM payroll_settings WHERE company_id=$1 AND location_id IS NOT DISTINCT FROM $2`, t.cid, location))
	if nr(err) == domain.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func (t *payrollTx) UpsertSettings(ctx context.Context, in payroll.SettingsInput) (payroll.SettingsView, error) {
	return scanSettings(t.tx.QueryRow(ctx, `INSERT INTO payroll_settings (company_id, location_id, days_basis, rounding_mode, attendance_cutoff_day, default_tax_regime, ot_multiplier_bp)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (company_id, COALESCE(location_id, '00000000-0000-0000-0000-000000000000'::uuid)) DO UPDATE SET
		  days_basis=EXCLUDED.days_basis, rounding_mode=EXCLUDED.rounding_mode, attendance_cutoff_day=EXCLUDED.attendance_cutoff_day,
		  default_tax_regime=EXCLUDED.default_tax_regime, ot_multiplier_bp=EXCLUDED.ot_multiplier_bp
		RETURNING `+settingsCols, t.cid, in.LocationID, in.DaysBasis, in.RoundingMode, in.AttendanceCutoffDay, in.DefaultTaxRegime, in.OTMultiplierBP))
}

func (t *payrollTx) OpenRuns(ctx context.Context) (n int, err error) {
	err = t.tx.QueryRow(ctx, `SELECT count(*) FROM payroll_runs WHERE company_id=$1 AND status IN ('DRAFT','PROCESSED')`, t.cid).Scan(&n)
	return
}

// ---------------------------------------------------------------------------
// Salary heads
// ---------------------------------------------------------------------------

const headCols = `id, code, name, head_type, calculation_type, formula_expression, is_taxable, is_pf_wage, is_esi_wage, is_pt_wage, rounding_mode, display_order, is_system, is_active`

func scanHead(r pgx.Row) (h payroll.HeadView, err error) {
	err = r.Scan(&h.ID, &h.Code, &h.Name, &h.HeadType, &h.CalcType, &h.Formula, &h.IsTaxable, &h.IsPFWage, &h.IsESIWage, &h.IsPTWage, &h.Rounding, &h.DisplayOrder, &h.IsSystem, &h.IsActive)
	return
}

func (t *payrollTx) Heads(ctx context.Context, activeOnly bool) ([]payroll.HeadView, error) {
	rows, err := t.tx.Query(ctx, `SELECT `+headCols+` FROM salary_heads WHERE company_id=$1 AND ($2 OR is_active) ORDER BY display_order, code`, t.cid, !activeOnly)
	return collect(rows, err, scanHead)
}

func (t *payrollTx) HeadForUpdate(ctx context.Context, id uuid.UUID) (payroll.HeadView, error) {
	h, err := scanHead(t.tx.QueryRow(ctx, `SELECT `+headCols+` FROM salary_heads WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, t.cid))
	return h, nr(err)
}

func (t *payrollTx) InsertHead(ctx context.Context, w payroll.HeadWrite) (payroll.HeadView, error) {
	return scanHead(t.tx.QueryRow(ctx, `INSERT INTO salary_heads (company_id, code, name, head_type, calculation_type, formula_expression, is_taxable, is_pf_wage, is_esi_wage, is_pt_wage, rounding_mode, display_order, is_active)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING `+headCols,
		t.cid, w.Code, w.Name, w.HeadType, w.CalcType, w.Formula, w.Taxable, w.PFWage, w.ESIWage, w.PTWage, w.Rounding, w.DisplayOrder, w.Active))
}

func (t *payrollTx) UpdateHead(ctx context.Context, id uuid.UUID, w payroll.HeadWrite) (payroll.HeadView, error) {
	h, err := scanHead(t.tx.QueryRow(ctx, `UPDATE salary_heads SET name=$3, head_type=$4, calculation_type=$5, formula_expression=$6, is_taxable=$7, is_pf_wage=$8, is_esi_wage=$9, is_pt_wage=$10,
		rounding_mode=$11, display_order=$12, is_active=$13 WHERE id=$1 AND company_id=$2 RETURNING `+headCols,
		id, t.cid, w.Name, w.HeadType, w.CalcType, w.Formula, w.Taxable, w.PFWage, w.ESIWage, w.PTWage, w.Rounding, w.DisplayOrder, w.Active))
	return h, nr(err)
}

func (t *payrollTx) HeadUsage(ctx context.Context, id uuid.UUID) (n int, err error) {
	err = t.tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM employee_salary_components WHERE salary_head_id=$1)
		+ (SELECT count(*) FROM payroll_item_lines l JOIN salary_heads h ON h.company_id=l.company_id AND h.code=l.head_code WHERE h.id=$1)
		+ (SELECT count(*) FROM payroll_manual_lines m JOIN salary_heads h ON h.company_id=m.company_id AND h.code=m.head_code WHERE h.id=$1)`, id).Scan(&n)
	return
}

func (t *payrollTx) DeactivateHead(ctx context.Context, id uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `UPDATE salary_heads SET is_active=false WHERE id=$1`, id)
	return err
}

func (t *payrollTx) DeleteHead(ctx context.Context, id uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `DELETE FROM salary_heads WHERE id=$1`, id)
	return err
}

// ---------------------------------------------------------------------------
// Statutory configs
// ---------------------------------------------------------------------------

const statCols = `id, config_type, state_code, area_code, to_char(effective_from,'YYYY-MM-DD'), to_char(effective_to,'YYYY-MM-DD'), rules_json`

func scanStat(r pgx.Row) (v payroll.StatView, err error) {
	err = r.Scan(&v.ID, &v.ConfigType, &v.StateCode, &v.AreaCode, &v.EffectiveFrom, &v.EffectiveTo, &v.Rules)
	return
}

func (t *payrollTx) Statutory(ctx context.Context, typ, state string) ([]payroll.StatView, error) {
	rows, err := t.tx.Query(ctx, `SELECT `+statCols+` FROM statutory_configs WHERE company_id=$1 AND ($2='' OR config_type=$2) AND ($3='' OR state_code=$3)
		ORDER BY config_type, state_code, area_code, effective_from DESC`, t.cid, typ, state)
	return collect(rows, err, scanStat)
}

func (t *payrollTx) SupersedeStatutory(ctx context.Context, typ, state, area string, from time.Time) error {
	_, err := t.tx.Exec(ctx, `UPDATE statutory_configs SET effective_to = $5::date - 1 WHERE company_id=$1 AND config_type=$2 AND state_code=$3 AND area_code=$4
		AND effective_to IS NULL AND effective_from < $5`, t.cid, typ, state, area, from)
	return err
}

func (t *payrollTx) InsertStatutory(ctx context.Context, in payroll.StatInput, from time.Time) (payroll.StatView, error) {
	return scanStat(t.tx.QueryRow(ctx, `INSERT INTO statutory_configs (company_id, config_type, state_code, area_code, effective_from, effective_to, rules_json)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING `+statCols, t.cid, in.ConfigType, in.StateCode, in.AreaCode, from, in.EffectiveTo, []byte(in.Rules)))
}

func (t *payrollTx) StatutoryForUpdate(ctx context.Context, id uuid.UUID) (payroll.StatView, error) {
	v, err := scanStat(t.tx.QueryRow(ctx, `SELECT `+statCols+` FROM statutory_configs WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, t.cid))
	return v, nr(err)
}

func (t *payrollTx) UpdateStatutory(ctx context.Context, id uuid.UUID, rules []byte, to *string) (payroll.StatView, error) {
	v, err := scanStat(t.tx.QueryRow(ctx, `UPDATE statutory_configs SET rules_json=$3, effective_to=$4 WHERE id=$1 AND company_id=$2 RETURNING `+statCols, id, t.cid, rules, to))
	return v, nr(err)
}

// StatutoryRows returns the configurations effective on a date for a state and the ALL
// state: a state-specific row precedes the ALL row of the same type, newest first.
func (t *payrollTx) StatutoryRows(ctx context.Context, state string, on time.Time) ([]payroll.StatRow, error) {
	rows, err := t.tx.Query(ctx, `SELECT config_type, rules_json FROM statutory_configs
		WHERE company_id=$1 AND state_code IN ($2,'ALL') AND area_code='' AND effective_from <= $3 AND (effective_to IS NULL OR effective_to >= $3)
		ORDER BY config_type, (state_code='ALL'), effective_from DESC`, t.cid, state, on)
	return collect(rows, err, func(r pgx.Row) (x payroll.StatRow, err error) {
		err = r.Scan(&x.Type, &x.Raw)
		return
	})
}

// CompanyState returns the company's GST state code (fallback statutory state).
func (t *payrollTx) CompanyState(ctx context.Context) (st string, err error) {
	err = t.tx.QueryRow(ctx, `SELECT gst_state_code FROM companies WHERE id=$1`, t.cid).Scan(&st)
	return
}

// ---------------------------------------------------------------------------
// Tax slabs and regime parameters
// ---------------------------------------------------------------------------

func (t *payrollTx) TaxParams(ctx context.Context, fy string) ([]payroll.ParamsView, error) {
	rows, err := t.tx.Query(ctx, `SELECT financial_year, regime, std_deduction_paise, rebate_limit_paise, rebate_max_paise, marginal_relief, cess_bp FROM tax_regime_params WHERE company_id=$1 AND financial_year=$2 ORDER BY regime`, t.cid, fy)
	return collect(rows, err, func(r pgx.Row) (v payroll.ParamsView, err error) {
		err = r.Scan(&v.FinancialYear, &v.Regime, &v.StdDeductionPaise, &v.RebateLimitPaise, &v.RebateMaxPaise, &v.MarginalRelief, &v.CessBP)
		return
	})
}

func scanSlab(r pgx.Row) (v payroll.SlabView, err error) {
	err = r.Scan(&v.ID, &v.FinancialYear, &v.Regime, &v.FromPaise, &v.ToPaise, &v.RateBP)
	return
}

func (t *payrollTx) TaxSlabs(ctx context.Context, fy string) ([]payroll.SlabView, error) {
	rows, err := t.tx.Query(ctx, `SELECT id, financial_year, regime, from_paise, to_paise, rate_bp FROM tax_slabs WHERE company_id=$1 AND financial_year=$2 ORDER BY regime, from_paise`, t.cid, fy)
	return collect(rows, err, scanSlab)
}

func (t *payrollTx) SlabRanges(ctx context.Context, fy, regime string) ([]payroll.SlabRange, error) {
	rows, err := t.tx.Query(ctx, `SELECT from_paise, to_paise FROM tax_slabs WHERE company_id=$1 AND financial_year=$2 AND regime=$3 ORDER BY from_paise`, t.cid, fy, regime)
	return collect(rows, err, func(r pgx.Row) (x payroll.SlabRange, err error) {
		err = r.Scan(&x.From, &x.To)
		return
	})
}

func (t *payrollTx) InsertSlab(ctx context.Context, in payroll.SlabInput) (payroll.SlabView, error) {
	return scanSlab(t.tx.QueryRow(ctx, `INSERT INTO tax_slabs (company_id, financial_year, regime, from_paise, to_paise, rate_bp) VALUES ($1,$2,$3,$4,$5,$6)
		RETURNING id, financial_year, regime, from_paise, to_paise, rate_bp`, t.cid, in.FinancialYear, in.Regime, in.FromPaise, in.ToPaise, in.RateBP))
}

func (t *payrollTx) SlabForUpdate(ctx context.Context, id uuid.UUID) (payroll.SlabView, error) {
	v, err := scanSlab(t.tx.QueryRow(ctx, `SELECT id, financial_year, regime, from_paise, to_paise, rate_bp FROM tax_slabs WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, t.cid))
	return v, nr(err)
}

func (t *payrollTx) UpdateSlab(ctx context.Context, id uuid.UUID, in payroll.SlabInput) (payroll.SlabView, error) {
	v, err := scanSlab(t.tx.QueryRow(ctx, `UPDATE tax_slabs SET from_paise=$3, to_paise=$4, rate_bp=$5 WHERE id=$1 AND company_id=$2
		RETURNING id, financial_year, regime, from_paise, to_paise, rate_bp`, id, t.cid, in.FromPaise, in.ToPaise, in.RateBP))
	return v, nr(err)
}

func (t *payrollTx) ParamsAt(ctx context.Context, fy, regime string) (*payroll.ParamsView, error) {
	var v payroll.ParamsView
	err := t.tx.QueryRow(ctx, `SELECT financial_year, regime, std_deduction_paise, rebate_limit_paise, rebate_max_paise, marginal_relief, cess_bp FROM tax_regime_params WHERE company_id=$1 AND financial_year=$2 AND regime=$3`, t.cid, fy, regime).
		Scan(&v.FinancialYear, &v.Regime, &v.StdDeductionPaise, &v.RebateLimitPaise, &v.RebateMaxPaise, &v.MarginalRelief, &v.CessBP)
	if nr(err) == domain.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func (t *payrollTx) UpsertParams(ctx context.Context, in payroll.ParamsView) (out payroll.ParamsView, err error) {
	err = t.tx.QueryRow(ctx, `INSERT INTO tax_regime_params (company_id, financial_year, regime, std_deduction_paise, rebate_limit_paise, rebate_max_paise, marginal_relief, cess_bp)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT (company_id, financial_year, regime) DO UPDATE SET std_deduction_paise=EXCLUDED.std_deduction_paise,
		rebate_limit_paise=EXCLUDED.rebate_limit_paise, rebate_max_paise=EXCLUDED.rebate_max_paise, marginal_relief=EXCLUDED.marginal_relief, cess_bp=EXCLUDED.cess_bp
		RETURNING financial_year, regime, std_deduction_paise, rebate_limit_paise, rebate_max_paise, marginal_relief, cess_bp`,
		t.cid, in.FinancialYear, in.Regime, in.StdDeductionPaise, in.RebateLimitPaise, in.RebateMaxPaise, in.MarginalRelief, in.CessBP).
		Scan(&out.FinancialYear, &out.Regime, &out.StdDeductionPaise, &out.RebateLimitPaise, &out.RebateMaxPaise, &out.MarginalRelief, &out.CessBP)
	return
}

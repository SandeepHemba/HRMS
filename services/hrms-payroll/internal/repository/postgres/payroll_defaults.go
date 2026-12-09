package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
)

// ensureDefaults seeds a company's payroll masters once (idempotent). The seed data lives in
// the domain (payroll.DefaultHeads, DefaultStatutory, RegimeRows).
func ensureDefaults(ctx context.Context, tx pgx.Tx, cid uuid.UUID) error {
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM payroll_settings WHERE company_id = $1`, cid).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO payroll_settings (company_id) VALUES ($1) ON CONFLICT DO NOTHING`, cid); err != nil {
		return err
	}
	for _, h := range payroll.DefaultHeads {
		var f *string
		if h.Formula != "" {
			f = &h.Formula
		}
		if _, err := tx.Exec(ctx, `INSERT INTO salary_heads (company_id, code, name, head_type, calculation_type, formula_expression, is_taxable, is_pf_wage, is_esi_wage, is_pt_wage, display_order, is_system)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) ON CONFLICT DO NOTHING`,
			cid, h.Code, h.Name, h.Type, h.Calc, f, h.Taxable, h.PF, h.ESI, h.PT, h.Order, h.System); err != nil {
			return err
		}
	}
	for _, s := range payroll.DefaultStatutory() {
		if _, err := tx.Exec(ctx, `INSERT INTO statutory_configs (company_id, config_type, state_code, effective_from, rules_json)
			VALUES ($1,$2,$3,'2024-04-01',$4) ON CONFLICT DO NOTHING`, cid, s.Type, s.State, jsonb(s.Rules)); err != nil {
			return err
		}
	}
	for _, r := range payroll.RegimeRows() {
		if _, err := tx.Exec(ctx, `INSERT INTO tax_regime_params (company_id, financial_year, regime, std_deduction_paise, rebate_limit_paise, rebate_max_paise, marginal_relief, cess_bp)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`,
			cid, payroll.DefaultFY, r.Regime, r.Cfg.StdDeduction, r.Cfg.RebateLimit, r.Cfg.RebateMax, r.Cfg.MarginalRelief, r.Cfg.CessBP); err != nil {
			return err
		}
		for _, sl := range r.Cfg.Slabs {
			var to *int64
			if sl.To != 0 {
				v := sl.To
				to = &v
			}
			if _, err := tx.Exec(ctx, `INSERT INTO tax_slabs (company_id, financial_year, regime, from_paise, to_paise, rate_bp)
				VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, cid, payroll.DefaultFY, r.Regime, sl.From, to, sl.RateBP); err != nil {
				return err
			}
		}
	}
	return nil
}

package payroll

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/engine"
)

const defaultFY = "2026-27"

type defHead struct {
	Code, Name, Type, Calc, Formula string
	Taxable, PF, ESI, PT, System    bool
	Order                           int
}

var defaultHeads = []defHead{
	{"BASIC", "Basic Salary", "EARNING", "FIXED", "", true, true, true, true, false, 10},
	{"HRA", "House Rent Allowance", "EARNING", "PERCENTAGE_OF_HEAD", "40 / 100 * BASIC", true, false, true, true, false, 20},
	{"CONV", "Conveyance Allowance", "EARNING", "FIXED", "", true, false, true, true, false, 30},
	{"SPL_ALLOW", "Special Allowance", "EARNING", "FIXED", "", true, false, true, true, false, 40},
	{"BONUS", "Bonus / Incentive", "EARNING", "FIXED", "", true, false, true, true, false, 50},
	{"OT_PAY", "Overtime Pay", "EARNING", "STATUTORY", "", true, false, true, true, true, 60},
	{"ARREARS", "Arrears", "EARNING", "STATUTORY", "", true, false, false, true, true, 70},
	{"PF_EE", "Provident Fund (Employee)", "DEDUCTION", "STATUTORY", "", false, false, false, false, true, 100},
	{"ESI_EE", "ESI (Employee)", "DEDUCTION", "STATUTORY", "", false, false, false, false, true, 110},
	{"PT", "Professional Tax", "DEDUCTION", "STATUTORY", "", false, false, false, false, true, 120},
	{"LWF_EE", "Labour Welfare Fund (Employee)", "DEDUCTION", "STATUTORY", "", false, false, false, false, true, 130},
	{"TDS", "Income Tax (TDS)", "DEDUCTION", "STATUTORY", "", false, false, false, false, true, 140},
	{"INSURANCE_DED", "Insurance Premium", "DEDUCTION", "STATUTORY", "", false, false, false, false, true, 145},
	{"LOAN_DED", "Loan Recovery", "DEDUCTION", "STATUTORY", "", false, false, false, false, true, 150},
	{"UNIFORM_DED", "Uniform Recovery", "DEDUCTION", "STATUTORY", "", false, false, false, false, true, 160},
	{"ARREARS_REC", "Arrears Recovery", "DEDUCTION", "STATUTORY", "", false, false, false, false, true, 170},
	{"PF_ER", "Provident Fund (Employer)", "EMPLOYER_CONTRIBUTION", "STATUTORY", "", false, false, false, false, true, 200},
	{"ESI_ER", "ESI (Employer)", "EMPLOYER_CONTRIBUTION", "STATUTORY", "", false, false, false, false, true, 210},
	{"LWF_ER", "Labour Welfare Fund (Employer)", "EMPLOYER_CONTRIBUTION", "STATUTORY", "", false, false, false, false, true, 220},
	{"BONUS_ACCRUAL", "Statutory Bonus Accrual", "EMPLOYER_CONTRIBUTION", "STATUTORY", "", false, false, false, false, true, 230},
}

type defStat struct {
	Type, State string
	Rules       map[string]any
}

// Reference defaults; admins edit them in the statutory master. PT/LWF values are
// representative state schedules and must be verified against current notifications.
func defaultStatutory() []defStat {
	slab := func(min, max, amt int64, gender string, month int) map[string]any {
		return map[string]any{"min_paise": min * 100, "max_paise": max * 100, "amount_paise": amt * 100, "gender": gender, "month": month}
	}
	return []defStat{
		{"EPF", "ALL", map[string]any{"ee_bp": 1200, "er_bp": 1200, "eps_bp": 833, "admin_bp": 50, "edli_bp": 50, "wage_ceiling_paise": 1500000, "cap_on_ceiling": true}},
		{"ESIC", "ALL", map[string]any{"ee_bp": 75, "er_bp": 325, "ceiling_paise": 2100000}},
		{"BONUS", "ALL", map[string]any{"pct_bp": 833, "calc_ceiling_paise": 700000, "eligible_ceiling_paise": 2100000}},
		{"PT", "29", map[string]any{"months": []int{}, "slabs": []any{slab(0, 24999, 0, "", 0), slab(25000, 0, 200, "", 0), slab(25000, 0, 300, "", 2)}}}, // Karnataka
		{"PT", "27", map[string]any{"months": []int{}, "slabs": []any{ // Maharashtra
			slab(0, 7500, 0, "MALE", 0), slab(7501, 10000, 175, "MALE", 0), slab(10001, 0, 200, "MALE", 0), slab(10001, 0, 300, "MALE", 2),
			slab(0, 25000, 0, "FEMALE", 0), slab(25001, 0, 200, "FEMALE", 0), slab(25001, 0, 300, "FEMALE", 2)}}},
		{"PT", "33", map[string]any{"months": []int{9, 3}, "slabs": []any{slab(0, 21000, 0, "", 0), slab(21001, 30000, 135, "", 0), slab(30001, 45000, 315, "", 0), slab(45001, 60000, 690, "", 0), slab(60001, 75000, 1025, "", 0), slab(75001, 0, 1250, "", 0)}}}, // Tamil Nadu, half-yearly
		{"PT", "36", map[string]any{"months": []int{}, "slabs": []any{slab(0, 15000, 0, "", 0), slab(15001, 20000, 150, "", 0), slab(20001, 0, 200, "", 0)}}},                                                                                                       // Telangana
		{"LWF", "29", map[string]any{"ee_paise": 2000, "er_paise": 4000, "months": []int{12}}},
		{"LWF", "27", map[string]any{"ee_paise": 2500, "er_paise": 7500, "months": []int{6, 12}}},
	}
}

func regimeRows() []struct {
	Regime string
	Cfg    engine.RegimeConfig
} {
	return []struct {
		Regime string
		Cfg    engine.RegimeConfig
	}{{"NEW", engine.DefaultNewRegime}, {"OLD", engine.DefaultOldRegime}}
}

// ensureDefaults seeds a company's payroll masters once (idempotent).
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
	for _, h := range defaultHeads {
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
	for _, s := range defaultStatutory() {
		if _, err := tx.Exec(ctx, `INSERT INTO statutory_configs (company_id, config_type, state_code, effective_from, rules_json)
			VALUES ($1,$2,$3,'2024-04-01',$4) ON CONFLICT DO NOTHING`, cid, s.Type, s.State, jsonb(s.Rules)); err != nil {
			return err
		}
	}
	for _, r := range regimeRows() {
		if _, err := tx.Exec(ctx, `INSERT INTO tax_regime_params (company_id, financial_year, regime, std_deduction_paise, rebate_limit_paise, rebate_max_paise, marginal_relief, cess_bp)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`,
			cid, defaultFY, r.Regime, r.Cfg.StdDeduction, r.Cfg.RebateLimit, r.Cfg.RebateMax, r.Cfg.MarginalRelief, r.Cfg.CessBP); err != nil {
			return err
		}
		for _, sl := range r.Cfg.Slabs {
			var to *int64
			if sl.To != 0 {
				v := sl.To
				to = &v
			}
			if _, err := tx.Exec(ctx, `INSERT INTO tax_slabs (company_id, financial_year, regime, from_paise, to_paise, rate_bp)
				VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, cid, defaultFY, r.Regime, sl.From, to, sl.RateBP); err != nil {
				return err
			}
		}
	}
	return nil
}

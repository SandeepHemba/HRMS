package payroll

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/engine"
)

// loadStatutory resolves the effective statutory configuration for a state on a date.
// A state-specific row wins over the ALL row; EPF/ESIC fall back to the engine defaults.
func loadStatutory(ctx context.Context, tx pgx.Tx, cid uuid.UUID, state string, on time.Time) (engine.Statutory, error) {
	st := engine.Statutory{EPF: engine.DefaultEPF, ESIC: engine.DefaultESIC}
	rows, err := tx.Query(ctx, `SELECT config_type, rules_json FROM statutory_configs
		WHERE company_id=$1 AND state_code IN ($2,'ALL') AND area_code='' AND effective_from <= $3 AND (effective_to IS NULL OR effective_to >= $3)
		ORDER BY config_type, (state_code='ALL'), effective_from DESC`, cid, state, on)
	if err != nil {
		return st, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var typ string
		var raw []byte
		if err := rows.Scan(&typ, &raw); err != nil {
			return st, err
		}
		if seen[typ] {
			continue
		}
		seen[typ] = true
		switch typ {
		case "EPF":
			var d epfDoc
			if err := json.Unmarshal(raw, &d); err != nil {
				return st, fmt.Errorf("EPF config: %w", err)
			}
			st.EPF = engine.EPFConfig{EEBP: d.EEBP, ERBP: d.ERBP, EPSBP: d.EPSBP, AdminBP: d.AdminBP, EDLIBP: d.EDLIBP, WageCeiling: d.WageCeiling, CapOnCeiling: d.CapOnCeiling}
		case "ESIC":
			var d esicDoc
			if err := json.Unmarshal(raw, &d); err != nil {
				return st, fmt.Errorf("ESIC config: %w", err)
			}
			st.ESIC = engine.ESICConfig{EEBP: d.EEBP, ERBP: d.ERBP, Ceiling: d.Ceiling}
		case "PT":
			var d ptDoc
			if err := json.Unmarshal(raw, &d); err != nil {
				return st, fmt.Errorf("PT config: %w", err)
			}
			st.PT.Months = d.Months
			for _, s := range d.Slabs {
				st.PT.Slabs = append(st.PT.Slabs, engine.PTSlab{Min: s.Min, Max: s.Max, Amount: s.Amount, Gender: s.Gender, Month: s.Month})
			}
		case "LWF":
			var d lwfDoc
			if err := json.Unmarshal(raw, &d); err != nil {
				return st, fmt.Errorf("LWF config: %w", err)
			}
			st.LWF = engine.LWFConfig{EE: d.EE, ER: d.ER, Months: d.Months}
		case "BONUS":
			var d bonusDoc
			if err := json.Unmarshal(raw, &d); err != nil {
				return st, fmt.Errorf("BONUS config: %w", err)
			}
			st.Bonus = &engine.BonusConfig{PctBP: d.PctBP, CalcCeiling: d.CalcCeil, Eligible: d.Eligible}
		}
	}
	return st, rows.Err()
}

// loadRegime reads a regime's parameters and slabs for a financial year; defaults apply
// when the company has none stored.
func loadRegime(ctx context.Context, tx pgx.Tx, cid uuid.UUID, fy string, r engine.Regime) (engine.RegimeConfig, error) {
	cfg := engine.DefaultNewRegime
	if r == engine.OldRegime {
		cfg = engine.DefaultOldRegime
	}
	err := tx.QueryRow(ctx, `SELECT std_deduction_paise, rebate_limit_paise, rebate_max_paise, marginal_relief, cess_bp FROM tax_regime_params
		WHERE company_id=$1 AND financial_year=$2 AND regime=$3`, cid, fy, string(r)).Scan(&cfg.StdDeduction, &cfg.RebateLimit, &cfg.RebateMax, &cfg.MarginalRelief, &cfg.CessBP)
	if err != nil && err != pgx.ErrNoRows {
		return cfg, err
	}
	rows, err := tx.Query(ctx, `SELECT from_paise, to_paise, rate_bp FROM tax_slabs WHERE company_id=$1 AND financial_year=$2 AND regime=$3 ORDER BY from_paise`, cid, fy, string(r))
	if err != nil {
		return cfg, err
	}
	defer rows.Close()
	var slabs []engine.TaxSlab
	for rows.Next() {
		var from int64
		var to *int64
		var rate int64
		if err := rows.Scan(&from, &to, &rate); err != nil {
			return cfg, err
		}
		sl := engine.TaxSlab{From: from, RateBP: rate}
		if to != nil {
			sl.To = *to
		}
		slabs = append(slabs, sl)
	}
	if len(slabs) > 0 {
		cfg.Slabs = slabs
	}
	return cfg, rows.Err()
}

func settingsFor(all []SettingsView, loc *uuid.UUID) SettingsView {
	var def SettingsView
	for _, s := range all {
		if s.LocationID == nil {
			def = s
		} else if loc != nil && *s.LocationID == *loc {
			return s
		}
	}
	return def
}

func engineSettings(s SettingsView) engine.Settings {
	return engine.Settings{DaysBasis: engine.DaysBasis(s.DaysBasis), Rounding: engine.Rounding(s.RoundingMode), OTMultiBP: int64(s.OTMultiplierBP)}
}

// companyState returns the company's GST state code (fallback statutory state).
func companyState(ctx context.Context, tx pgx.Tx, cid uuid.UUID) (string, error) {
	var st string
	err := tx.QueryRow(ctx, `SELECT gst_state_code FROM companies WHERE id=$1`, cid).Scan(&st)
	return st, err
}

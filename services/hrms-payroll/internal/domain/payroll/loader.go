package payroll

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/engine"
)

// StatRow is one stored statutory configuration document of a type.
type StatRow struct {
	Type string
	Raw  []byte
}

// LoaderTx is the persistence the calculation inputs need.
type LoaderTx interface {
	// StatutoryRows returns the configurations effective on a date for a state and the ALL
	// state, ordered so that for each type a state-specific row precedes the ALL row and the
	// most recent effective_from comes first.
	StatutoryRows(ctx context.Context, state string, on time.Time) ([]StatRow, error)
	CompanyState(ctx context.Context) (string, error)
}

// loadStatutory resolves the effective statutory configuration for a state on a date.
// A state-specific row wins over the ALL row; EPF/ESIC fall back to the engine defaults.
func loadStatutory(ctx context.Context, tx interface {
	StatutoryRows(context.Context, string, time.Time) ([]StatRow, error)
}, state string, on time.Time) (engine.Statutory, error) {
	st := engine.Statutory{EPF: engine.DefaultEPF, ESIC: engine.DefaultESIC}
	rows, err := tx.StatutoryRows(ctx, state, on)
	if err != nil {
		return st, err
	}
	seen := map[string]bool{}
	for _, r := range rows {
		typ, raw := r.Type, r.Raw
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
	return st, nil
}

// loadRegime reads a regime's parameters and slabs for a financial year; defaults apply
// when the company has none stored.
func loadRegime(ctx context.Context, tx MasterTx, fy string, r engine.Regime) (engine.RegimeConfig, error) {
	cfg := engine.DefaultNewRegime
	if r == engine.OldRegime {
		cfg = engine.DefaultOldRegime
	}
	p, err := tx.ParamsAt(ctx, fy, string(r))
	if err != nil {
		return cfg, err
	}
	if p != nil {
		cfg.StdDeduction, cfg.RebateLimit, cfg.RebateMax, cfg.MarginalRelief, cfg.CessBP = p.StdDeductionPaise, p.RebateLimitPaise, p.RebateMaxPaise, p.MarginalRelief, int64(p.CessBP)
	}
	all, err := tx.TaxSlabs(ctx, fy)
	if err != nil {
		return cfg, err
	}
	var slabs []engine.TaxSlab
	for _, s := range all {
		if s.Regime != string(r) {
			continue
		}
		sl := engine.TaxSlab{From: s.FromPaise, RateBP: int64(s.RateBP)}
		if s.ToPaise != nil {
			sl.To = *s.ToPaise
		}
		slabs = append(slabs, sl)
	}
	if len(slabs) > 0 {
		cfg.Slabs = slabs
	}
	return cfg, nil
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

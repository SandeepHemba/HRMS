package payroll

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/engine"
	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// MasterTx is the persistence the payroll masters need: settings, salary heads, statutory
// configuration and tax slabs. Methods named ...ForUpdate lock the row for the transaction;
// lookups of a missing row return domain.ErrNoRows unless documented as optional.
type MasterTx interface {
	Audit(ctx context.Context, e domain.AuditEntry) error

	Settings(ctx context.Context) ([]SettingsView, error)
	SettingsAt(ctx context.Context, location *uuid.UUID) (*SettingsView, error) // nil when none stored
	UpsertSettings(ctx context.Context, in SettingsInput) (SettingsView, error)
	OpenRuns(ctx context.Context) (int, error) // DRAFT / PROCESSED runs

	Heads(ctx context.Context, activeOnly bool) ([]HeadView, error)
	HeadForUpdate(ctx context.Context, id uuid.UUID) (HeadView, error)
	InsertHead(ctx context.Context, w HeadWrite) (HeadView, error)
	UpdateHead(ctx context.Context, id uuid.UUID, w HeadWrite) (HeadView, error)
	HeadUsage(ctx context.Context, id uuid.UUID) (int, error) // structure components using the head
	DeactivateHead(ctx context.Context, id uuid.UUID) error
	DeleteHead(ctx context.Context, id uuid.UUID) error

	Statutory(ctx context.Context, typ, state string) ([]StatView, error)
	SupersedeStatutory(ctx context.Context, typ, state, area string, from time.Time) error
	InsertStatutory(ctx context.Context, in StatInput, from time.Time) (StatView, error)
	StatutoryForUpdate(ctx context.Context, id uuid.UUID) (StatView, error)
	UpdateStatutory(ctx context.Context, id uuid.UUID, rules []byte, to *string) (StatView, error)

	TaxParams(ctx context.Context, fy string) ([]ParamsView, error)
	TaxSlabs(ctx context.Context, fy string) ([]SlabView, error)
	SlabRanges(ctx context.Context, fy, regime string) ([]SlabRange, error)
	InsertSlab(ctx context.Context, in SlabInput) (SlabView, error)
	SlabForUpdate(ctx context.Context, id uuid.UUID) (SlabView, error)
	UpdateSlab(ctx context.Context, id uuid.UUID, in SlabInput) (SlabView, error)
	ParamsAt(ctx context.Context, fy, regime string) (*ParamsView, error) // nil when none stored
	UpsertParams(ctx context.Context, in ParamsView) (ParamsView, error)
}

// ---------------------------------------------------------------------------
// Settings
// ---------------------------------------------------------------------------

func (s *Service) ListSettings(ctx context.Context, a domain.Actor) (out []SettingsView, err error) {
	err = s.do(ctx, a, "payroll settings", func(ctx context.Context, tx Tx, _ uuid.UUID) (err error) {
		out, err = tx.Settings(ctx)
		return
	})
	return
}

func (s *Service) PutSettings(ctx context.Context, a domain.Actor, in SettingsInput) (out SettingsView, err error) {
	if in.OTMultiplierBP == 0 {
		in.OTMultiplierBP = 20000
	}
	err = s.do(ctx, a, "payroll settings", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		if err := assertNoOpenRun(ctx, tx); err != nil {
			return err
		}
		prev, err := tx.SettingsAt(ctx, in.LocationID)
		if err != nil {
			return err
		}
		if out, err = tx.UpsertSettings(ctx, in); err != nil {
			return err
		}
		var pv any
		if prev != nil {
			pv = *prev
		}
		return audit(ctx, tx, cid, "PAYROLL_SETTINGS_UPDATED", "payroll_settings", out.ID.String(), pv, out, "")
	})
	return
}

// assertNoOpenRun blocks rule changes while a DRAFT/PROCESSED run exists, so a run is
// always reproducible from the settings it was computed with.
func assertNoOpenRun(ctx context.Context, tx interface {
	OpenRuns(context.Context) (int, error)
}) error {
	n, err := tx.OpenRuns(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		return domerr.Conflict("finish or lock the open payroll run before changing payroll rules")
	}
	return nil
}

// ---------------------------------------------------------------------------
// Salary heads
// ---------------------------------------------------------------------------

var headCodeRe = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,19}$`)

func (s *Service) ListHeads(ctx context.Context, a domain.Actor) (out []HeadView, err error) {
	err = s.do(ctx, a, "salary head", func(ctx context.Context, tx Tx, _ uuid.UUID) (err error) {
		out, err = tx.Heads(ctx, false)
		return
	})
	return
}

// ToDef converts a stored head into the engine's definition.
func ToDef(h HeadView) engine.HeadDef {
	d := engine.HeadDef{Code: h.Code, Type: engine.HeadType(h.HeadType), Calc: engine.CalcType(h.CalcType),
		Taxable: h.IsTaxable, PFWage: h.IsPFWage, ESIWage: h.IsESIWage, PTWage: h.IsPTWage}
	if h.Formula != nil {
		d.Formula = *h.Formula
	}
	if h.Rounding != nil {
		d.Rounding = engine.Rounding(*h.Rounding)
	}
	return d
}

// validateHead checks the shape of a head and that the formula parses, only references
// known heads and introduces no cycle.
func validateHead(in *HeadInput, others []HeadView) error {
	bad := map[string]string{}
	calc := in.CalcType
	switch calc {
	case "FORMULA", "PERCENTAGE_OF_HEAD":
		if in.Formula == nil || strings.TrimSpace(*in.Formula) == "" {
			bad["formula_expression"] = "a formula is required for this calculation type"
		}
	default:
		in.Formula = nil
	}
	if calc == "PERCENTAGE_OF_HEAD" && in.Formula != nil {
		if f, err := engine.ParseFormula(*in.Formula); err == nil && len(f.Refs()) != 1 {
			bad["formula_expression"] = "a percentage head must reference exactly one head, e.g. 40 / 100 * BASIC"
		}
	}
	if in.HeadType == "EMPLOYER_CONTRIBUTION" && calc != "STATUTORY" && calc != "FIXED" {
		bad["calculation_type"] = "employer contributions are fixed or statutory"
	}
	if len(bad) > 0 {
		return domerr.Validation(bad)
	}
	if in.Formula != nil {
		heads := []engine.HeadDef{}
		fixed := map[string]engine.Paise{}
		for _, o := range others {
			if o.Code == in.Code || !o.IsActive || o.CalcType == "STATUTORY" {
				continue
			}
			heads = append(heads, ToDef(o))
			fixed[o.Code] = engine.Rupees(10000)
		}
		heads = append(heads, engine.HeadDef{Code: in.Code, Type: engine.HeadType(in.HeadType), Calc: engine.CalcType(calc), Formula: *in.Formula})
		if _, err := engine.ResolveStructure(heads, fixed); err != nil {
			return domerr.Validation(map[string]string{"formula_expression": err.Error()})
		}
	}
	return nil
}

func (s *Service) CreateHead(ctx context.Context, a domain.Actor, in HeadInput) (out HeadView, err error) {
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	if in.Name = strings.TrimSpace(in.Name); in.Name == "" {
		return out, domerr.Validation(map[string]string{"name": "required"})
	}
	if !headCodeRe.MatchString(in.Code) {
		return out, domerr.Validation(map[string]string{"code": "1-20 characters: capital letters, digits and underscore, starting with a letter"})
	}
	if in.CalcType == "STATUTORY" {
		return out, domerr.Validation(map[string]string{"calculation_type": "statutory heads are managed by the system"})
	}
	err = s.do(ctx, a, "salary head", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		others, err := tx.Heads(ctx, false)
		if err != nil {
			return err
		}
		if err := validateHead(&in, others); err != nil {
			return err
		}
		out, err = tx.InsertHead(ctx, HeadWrite{Code: in.Code, Name: in.Name, HeadType: in.HeadType, CalcType: in.CalcType, Formula: in.Formula,
			Taxable: bv(in.IsTaxable, true), PFWage: bv(in.IsPFWage, false), ESIWage: bv(in.IsESIWage, false), PTWage: bv(in.IsPTWage, true),
			Rounding: in.Rounding, DisplayOrder: iv(in.DisplayOrder, 100), Active: bv(in.IsActive, true)})
		if err != nil {
			return err
		}
		return audit(ctx, tx, cid, "SALARY_HEAD_CREATED", "salary_heads", out.ID.String(), nil, out, "")
	})
	return
}

func (s *Service) UpdateHead(ctx context.Context, a domain.Actor, id uuid.UUID, in HeadInput) (out HeadView, err error) {
	if in.Name = strings.TrimSpace(in.Name); in.Name == "" {
		return out, domerr.Validation(map[string]string{"name": "required"})
	}
	err = s.do(ctx, a, "salary head", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		prev, err := tx.HeadForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if prev.IsSystem {
			// system heads: only name, display order, active flag and rounding are editable
			in.HeadType, in.CalcType, in.Formula = prev.HeadType, prev.CalcType, prev.Formula
		}
		in.Code = prev.Code
		if err := assertNoOpenRun(ctx, tx); err != nil {
			return err
		}
		if !prev.IsSystem {
			if in.CalcType == "STATUTORY" {
				return domerr.Validation(map[string]string{"calculation_type": "statutory heads are managed by the system"})
			}
			others, err := tx.Heads(ctx, false)
			if err != nil {
				return err
			}
			if err := validateHead(&in, others); err != nil {
				return err
			}
		}
		out, err = tx.UpdateHead(ctx, id, HeadWrite{Name: in.Name, HeadType: in.HeadType, CalcType: in.CalcType, Formula: in.Formula,
			Taxable: bv(in.IsTaxable, prev.IsTaxable), PFWage: bv(in.IsPFWage, prev.IsPFWage), ESIWage: bv(in.IsESIWage, prev.IsESIWage), PTWage: bv(in.IsPTWage, prev.IsPTWage),
			Rounding: in.Rounding, DisplayOrder: iv(in.DisplayOrder, prev.DisplayOrder), Active: bv(in.IsActive, prev.IsActive)})
		if err != nil {
			return err
		}
		return audit(ctx, tx, cid, "SALARY_HEAD_UPDATED", "salary_heads", id.String(), prev, out, "")
	})
	return
}

// DeleteHead removes an unused head, or deactivates one that salary structures still use.
func (s *Service) DeleteHead(ctx context.Context, a domain.Actor, id uuid.UUID) (deactivated bool, err error) {
	err = s.do(ctx, a, "salary head", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		prev, err := tx.HeadForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if prev.IsSystem {
			return domerr.Conflict("system heads cannot be deleted; deactivate them instead")
		}
		if err := assertNoOpenRun(ctx, tx); err != nil {
			return err
		}
		used, err := tx.HeadUsage(ctx, id)
		if err != nil {
			return err
		}
		refs, err := referencedBy(ctx, tx, prev.Code)
		if err != nil {
			return err
		}
		if len(refs) > 0 {
			return domerr.Conflict("head " + prev.Code + " is referenced by the formula of " + strings.Join(refs, ", "))
		}
		if used > 0 {
			deactivated = true
			if err := tx.DeactivateHead(ctx, id); err != nil {
				return err
			}
			return audit(ctx, tx, cid, "SALARY_HEAD_DEACTIVATED", "salary_heads", id.String(), prev, map[string]any{"is_active": false}, "")
		}
		if err := tx.DeleteHead(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "SALARY_HEAD_DELETED", "salary_heads", id.String(), prev, nil, "")
	})
	return
}

func referencedBy(ctx context.Context, tx Tx, code string) ([]string, error) {
	heads, err := tx.Heads(ctx, true)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, h := range heads {
		if h.Code == code || h.Formula == nil {
			continue
		}
		if f, err := engine.ParseFormula(*h.Formula); err == nil {
			for _, r := range f.Refs() {
				if r == code {
					out = append(out, h.Code)
				}
			}
		}
	}
	return out, nil
}

func (s *Service) ValidateFormula(ctx context.Context, a domain.Actor, in FormulaCheck) (res FormulaResult, err error) {
	res.References, res.UnknownHeads = []string{}, []string{}
	f, perr := engine.ParseFormula(in.Expression)
	if perr != nil {
		res.Error = perr.Error()
		return res, nil
	}
	err = s.do(ctx, a, "salary head", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		heads, err := tx.Heads(ctx, true)
		if err != nil {
			return err
		}
		known := map[string]bool{}
		for _, h := range heads {
			known[h.Code] = true
		}
		for _, r := range f.Refs() {
			res.References = append(res.References, r)
			if !known[r] {
				res.UnknownHeads = append(res.UnknownHeads, r)
			}
		}
		return nil
	})
	if err != nil {
		return res, err
	}
	if len(res.UnknownHeads) > 0 {
		res.Error = "unknown head(s): " + strings.Join(res.UnknownHeads, ", ")
		return res, nil
	}
	v, eerr := f.Eval(func(c string) (engine.Paise, bool) {
		if x, ok := in.Sample[c]; ok {
			return x, true
		}
		return engine.Rupees(10000), true
	})
	if eerr != nil {
		res.Error = eerr.Error()
		return res, nil
	}
	r := engine.RoundRat(v, engine.RoundExact2)
	res.Valid, res.ResultPaise = true, &r
	return res, nil
}

// ---------------------------------------------------------------------------
// Statutory configs
// ---------------------------------------------------------------------------

var stateRe = regexp.MustCompile(`^(ALL|[0-9]{2})$`)

func (s *Service) ListStatutory(ctx context.Context, a domain.Actor, typ, state string) (out []StatView, err error) {
	err = s.do(ctx, a, "statutory configuration", func(ctx context.Context, tx Tx, _ uuid.UUID) (err error) {
		out, err = tx.Statutory(ctx, typ, state)
		return
	})
	return
}

func (s *Service) CreateStatutory(ctx context.Context, a domain.Actor, in StatInput) (out StatView, err error) {
	if in.ConfigType == "" {
		return out, domerr.Validation(map[string]string{"config_type": "required"})
	}
	if in.StateCode == "" {
		in.StateCode = "ALL"
	}
	if !stateRe.MatchString(in.StateCode) {
		return out, domerr.Validation(map[string]string{"state_code": "use ALL or a 2-digit GST state code"})
	}
	from, err := parseDate("effective_from", in.EffectiveFrom)
	if err != nil {
		return out, err
	}
	if err = validateRules(in.ConfigType, in.Rules); err != nil {
		return out, err
	}
	err = s.do(ctx, a, "statutory configuration", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		if err := assertNoOpenRun(ctx, tx); err != nil {
			return err
		}
		// the new version supersedes whatever was open before it
		if err := tx.SupersedeStatutory(ctx, in.ConfigType, in.StateCode, in.AreaCode, from); err != nil {
			return err
		}
		var err error
		if out, err = tx.InsertStatutory(ctx, in, from); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "STATUTORY_CONFIG_CREATED", "statutory_configs", out.ID.String(), nil, out, "")
	})
	return
}

func (s *Service) UpdateStatutory(ctx context.Context, a domain.Actor, id uuid.UUID, in StatInput) (out StatView, err error) {
	err = s.do(ctx, a, "statutory configuration", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		prev, err := tx.StatutoryForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if err := validateRules(prev.ConfigType, in.Rules); err != nil {
			return err
		}
		if err := assertNoOpenRun(ctx, tx); err != nil {
			return err
		}
		if out, err = tx.UpdateStatutory(ctx, id, []byte(in.Rules), in.EffectiveTo); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "STATUTORY_CONFIG_UPDATED", "statutory_configs", id.String(), prev, out, "")
	})
	return
}

// ---- rule documents -------------------------------------------------------

type epfDoc struct {
	EEBP         int64 `json:"ee_bp"`
	ERBP         int64 `json:"er_bp"`
	EPSBP        int64 `json:"eps_bp"`
	AdminBP      int64 `json:"admin_bp"`
	EDLIBP       int64 `json:"edli_bp"`
	WageCeiling  int64 `json:"wage_ceiling_paise"`
	CapOnCeiling bool  `json:"cap_on_ceiling"`
}
type esicDoc struct {
	EEBP    int64 `json:"ee_bp"`
	ERBP    int64 `json:"er_bp"`
	Ceiling int64 `json:"ceiling_paise"`
}
type ptSlabDoc struct {
	Min    int64  `json:"min_paise"`
	Max    int64  `json:"max_paise"`
	Amount int64  `json:"amount_paise"`
	Gender string `json:"gender"`
	Month  int    `json:"month"`
}
type ptDoc struct {
	Months []int       `json:"months"`
	Slabs  []ptSlabDoc `json:"slabs"`
}
type lwfDoc struct {
	EE     int64 `json:"ee_paise"`
	ER     int64 `json:"er_paise"`
	Months []int `json:"months"`
}
type bonusDoc struct {
	PctBP    int64 `json:"pct_bp"`
	CalcCeil int64 `json:"calc_ceiling_paise"`
	Eligible int64 `json:"eligible_ceiling_paise"`
}

func decodeStrict(raw []byte, dst any) error {
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.DisallowUnknownFields()
	return d.Decode(dst)
}

func validateRules(typ string, raw json.RawMessage) error {
	fail := func(m string) error { return domerr.Validation(map[string]string{"rules_json": m}) }
	bp := func(v int64) bool { return v >= 0 && v <= 10000 }
	months := func(ms []int) bool {
		for _, m := range ms {
			if m < 1 || m > 12 {
				return false
			}
		}
		return true
	}
	switch typ {
	case "EPF":
		var r epfDoc
		if err := decodeStrict(raw, &r); err != nil {
			return fail("EPF rules: " + err.Error())
		}
		if !bp(r.EEBP) || !bp(r.ERBP) || !bp(r.EPSBP) || !bp(r.AdminBP) || !bp(r.EDLIBP) || r.WageCeiling <= 0 || r.EPSBP > r.ERBP {
			return fail("EPF rates must be 0-10000 basis points, EPS not above the employer rate, and a positive wage ceiling")
		}
	case "ESIC":
		var r esicDoc
		if err := decodeStrict(raw, &r); err != nil {
			return fail("ESIC rules: " + err.Error())
		}
		if !bp(r.EEBP) || !bp(r.ERBP) || r.Ceiling <= 0 {
			return fail("ESIC rates must be 0-10000 basis points with a positive ceiling")
		}
	case "PT":
		var r ptDoc
		if err := decodeStrict(raw, &r); err != nil {
			return fail("PT rules: " + err.Error())
		}
		if len(r.Slabs) == 0 || !months(r.Months) {
			return fail("add at least one slab; months must be 1-12")
		}
		for _, sl := range r.Slabs {
			if sl.Min < 0 || sl.Amount < 0 || (sl.Max != 0 && sl.Max < sl.Min) || sl.Month < 0 || sl.Month > 12 || (sl.Gender != "" && sl.Gender != "MALE" && sl.Gender != "FEMALE" && sl.Gender != "OTHER") {
				return fail("invalid PT slab")
			}
		}
	case "LWF":
		var r lwfDoc
		if err := decodeStrict(raw, &r); err != nil {
			return fail("LWF rules: " + err.Error())
		}
		if r.EE < 0 || r.ER < 0 || len(r.Months) == 0 || !months(r.Months) {
			return fail("LWF needs non-negative amounts and months 1-12")
		}
	case "BONUS":
		var r bonusDoc
		if err := decodeStrict(raw, &r); err != nil {
			return fail("BONUS rules: " + err.Error())
		}
		if r.PctBP < 833 || r.PctBP > 2000 {
			return fail("statutory bonus is 8.33% to 20% (833-2000 basis points)")
		}
	default:
		return fail("unknown config type")
	}
	return nil
}

// ---------------------------------------------------------------------------
// Tax slabs and regime parameters
// ---------------------------------------------------------------------------

var fyRe = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}$`)

func (s *Service) ListTax(ctx context.Context, a domain.Actor, fy string) (out TaxView, err error) {
	if fy == "" {
		fy = DefaultFY
	}
	err = s.do(ctx, a, "tax slab", func(ctx context.Context, tx Tx, _ uuid.UUID) (err error) {
		out = TaxView{}
		if out.Params, err = tx.TaxParams(ctx, fy); err != nil {
			return err
		}
		out.Slabs, err = tx.TaxSlabs(ctx, fy)
		return err
	})
	return
}

// checkSlabs verifies a regime's slabs are contiguous from zero with one open-ended top slab.
func checkSlabs(ranges []SlabRange) error {
	var next int64
	open := false
	for _, r := range ranges {
		if open || r.From != next {
			return domerr.Validation(map[string]string{"from_paise": fmt.Sprintf("slabs must be contiguous: expected a slab starting at ₹%d", next/100)})
		}
		if r.To == nil {
			open = true
		} else {
			next = *r.To
		}
	}
	if len(ranges) > 0 && !open {
		return domerr.Validation(map[string]string{"to_paise": "the top slab must be open-ended"})
	}
	return nil
}

func (s *Service) CreateSlab(ctx context.Context, a domain.Actor, in SlabInput) (out SlabView, err error) {
	if in.FinancialYear == "" {
		in.FinancialYear = DefaultFY
	}
	if !fyRe.MatchString(in.FinancialYear) || in.Regime == "" {
		return out, domerr.Validation(map[string]string{"financial_year": "use e.g. 2026-27", "regime": "NEW or OLD"})
	}
	err = s.do(ctx, a, "tax slab", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		if err := assertNoOpenRun(ctx, tx); err != nil {
			return err
		}
		var err error
		if out, err = tx.InsertSlab(ctx, in); err != nil {
			return err
		}
		if err := s.checkRegime(ctx, tx, out.FinancialYear, out.Regime); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "TAX_SLAB_CREATED", "tax_slabs", out.ID.String(), nil, out, "")
	})
	return
}

func (s *Service) checkRegime(ctx context.Context, tx Tx, fy, regime string) error {
	ranges, err := tx.SlabRanges(ctx, fy, regime)
	if err != nil {
		return err
	}
	return checkSlabs(ranges)
}

func (s *Service) UpdateSlab(ctx context.Context, a domain.Actor, id uuid.UUID, in SlabInput) (out SlabView, err error) {
	err = s.do(ctx, a, "tax slab", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		prev, err := tx.SlabForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if err := assertNoOpenRun(ctx, tx); err != nil {
			return err
		}
		if out, err = tx.UpdateSlab(ctx, id, in); err != nil {
			return err
		}
		if err := s.checkRegime(ctx, tx, out.FinancialYear, out.Regime); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "TAX_SLAB_UPDATED", "tax_slabs", id.String(), prev, out, "")
	})
	return
}

func (s *Service) PutParams(ctx context.Context, a domain.Actor, in ParamsView) (out ParamsView, err error) {
	if in.FinancialYear == "" {
		in.FinancialYear = DefaultFY
	}
	if !fyRe.MatchString(in.FinancialYear) || (in.Regime != "NEW" && in.Regime != "OLD") || in.CessBP < 0 || in.CessBP > 2000 {
		return out, domerr.Validation(map[string]string{"regime": "NEW or OLD with a valid financial year and cess"})
	}
	err = s.do(ctx, a, "tax parameters", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		if err := assertNoOpenRun(ctx, tx); err != nil {
			return err
		}
		prev, err := tx.ParamsAt(ctx, in.FinancialYear, in.Regime)
		if err != nil {
			return err
		}
		if out, err = tx.UpsertParams(ctx, in); err != nil {
			return err
		}
		var pv any
		if prev != nil {
			pv = *prev
		}
		return audit(ctx, tx, cid, "TAX_PARAMS_UPDATED", "tax_regime_params", out.FinancialYear+"/"+out.Regime, pv, out, "")
	})
	return
}

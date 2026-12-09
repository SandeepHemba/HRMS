package payroll

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/engine"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// ---------------------------------------------------------------------------
// Settings
// ---------------------------------------------------------------------------

type SettingsView struct {
	ID                  uuid.UUID  `json:"id"`
	LocationID          *uuid.UUID `json:"location_id"`
	DaysBasis           string     `json:"days_basis"`
	RoundingMode        string     `json:"rounding_mode"`
	AttendanceCutoffDay int        `json:"attendance_cutoff_day"`
	DefaultTaxRegime    string     `json:"default_tax_regime"`
	OTMultiplierBP      int        `json:"ot_multiplier_bp"`
}

type SettingsInput struct {
	LocationID          *uuid.UUID `json:"location_id"`
	DaysBasis           string     `json:"days_basis" binding:"required,oneof=CALENDAR_DAYS FIXED_30 FIXED_26"`
	RoundingMode        string     `json:"rounding_mode" binding:"required,oneof=NEAREST_RUPEE ROUND_UP ROUND_DOWN EXACT_2_DECIMALS"`
	AttendanceCutoffDay int        `json:"attendance_cutoff_day" binding:"required,min=1,max=31"`
	DefaultTaxRegime    string     `json:"default_tax_regime" binding:"required,oneof=NEW OLD"`
	OTMultiplierBP      int        `json:"ot_multiplier_bp" binding:"omitempty,min=10000,max=40000"`
}

const settingsCols = `id, location_id, days_basis, rounding_mode, attendance_cutoff_day, default_tax_regime, ot_multiplier_bp`

func scanSettings(r pgx.Row) (SettingsView, error) {
	var v SettingsView
	err := r.Scan(&v.ID, &v.LocationID, &v.DaysBasis, &v.RoundingMode, &v.AttendanceCutoffDay, &v.DefaultTaxRegime, &v.OTMultiplierBP)
	return v, err
}

func (s *Service) ListSettings(ctx context.Context, p middleware.Principal) (out []SettingsView, err error) {
	err = s.tx(ctx, p, "payroll settings", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		out, err = loadSettings(ctx, tx, cid)
		return err
	})
	return
}

func loadSettings(ctx context.Context, tx pgx.Tx, cid uuid.UUID) ([]SettingsView, error) {
	rows, err := tx.Query(ctx, `SELECT `+settingsCols+` FROM payroll_settings WHERE company_id=$1 ORDER BY location_id NULLS FIRST`, cid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SettingsView{}
	for rows.Next() {
		v, err := scanSettings(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Service) PutSettings(ctx context.Context, p middleware.Principal, in SettingsInput) (out SettingsView, err error) {
	if in.OTMultiplierBP == 0 {
		in.OTMultiplierBP = 20000
	}
	err = s.tx(ctx, p, "payroll settings", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		if err := assertNoOpenRun(ctx, tx, cid); err != nil {
			return err
		}
		prev, perr := scanSettings(tx.QueryRow(ctx, `SELECT `+settingsCols+` FROM payroll_settings WHERE company_id=$1 AND location_id IS NOT DISTINCT FROM $2`, cid, in.LocationID))
		var err error
		out, err = scanSettings(tx.QueryRow(ctx, `INSERT INTO payroll_settings (company_id, location_id, days_basis, rounding_mode, attendance_cutoff_day, default_tax_regime, ot_multiplier_bp)
			VALUES ($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT (company_id, COALESCE(location_id, '00000000-0000-0000-0000-000000000000'::uuid)) DO UPDATE SET
			  days_basis=EXCLUDED.days_basis, rounding_mode=EXCLUDED.rounding_mode, attendance_cutoff_day=EXCLUDED.attendance_cutoff_day,
			  default_tax_regime=EXCLUDED.default_tax_regime, ot_multiplier_bp=EXCLUDED.ot_multiplier_bp
			RETURNING `+settingsCols, cid, in.LocationID, in.DaysBasis, in.RoundingMode, in.AttendanceCutoffDay, in.DefaultTaxRegime, in.OTMultiplierBP))
		if err != nil {
			return err
		}
		var pv any
		if perr == nil {
			pv = prev
		}
		return auditLog(ctx, q, cid, "PAYROLL_SETTINGS_UPDATED", "payroll_settings", out.ID.String(), pv, out, "")
	})
	return
}

// assertNoOpenRun blocks rule changes while a DRAFT/PROCESSED run exists, so a run is
// always reproducible from the settings it was computed with.
func assertNoOpenRun(ctx context.Context, tx pgx.Tx, cid uuid.UUID) error {
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM payroll_runs WHERE company_id=$1 AND status IN ('DRAFT','PROCESSED')`, cid).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return httpx.Conflict("finish or lock the open payroll run before changing payroll rules")
	}
	return nil
}

// ---------------------------------------------------------------------------
// Salary heads
// ---------------------------------------------------------------------------

type HeadView struct {
	ID           uuid.UUID `json:"id"`
	Code         string    `json:"code"`
	Name         string    `json:"name"`
	HeadType     string    `json:"head_type"`
	CalcType     string    `json:"calculation_type"`
	Formula      *string   `json:"formula_expression"`
	IsTaxable    bool      `json:"is_taxable"`
	IsPFWage     bool      `json:"is_pf_wage"`
	IsESIWage    bool      `json:"is_esi_wage"`
	IsPTWage     bool      `json:"is_pt_wage"`
	Rounding     *string   `json:"rounding_mode"`
	DisplayOrder int       `json:"display_order"`
	IsSystem     bool      `json:"is_system"`
	IsActive     bool      `json:"is_active"`
}

type HeadInput struct {
	Code         string  `json:"code" binding:"max=20"` // required on create only
	Name         string  `json:"name" binding:"required,max=80"`
	HeadType     string  `json:"head_type" binding:"required,oneof=EARNING DEDUCTION EMPLOYER_CONTRIBUTION"`
	CalcType     string  `json:"calculation_type" binding:"required,oneof=FIXED PERCENTAGE_OF_HEAD FORMULA STATUTORY"`
	Formula      *string `json:"formula_expression"`
	IsTaxable    *bool   `json:"is_taxable"`
	IsPFWage     *bool   `json:"is_pf_wage"`
	IsESIWage    *bool   `json:"is_esi_wage"`
	IsPTWage     *bool   `json:"is_pt_wage"`
	Rounding     *string `json:"rounding_mode" binding:"omitempty,oneof=NEAREST_RUPEE ROUND_UP ROUND_DOWN EXACT_2_DECIMALS"`
	DisplayOrder *int    `json:"display_order"`
	IsActive     *bool   `json:"is_active"`
}

var headCodeRe = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,19}$`)

const headCols = `id, code, name, head_type, calculation_type, formula_expression, is_taxable, is_pf_wage, is_esi_wage, is_pt_wage, rounding_mode, display_order, is_system, is_active`

func scanHead(r pgx.Row) (HeadView, error) {
	var h HeadView
	err := r.Scan(&h.ID, &h.Code, &h.Name, &h.HeadType, &h.CalcType, &h.Formula, &h.IsTaxable, &h.IsPFWage, &h.IsESIWage, &h.IsPTWage, &h.Rounding, &h.DisplayOrder, &h.IsSystem, &h.IsActive)
	return h, err
}

func loadHeads(ctx context.Context, tx pgx.Tx, cid uuid.UUID, activeOnly bool) ([]HeadView, error) {
	rows, err := tx.Query(ctx, `SELECT `+headCols+` FROM salary_heads WHERE company_id=$1 AND ($2 OR is_active) ORDER BY display_order, code`, cid, !activeOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HeadView{}
	for rows.Next() {
		h, err := scanHead(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *Service) ListHeads(ctx context.Context, p middleware.Principal) (out []HeadView, err error) {
	err = s.tx(ctx, p, "salary head", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		out, err = loadHeads(ctx, tx, cid, false)
		return err
	})
	return
}

func toDef(h HeadView) engine.HeadDef {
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
		return httpx.Validation(bad)
	}
	if in.Formula != nil {
		heads := []engine.HeadDef{}
		fixed := map[string]engine.Paise{}
		for _, o := range others {
			if o.Code == in.Code || !o.IsActive || o.CalcType == "STATUTORY" {
				continue
			}
			heads = append(heads, toDef(o))
			fixed[o.Code] = engine.Rupees(10000)
		}
		heads = append(heads, engine.HeadDef{Code: in.Code, Type: engine.HeadType(in.HeadType), Calc: engine.CalcType(calc), Formula: *in.Formula})
		if _, err := engine.ResolveStructure(heads, fixed); err != nil {
			return httpx.Validation(map[string]string{"formula_expression": err.Error()})
		}
	}
	return nil
}

func (s *Service) CreateHead(ctx context.Context, p middleware.Principal, in HeadInput) (out HeadView, err error) {
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	if !headCodeRe.MatchString(in.Code) {
		return out, httpx.Validation(map[string]string{"code": "1-20 characters: capital letters, digits and underscore, starting with a letter"})
	}
	if in.CalcType == "STATUTORY" {
		return out, httpx.Validation(map[string]string{"calculation_type": "statutory heads are managed by the system"})
	}
	err = s.tx(ctx, p, "salary head", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		others, err := loadHeads(ctx, tx, cid, false)
		if err != nil {
			return err
		}
		if err := validateHead(&in, others); err != nil {
			return err
		}
		out, err = scanHead(tx.QueryRow(ctx, `INSERT INTO salary_heads (company_id, code, name, head_type, calculation_type, formula_expression, is_taxable, is_pf_wage, is_esi_wage, is_pt_wage, rounding_mode, display_order, is_active)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING `+headCols,
			cid, in.Code, in.Name, in.HeadType, in.CalcType, in.Formula, bv(in.IsTaxable, true), bv(in.IsPFWage, false), bv(in.IsESIWage, false), bv(in.IsPTWage, true), in.Rounding, iv(in.DisplayOrder, 100), bv(in.IsActive, true)))
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "SALARY_HEAD_CREATED", "salary_heads", out.ID.String(), nil, out, "")
	})
	return
}

func (s *Service) UpdateHead(ctx context.Context, p middleware.Principal, id uuid.UUID, in HeadInput) (out HeadView, err error) {
	err = s.tx(ctx, p, "salary head", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		prev, err := scanHead(tx.QueryRow(ctx, `SELECT `+headCols+` FROM salary_heads WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, cid))
		if err != nil {
			return err
		}
		if prev.IsSystem {
			// system heads: only name, display order, active flag and rounding are editable
			in.HeadType, in.CalcType, in.Formula = prev.HeadType, prev.CalcType, prev.Formula
		}
		in.Code = prev.Code
		if err := assertNoOpenRun(ctx, tx, cid); err != nil {
			return err
		}
		if !prev.IsSystem {
			if in.CalcType == "STATUTORY" {
				return httpx.Validation(map[string]string{"calculation_type": "statutory heads are managed by the system"})
			}
			others, err := loadHeads(ctx, tx, cid, false)
			if err != nil {
				return err
			}
			if err := validateHead(&in, others); err != nil {
				return err
			}
		}
		out, err = scanHead(tx.QueryRow(ctx, `UPDATE salary_heads SET name=$3, head_type=$4, calculation_type=$5, formula_expression=$6, is_taxable=$7, is_pf_wage=$8, is_esi_wage=$9, is_pt_wage=$10,
			rounding_mode=$11, display_order=$12, is_active=$13 WHERE id=$1 AND company_id=$2 RETURNING `+headCols,
			id, cid, in.Name, in.HeadType, in.CalcType, in.Formula, bv(in.IsTaxable, prev.IsTaxable), bv(in.IsPFWage, prev.IsPFWage), bv(in.IsESIWage, prev.IsESIWage), bv(in.IsPTWage, prev.IsPTWage),
			in.Rounding, iv(in.DisplayOrder, prev.DisplayOrder), bv(in.IsActive, prev.IsActive)))
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "SALARY_HEAD_UPDATED", "salary_heads", id.String(), prev, out, "")
	})
	return
}

// DeleteHead removes an unused head, or deactivates one that salary structures still use.
func (s *Service) DeleteHead(ctx context.Context, p middleware.Principal, id uuid.UUID) (deactivated bool, err error) {
	err = s.tx(ctx, p, "salary head", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		prev, err := scanHead(tx.QueryRow(ctx, `SELECT `+headCols+` FROM salary_heads WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, cid))
		if err != nil {
			return err
		}
		if prev.IsSystem {
			return httpx.Conflict("system heads cannot be deleted; deactivate them instead")
		}
		var used int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM employee_salary_components WHERE salary_head_id=$1`, id).Scan(&used); err != nil {
			return err
		}
		refs, err := referencedBy(ctx, tx, cid, prev.Code)
		if err != nil {
			return err
		}
		if len(refs) > 0 {
			return httpx.Conflict("head " + prev.Code + " is referenced by the formula of " + strings.Join(refs, ", "))
		}
		if used > 0 {
			deactivated = true
			if _, err := tx.Exec(ctx, `UPDATE salary_heads SET is_active=false WHERE id=$1`, id); err != nil {
				return err
			}
			return auditLog(ctx, q, cid, "SALARY_HEAD_DEACTIVATED", "salary_heads", id.String(), prev, map[string]any{"is_active": false}, "")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM salary_heads WHERE id=$1`, id); err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "SALARY_HEAD_DELETED", "salary_heads", id.String(), prev, nil, "")
	})
	return
}

func referencedBy(ctx context.Context, tx pgx.Tx, cid uuid.UUID, code string) ([]string, error) {
	heads, err := loadHeads(ctx, tx, cid, true)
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

type FormulaCheck struct {
	Expression string           `json:"expression" binding:"required,max=500"`
	Sample     map[string]int64 `json:"sample"` // head code -> paise; defaults to ₹10,000 per head
}

type FormulaResult struct {
	Valid        bool     `json:"valid"`
	Error        string   `json:"error,omitempty"`
	References   []string `json:"references"`
	UnknownHeads []string `json:"unknown_heads"`
	ResultPaise  *int64   `json:"result_paise,omitempty"`
}

func (s *Service) ValidateFormula(ctx context.Context, p middleware.Principal, in FormulaCheck) (res FormulaResult, err error) {
	res.References, res.UnknownHeads = []string{}, []string{}
	f, perr := engine.ParseFormula(in.Expression)
	if perr != nil {
		res.Error = perr.Error()
		return res, nil
	}
	err = s.tx(ctx, p, "salary head", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		heads, err := loadHeads(ctx, tx, cid, true)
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

func bv(p *bool, d bool) bool {
	if p != nil {
		return *p
	}
	return d
}

func iv(p *int, d int) int {
	if p != nil {
		return *p
	}
	return d
}

// ---------------------------------------------------------------------------
// Statutory configs
// ---------------------------------------------------------------------------

type StatView struct {
	ID            uuid.UUID       `json:"id"`
	ConfigType    string          `json:"config_type"`
	StateCode     string          `json:"state_code"`
	AreaCode      string          `json:"area_code"`
	EffectiveFrom string          `json:"effective_from"`
	EffectiveTo   *string         `json:"effective_to"`
	Rules         json.RawMessage `json:"rules_json"`
}

type StatInput struct {
	ConfigType    string          `json:"config_type" binding:"omitempty,oneof=EPF ESIC PT LWF BONUS"`
	StateCode     string          `json:"state_code" binding:"omitempty,max=3"`
	AreaCode      string          `json:"area_code" binding:"max=20"`
	EffectiveFrom string          `json:"effective_from"`
	EffectiveTo   *string         `json:"effective_to"`
	Rules         json.RawMessage `json:"rules_json" binding:"required"`
}

const statCols = `id, config_type, state_code, area_code, to_char(effective_from,'YYYY-MM-DD'), to_char(effective_to,'YYYY-MM-DD'), rules_json`

func scanStat(r pgx.Row) (StatView, error) {
	var v StatView
	err := r.Scan(&v.ID, &v.ConfigType, &v.StateCode, &v.AreaCode, &v.EffectiveFrom, &v.EffectiveTo, &v.Rules)
	return v, err
}

var stateRe = regexp.MustCompile(`^(ALL|[0-9]{2})$`)

func parseDate(field, v string) (time.Time, error) {
	t, err := time.Parse("2006-01-02", v)
	if err != nil {
		return t, httpx.Validation(map[string]string{field: "use the format YYYY-MM-DD"})
	}
	return t, nil
}

func (s *Service) ListStatutory(ctx context.Context, p middleware.Principal, typ, state string) (out []StatView, err error) {
	err = s.tx(ctx, p, "statutory configuration", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		rows, err := tx.Query(ctx, `SELECT `+statCols+` FROM statutory_configs WHERE company_id=$1 AND ($2='' OR config_type=$2) AND ($3='' OR state_code=$3)
			ORDER BY config_type, state_code, area_code, effective_from DESC`, cid, typ, state)
		if err != nil {
			return err
		}
		defer rows.Close()
		out = []StatView{}
		for rows.Next() {
			v, err := scanStat(rows)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

func (s *Service) CreateStatutory(ctx context.Context, p middleware.Principal, in StatInput) (out StatView, err error) {
	if in.ConfigType == "" {
		return out, httpx.Validation(map[string]string{"config_type": "required"})
	}
	if in.StateCode == "" {
		in.StateCode = "ALL"
	}
	if !stateRe.MatchString(in.StateCode) {
		return out, httpx.Validation(map[string]string{"state_code": "use ALL or a 2-digit GST state code"})
	}
	from, err := parseDate("effective_from", in.EffectiveFrom)
	if err != nil {
		return out, err
	}
	if err = validateRules(in.ConfigType, in.Rules); err != nil {
		return out, err
	}
	err = s.tx(ctx, p, "statutory configuration", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		if err := assertNoOpenRun(ctx, tx, cid); err != nil {
			return err
		}
		// the new version supersedes whatever was open before it
		if _, err := tx.Exec(ctx, `UPDATE statutory_configs SET effective_to = $5::date - 1 WHERE company_id=$1 AND config_type=$2 AND state_code=$3 AND area_code=$4
			AND effective_to IS NULL AND effective_from < $5`, cid, in.ConfigType, in.StateCode, in.AreaCode, from); err != nil {
			return err
		}
		var err error
		out, err = scanStat(tx.QueryRow(ctx, `INSERT INTO statutory_configs (company_id, config_type, state_code, area_code, effective_from, effective_to, rules_json)
			VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING `+statCols, cid, in.ConfigType, in.StateCode, in.AreaCode, from, in.EffectiveTo, []byte(in.Rules)))
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "STATUTORY_CONFIG_CREATED", "statutory_configs", out.ID.String(), nil, out, "")
	})
	return
}

func (s *Service) UpdateStatutory(ctx context.Context, p middleware.Principal, id uuid.UUID, in StatInput) (out StatView, err error) {
	err = s.tx(ctx, p, "statutory configuration", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		prev, err := scanStat(tx.QueryRow(ctx, `SELECT `+statCols+` FROM statutory_configs WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, cid))
		if err != nil {
			return err
		}
		if err := validateRules(prev.ConfigType, in.Rules); err != nil {
			return err
		}
		if err := assertNoOpenRun(ctx, tx, cid); err != nil {
			return err
		}
		out, err = scanStat(tx.QueryRow(ctx, `UPDATE statutory_configs SET rules_json=$3, effective_to=$4 WHERE id=$1 AND company_id=$2 RETURNING `+statCols, id, cid, []byte(in.Rules), in.EffectiveTo))
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "STATUTORY_CONFIG_UPDATED", "statutory_configs", id.String(), prev, out, "")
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
	fail := func(m string) error { return httpx.Validation(map[string]string{"rules_json": m}) }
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

type SlabView struct {
	ID            uuid.UUID `json:"id"`
	FinancialYear string    `json:"financial_year"`
	Regime        string    `json:"regime"`
	FromPaise     int64     `json:"from_paise"`
	ToPaise       *int64    `json:"to_paise"`
	RateBP        int       `json:"rate_bp"`
}
type SlabInput struct {
	FinancialYear string `json:"financial_year"`
	Regime        string `json:"regime" binding:"omitempty,oneof=NEW OLD"`
	FromPaise     int64  `json:"from_paise" binding:"min=0,max=10000000000"`
	ToPaise       *int64 `json:"to_paise"`
	RateBP        int    `json:"rate_bp" binding:"min=0,max=10000"`
}
type ParamsView struct {
	FinancialYear     string `json:"financial_year"`
	Regime            string `json:"regime"`
	StdDeductionPaise int64  `json:"std_deduction_paise"`
	RebateLimitPaise  int64  `json:"rebate_limit_paise"`
	RebateMaxPaise    int64  `json:"rebate_max_paise"`
	MarginalRelief    bool   `json:"marginal_relief"`
	CessBP            int    `json:"cess_bp"`
}
type TaxView struct {
	Params []ParamsView `json:"params"`
	Slabs  []SlabView   `json:"slabs"`
}

var fyRe = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}$`)

func (s *Service) ListTax(ctx context.Context, p middleware.Principal, fy string) (out TaxView, err error) {
	if fy == "" {
		fy = defaultFY
	}
	err = s.tx(ctx, p, "tax slab", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		out = TaxView{Params: []ParamsView{}, Slabs: []SlabView{}}
		pr, err := tx.Query(ctx, `SELECT financial_year, regime, std_deduction_paise, rebate_limit_paise, rebate_max_paise, marginal_relief, cess_bp FROM tax_regime_params WHERE company_id=$1 AND financial_year=$2 ORDER BY regime`, cid, fy)
		if err != nil {
			return err
		}
		for pr.Next() {
			var v ParamsView
			if err := pr.Scan(&v.FinancialYear, &v.Regime, &v.StdDeductionPaise, &v.RebateLimitPaise, &v.RebateMaxPaise, &v.MarginalRelief, &v.CessBP); err != nil {
				pr.Close()
				return err
			}
			out.Params = append(out.Params, v)
		}
		pr.Close()
		sr, err := tx.Query(ctx, `SELECT id, financial_year, regime, from_paise, to_paise, rate_bp FROM tax_slabs WHERE company_id=$1 AND financial_year=$2 ORDER BY regime, from_paise`, cid, fy)
		if err != nil {
			return err
		}
		defer sr.Close()
		for sr.Next() {
			var v SlabView
			if err := sr.Scan(&v.ID, &v.FinancialYear, &v.Regime, &v.FromPaise, &v.ToPaise, &v.RateBP); err != nil {
				return err
			}
			out.Slabs = append(out.Slabs, v)
		}
		return sr.Err()
	})
	return
}

// checkSlabs verifies a regime's slabs are contiguous from zero with one open-ended top slab.
func checkSlabs(ctx context.Context, tx pgx.Tx, cid uuid.UUID, fy, regime string) error {
	rows, err := tx.Query(ctx, `SELECT from_paise, to_paise FROM tax_slabs WHERE company_id=$1 AND financial_year=$2 AND regime=$3 ORDER BY from_paise`, cid, fy, regime)
	if err != nil {
		return err
	}
	defer rows.Close()
	var next int64
	open := false
	n := 0
	for rows.Next() {
		var from int64
		var to *int64
		if err := rows.Scan(&from, &to); err != nil {
			return err
		}
		n++
		if open || from != next {
			return httpx.Validation(map[string]string{"from_paise": fmt.Sprintf("slabs must be contiguous: expected a slab starting at ₹%d", next/100)})
		}
		if to == nil {
			open = true
		} else {
			next = *to
		}
	}
	if n > 0 && !open {
		return httpx.Validation(map[string]string{"to_paise": "the top slab must be open-ended"})
	}
	return rows.Err()
}

func (s *Service) CreateSlab(ctx context.Context, p middleware.Principal, in SlabInput) (out SlabView, err error) {
	if in.FinancialYear == "" {
		in.FinancialYear = defaultFY
	}
	if !fyRe.MatchString(in.FinancialYear) || in.Regime == "" {
		return out, httpx.Validation(map[string]string{"financial_year": "use e.g. 2026-27", "regime": "NEW or OLD"})
	}
	err = s.tx(ctx, p, "tax slab", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		if err := assertNoOpenRun(ctx, tx, cid); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `INSERT INTO tax_slabs (company_id, financial_year, regime, from_paise, to_paise, rate_bp) VALUES ($1,$2,$3,$4,$5,$6)
			RETURNING id, financial_year, regime, from_paise, to_paise, rate_bp`, cid, in.FinancialYear, in.Regime, in.FromPaise, in.ToPaise, in.RateBP).
			Scan(&out.ID, &out.FinancialYear, &out.Regime, &out.FromPaise, &out.ToPaise, &out.RateBP)
		if err != nil {
			return err
		}
		if err := checkSlabs(ctx, tx, cid, out.FinancialYear, out.Regime); err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "TAX_SLAB_CREATED", "tax_slabs", out.ID.String(), nil, out, "")
	})
	return
}

func (s *Service) UpdateSlab(ctx context.Context, p middleware.Principal, id uuid.UUID, in SlabInput) (out SlabView, err error) {
	err = s.tx(ctx, p, "tax slab", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		var prev SlabView
		if err := tx.QueryRow(ctx, `SELECT id, financial_year, regime, from_paise, to_paise, rate_bp FROM tax_slabs WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, cid).
			Scan(&prev.ID, &prev.FinancialYear, &prev.Regime, &prev.FromPaise, &prev.ToPaise, &prev.RateBP); err != nil {
			return err
		}
		if err := assertNoOpenRun(ctx, tx, cid); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `UPDATE tax_slabs SET from_paise=$3, to_paise=$4, rate_bp=$5 WHERE id=$1 AND company_id=$2
			RETURNING id, financial_year, regime, from_paise, to_paise, rate_bp`, id, cid, in.FromPaise, in.ToPaise, in.RateBP).
			Scan(&out.ID, &out.FinancialYear, &out.Regime, &out.FromPaise, &out.ToPaise, &out.RateBP); err != nil {
			return err
		}
		if err := checkSlabs(ctx, tx, cid, out.FinancialYear, out.Regime); err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "TAX_SLAB_UPDATED", "tax_slabs", id.String(), prev, out, "")
	})
	return
}

func (s *Service) PutParams(ctx context.Context, p middleware.Principal, in ParamsView) (out ParamsView, err error) {
	if in.FinancialYear == "" {
		in.FinancialYear = defaultFY
	}
	if !fyRe.MatchString(in.FinancialYear) || (in.Regime != "NEW" && in.Regime != "OLD") || in.CessBP < 0 || in.CessBP > 2000 {
		return out, httpx.Validation(map[string]string{"regime": "NEW or OLD with a valid financial year and cess"})
	}
	err = s.tx(ctx, p, "tax parameters", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		if err := assertNoOpenRun(ctx, tx, cid); err != nil {
			return err
		}
		var prev ParamsView
		perr := tx.QueryRow(ctx, `SELECT financial_year, regime, std_deduction_paise, rebate_limit_paise, rebate_max_paise, marginal_relief, cess_bp FROM tax_regime_params WHERE company_id=$1 AND financial_year=$2 AND regime=$3`, cid, in.FinancialYear, in.Regime).
			Scan(&prev.FinancialYear, &prev.Regime, &prev.StdDeductionPaise, &prev.RebateLimitPaise, &prev.RebateMaxPaise, &prev.MarginalRelief, &prev.CessBP)
		if err := tx.QueryRow(ctx, `INSERT INTO tax_regime_params (company_id, financial_year, regime, std_deduction_paise, rebate_limit_paise, rebate_max_paise, marginal_relief, cess_bp)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT (company_id, financial_year, regime) DO UPDATE SET std_deduction_paise=EXCLUDED.std_deduction_paise,
			rebate_limit_paise=EXCLUDED.rebate_limit_paise, rebate_max_paise=EXCLUDED.rebate_max_paise, marginal_relief=EXCLUDED.marginal_relief, cess_bp=EXCLUDED.cess_bp
			RETURNING financial_year, regime, std_deduction_paise, rebate_limit_paise, rebate_max_paise, marginal_relief, cess_bp`,
			cid, in.FinancialYear, in.Regime, in.StdDeductionPaise, in.RebateLimitPaise, in.RebateMaxPaise, in.MarginalRelief, in.CessBP).
			Scan(&out.FinancialYear, &out.Regime, &out.StdDeductionPaise, &out.RebateLimitPaise, &out.RebateMaxPaise, &out.MarginalRelief, &out.CessBP); err != nil {
			return err
		}
		var pv any
		if perr == nil {
			pv = prev
		}
		return auditLog(ctx, q, cid, "TAX_PARAMS_UPDATED", "tax_regime_params", out.FinancialYear+"/"+out.Regime, pv, out, "")
	})
	return
}

package payroll

import (
	"encoding/json"

	"github.com/google/uuid"
)

// DefaultFY is the financial year new companies are seeded with.
const DefaultFY = "2026-27"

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

// HeadWrite is a validated salary head ready to persist.
type HeadWrite struct {
	Code, Name, HeadType, CalcType string
	Formula                        *string
	Taxable, PFWage, ESIWage       bool
	PTWage                         bool
	Rounding                       *string
	DisplayOrder                   int
	Active                         bool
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

// SlabRange is the bounds of one stored slab, in ascending order, for continuity checks.
type SlabRange struct {
	From int64
	To   *int64
}

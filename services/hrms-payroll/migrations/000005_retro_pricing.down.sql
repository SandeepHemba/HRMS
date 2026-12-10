ALTER TABLE payroll_retro_adjustments
    DROP COLUMN IF EXISTS employer_cost_paise,
    DROP COLUMN IF EXISTS taxable_paise,
    DROP COLUMN IF EXISTS tds_paise;

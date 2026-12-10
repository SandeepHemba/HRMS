-- Retro adjustment pricing: the one-time TDS, the taxable amount a regular run would tax, and the employer cost.
ALTER TABLE payroll_retro_adjustments
    ADD COLUMN tds_paise           bigint,
    ADD COLUMN taxable_paise       bigint,
    ADD COLUMN employer_cost_paise bigint;

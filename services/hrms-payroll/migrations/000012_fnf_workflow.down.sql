DROP TRIGGER fnf_settled_lock ON fnf_settlements;
ALTER TABLE fnf_settlements DROP CONSTRAINT fnf_settlements_status_check, DROP CONSTRAINT fnf_settlements_encashment_basis_check,
    DROP CONSTRAINT fnf_settlements_paid_check;
UPDATE fnf_settlements SET status = CASE status WHEN 'LOCKED' THEN 'APPROVED' WHEN 'PAID' THEN 'SETTLED' WHEN 'PROCESSED' THEN 'DRAFT' ELSE status END,
    encashment_basis = CASE encashment_basis WHEN 'BASIC_30' THEN 'BASIC_26' ELSE encashment_basis END;
ALTER TABLE fnf_settlements DROP COLUMN processed_by, DROP COLUMN processed_at, DROP COLUMN salary_included, DROP COLUMN salary_month, DROP COLUMN salary_year,
    DROP COLUMN salary_paid_days, DROP COLUMN salary_gross_paise, DROP COLUMN salary_deductions_paise, DROP COLUMN notice_buyout_days, DROP COLUMN notice_buyout_paise,
    DROP COLUMN gratuity_override_paise, DROP COLUMN gratuity_override_reason, DROP COLUMN gratuity_exempt_paise, DROP COLUMN gratuity_taxable_paise,
    DROP COLUMN leave_days_override, DROP COLUMN held_salary_paise, DROP COLUMN retro_pay_paise, DROP COLUMN retro_recovery_paise, DROP COLUMN payment_mode,
    DROP COLUMN payment_reference, DROP COLUMN paid_on;
ALTER TABLE fnf_settlements RENAME COLUMN locked_by TO approved_by;
ALTER TABLE fnf_settlements RENAME COLUMN locked_at TO approved_at;
ALTER TABLE fnf_settlements RENAME COLUMN paid_by TO settled_by;
ALTER TABLE fnf_settlements RENAME COLUMN paid_at TO settled_at;
ALTER TABLE fnf_settlements
    ADD CONSTRAINT fnf_settlements_status_check CHECK (status IN ('DRAFT', 'APPROVED', 'SETTLED')),
    ADD CONSTRAINT fnf_settlements_encashment_basis_check CHECK (encashment_basis IN ('BASIC_26', 'GROSS_30')),
    ADD CONSTRAINT fnf_settlements_check1 CHECK ((status = 'SETTLED') = (settled_at IS NOT NULL));
CREATE OR REPLACE FUNCTION fnf_settled_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.status = 'SETTLED' THEN
        RAISE EXCEPTION 'a settled full-and-final record is immutable' USING ERRCODE = 'restrict_violation';
    END IF;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER fnf_settled_lock BEFORE UPDATE OR DELETE ON fnf_settlements FOR EACH ROW EXECUTE FUNCTION fnf_settled_immutable();
ALTER TABLE payroll_arrears DROP CONSTRAINT payroll_arrears_applied_chk, DROP COLUMN fnf_id;
-- money already paid through a settlement keeps its history, so the narrower rules apply to new rows only
ALTER TABLE payroll_arrears ADD CHECK ((status = 'APPLIED') <= (applied_run_id IS NOT NULL)) NOT VALID;
ALTER TABLE payroll_salary_holds DROP CONSTRAINT payroll_salary_holds_release_method_check;
ALTER TABLE payroll_salary_holds ADD CONSTRAINT payroll_salary_holds_release_method_check CHECK (release_method IN ('DIRECT', 'NEXT_RUN')) NOT VALID;
ALTER TABLE payroll_retro_adjustments DROP CONSTRAINT payroll_retro_adjustments_disbursement_check;
ALTER TABLE payroll_retro_adjustments ADD CONSTRAINT payroll_retro_adjustments_disbursement_check CHECK (disbursement IN ('NEXT_RUN', 'OFF_CYCLE')) NOT VALID;

-- Full-and-final workflow: DRAFT -> PROCESSED -> LOCKED -> PAID, the final month's salary, notice buyout,
-- held salaries and missed-salary adjustments, and the payment that closes the settlement.
DROP TRIGGER fnf_settled_lock ON fnf_settlements;
ALTER TABLE fnf_settlements DROP CONSTRAINT fnf_settlements_status_check;
ALTER TABLE fnf_settlements DROP CONSTRAINT fnf_settlements_encashment_basis_check;
DO $$
DECLARE c text;
BEGIN
    SELECT conname INTO c FROM pg_constraint WHERE conrelid = 'fnf_settlements'::regclass AND contype = 'c' AND pg_get_constraintdef(oid) LIKE '%settled_at%';
    IF c IS NOT NULL THEN EXECUTE format('ALTER TABLE fnf_settlements DROP CONSTRAINT %I', c); END IF;
END $$;
UPDATE fnf_settlements SET status = CASE status WHEN 'APPROVED' THEN 'LOCKED' WHEN 'SETTLED' THEN 'PAID' ELSE status END;

ALTER TABLE fnf_settlements RENAME COLUMN approved_by TO locked_by;
ALTER TABLE fnf_settlements RENAME COLUMN approved_at TO locked_at;
ALTER TABLE fnf_settlements RENAME COLUMN settled_by TO paid_by;
ALTER TABLE fnf_settlements RENAME COLUMN settled_at TO paid_at;
ALTER TABLE fnf_settlements
    ADD CONSTRAINT fnf_settlements_status_check CHECK (status IN ('DRAFT', 'PROCESSED', 'LOCKED', 'PAID')),
    ADD CONSTRAINT fnf_settlements_encashment_basis_check CHECK (encashment_basis IN ('BASIC_26', 'BASIC_30', 'GROSS_30')),
    ADD CONSTRAINT fnf_settlements_paid_check CHECK ((status = 'PAID') = (paid_at IS NOT NULL)),
    ADD COLUMN processed_by            uuid,
    ADD COLUMN processed_at            timestamptz,
    ADD COLUMN salary_included         boolean NOT NULL DEFAULT false, -- the final month is paid here, not by a payroll run
    ADD COLUMN salary_month            smallint,
    ADD COLUMN salary_year             smallint,
    ADD COLUMN salary_paid_days        numeric(5,1) NOT NULL DEFAULT 0,
    ADD COLUMN salary_gross_paise      bigint NOT NULL DEFAULT 0,
    ADD COLUMN salary_deductions_paise bigint NOT NULL DEFAULT 0,
    ADD COLUMN notice_buyout_days      integer NOT NULL DEFAULT 0 CHECK (notice_buyout_days BETWEEN 0 AND 365),
    ADD COLUMN notice_buyout_paise     bigint NOT NULL DEFAULT 0 CHECK (notice_buyout_paise >= 0),
    ADD COLUMN gratuity_override_paise bigint CHECK (gratuity_override_paise >= 0),
    ADD COLUMN gratuity_override_reason text NOT NULL DEFAULT '',
    ADD COLUMN gratuity_exempt_paise   bigint NOT NULL DEFAULT 0,
    ADD COLUMN gratuity_taxable_paise  bigint NOT NULL DEFAULT 0,
    ADD COLUMN leave_days_override     numeric(5,1) CHECK (leave_days_override >= 0),
    ADD COLUMN held_salary_paise       bigint NOT NULL DEFAULT 0 CHECK (held_salary_paise >= 0),
    ADD COLUMN retro_pay_paise         bigint NOT NULL DEFAULT 0 CHECK (retro_pay_paise >= 0),
    ADD COLUMN retro_recovery_paise    bigint NOT NULL DEFAULT 0 CHECK (retro_recovery_paise >= 0),
    ADD COLUMN payment_mode            text,
    ADD COLUMN payment_reference       text CHECK (payment_reference IS NULL OR length(payment_reference) <= 100),
    ADD COLUMN paid_on                 date;

CREATE OR REPLACE FUNCTION fnf_settled_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.status = 'PAID' THEN
        RAISE EXCEPTION 'a paid full-and-final record is immutable' USING ERRCODE = 'restrict_violation';
    END IF;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER fnf_settled_lock BEFORE UPDATE OR DELETE ON fnf_settlements FOR EACH ROW EXECUTE FUNCTION fnf_settled_immutable();

-- money the settlement pays is marked as paid where it came from
ALTER TABLE payroll_salary_holds DROP CONSTRAINT payroll_salary_holds_release_method_check;
ALTER TABLE payroll_salary_holds ADD CONSTRAINT payroll_salary_holds_release_method_check CHECK (release_method IN ('DIRECT', 'NEXT_RUN', 'FNF'));
ALTER TABLE payroll_retro_adjustments DROP CONSTRAINT payroll_retro_adjustments_disbursement_check;
ALTER TABLE payroll_retro_adjustments ADD CONSTRAINT payroll_retro_adjustments_disbursement_check CHECK (disbursement IN ('NEXT_RUN', 'OFF_CYCLE', 'FNF'));
ALTER TABLE payroll_arrears ADD COLUMN fnf_id uuid;
DO $$
DECLARE c text;
BEGIN
    SELECT conname INTO c FROM pg_constraint WHERE conrelid = 'payroll_arrears'::regclass AND contype = 'c' AND pg_get_constraintdef(oid) LIKE '%applied_run_id IS NOT NULL%';
    IF c IS NOT NULL THEN EXECUTE format('ALTER TABLE payroll_arrears DROP CONSTRAINT %I', c); END IF;
END $$;
ALTER TABLE payroll_arrears ADD CONSTRAINT payroll_arrears_applied_chk CHECK (status <> 'APPLIED' OR applied_run_id IS NOT NULL OR fnf_id IS NOT NULL);

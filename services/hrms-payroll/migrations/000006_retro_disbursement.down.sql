DROP TRIGGER IF EXISTS payroll_retro_paid_guard ON payroll_retro_adjustments;
DROP FUNCTION IF EXISTS payroll_retro_paid_guard();
ALTER TABLE payroll_retro_adjustments DROP CONSTRAINT IF EXISTS payroll_retro_applied_chk;
DROP INDEX IF EXISTS payroll_payment_offcycle_uq;
DROP INDEX IF EXISTS payroll_payment_regular_uq;
ALTER TABLE payroll_retro_adjustments DROP CONSTRAINT IF EXISTS payroll_retro_payment_fk;
ALTER TABLE payroll_payment_records DROP CONSTRAINT IF EXISTS payroll_payment_records_company_id_key;
ALTER TABLE payroll_retro_adjustments
    DROP COLUMN IF EXISTS payment_record_id, DROP COLUMN IF EXISTS paid_by, DROP COLUMN IF EXISTS paid_at,
    DROP COLUMN IF EXISTS queued_at, DROP COLUMN IF EXISTS queued_by;

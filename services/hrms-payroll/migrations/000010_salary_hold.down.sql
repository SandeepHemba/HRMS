DROP TABLE IF EXISTS payroll_salary_holds;
ALTER TABLE payroll_items DROP COLUMN IF EXISTS payout_status, DROP COLUMN IF EXISTS hold_reason;

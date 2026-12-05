-- identity 000002_company_settings.down.sql
ALTER TABLE companies DROP CONSTRAINT IF EXISTS companies_reminder_before_absent,
    DROP CONSTRAINT IF EXISTS companies_absent_hours_range,
    DROP COLUMN IF EXISTS checkout_reminder_hours,
    DROP COLUMN IF EXISTS auto_absent_hours;

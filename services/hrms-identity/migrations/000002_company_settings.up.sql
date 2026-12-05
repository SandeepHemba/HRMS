-- identity 000002_company_settings.up.sql
-- Tenant-level attendance policy (D11/D12), kept on the company profile so every
-- service can read it while only identity owns the table.
ALTER TABLE companies
    ADD COLUMN auto_absent_hours      integer NOT NULL DEFAULT 24,
    ADD COLUMN checkout_reminder_hours integer NOT NULL DEFAULT 22,
    ADD CONSTRAINT companies_absent_hours_range CHECK (auto_absent_hours BETWEEN 4 AND 72),
    ADD CONSTRAINT companies_reminder_before_absent CHECK (checkout_reminder_hours >= 1 AND checkout_reminder_hours < auto_absent_hours);


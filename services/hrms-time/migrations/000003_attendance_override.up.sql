-- 3-tier attendance fallback, step 1: provenance + verification on the daily roll-up and an
-- append-only history of every manual entry / override. Purely additive: existing rows become
-- EMPLOYEE_PUNCH and every existing code path keeps working unchanged.

-- A scheduled weekly off, recorded explicitly by a supervisor/admin/client file.
-- (Not used elsewhere in this migration: a new enum value cannot be used in its own transaction.)
ALTER TYPE att_day_status ADD VALUE IF NOT EXISTS 'WEEK_OFF';

CREATE TYPE att_source AS ENUM ('EMPLOYEE_PUNCH', 'SUPERVISOR_ENTRY', 'CLIENT_IMPORT', 'ADMIN_OVERRIDE');

ALTER TABLE att_daily
    ADD COLUMN source            att_source  NOT NULL DEFAULT 'EMPLOYEE_PUNCH',
    ADD COLUMN verified_by       uuid,                                   -- users.id
    ADD COLUMN verified_at       timestamptz,
    ADD COLUMN verification_note text CHECK (verification_note IS NULL OR length(verification_note) <= 500),
    ADD COLUMN client_reference  text CHECK (client_reference IS NULL OR length(client_reference) <= 200),
    -- a manual or imported day must say who verified it and when
    ADD CONSTRAINT att_daily_manual_verified_ck CHECK (source = 'EMPLOYEE_PUNCH' OR (verified_by IS NOT NULL AND verified_at IS NOT NULL));
CREATE INDEX att_daily_manual_idx ON att_daily (company_id, business_date) WHERE source <> 'EMPLOYEE_PUNCH';

-- Append-only audit trail: one row per manual add / update / verify / override of a day.
CREATE TABLE att_daily_history (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id       uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id      uuid NOT NULL,
    business_date    date NOT NULL,
    action           text NOT NULL CHECK (action IN ('ADD', 'UPDATE', 'VERIFY', 'OVERRIDE', 'IMPORT')),
    old_status       att_day_status,                                      -- NULL when the day had no row
    new_status       att_day_status NOT NULL,
    old_source       att_source,
    new_source       att_source NOT NULL,
    old_first_in     timestamptz,
    old_last_out     timestamptz,
    new_first_in     timestamptz,
    new_last_out     timestamptz,
    reason           text NOT NULL CHECK (length(reason) BETWEEN 3 AND 500),
    client_reference text CHECK (client_reference IS NULL OR length(client_reference) <= 200),
    actor_id         uuid NOT NULL,                                       -- users.id
    created_at       timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id)
);
CREATE INDEX att_daily_history_emp_idx ON att_daily_history (company_id, employee_id, business_date, created_at DESC);

CREATE FUNCTION att_daily_history_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'att_daily_history is append-only' USING ERRCODE = 'integrity_constraint_violation';
END $$;
CREATE TRIGGER att_daily_history_no_change BEFORE UPDATE OR DELETE ON att_daily_history
    FOR EACH ROW EXECUTE FUNCTION att_daily_history_immutable();
CREATE TRIGGER att_daily_history_no_truncate BEFORE TRUNCATE ON att_daily_history
    FOR EACH STATEMENT EXECUTE FUNCTION att_daily_history_immutable();

ALTER TABLE att_daily_history ENABLE ROW LEVEL SECURITY;
ALTER TABLE att_daily_history FORCE ROW LEVEL SECURITY;
CREATE POLICY att_daily_history_tenant ON att_daily_history
    USING (app_is_platform() OR company_id = app_company_id())
    WITH CHECK (app_is_platform() OR company_id = app_company_id());
GRANT SELECT, INSERT ON att_daily_history TO hrms_app;

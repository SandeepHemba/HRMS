-- 000004_leave.up.sql
-- Leave types, holiday calendar, applications with half-day slots, append-only
-- balance ledger, and the attendance LEAVE status.

CREATE TYPE leave_accrual AS ENUM ('YEARLY', 'MONTHLY', 'NONE');
CREATE TYPE leave_status  AS ENUM ('PENDING', 'APPROVED', 'REJECTED', 'CANCELLED');
CREATE TYPE leave_half    AS ENUM ('NONE', 'FIRST', 'SECOND');
CREATE TYPE leave_txn     AS ENUM ('ACCRUAL', 'CARRY_IN', 'LAPSE', 'DEBIT', 'CREDIT', 'ADJUST');
CREATE TYPE holiday_kind  AS ENUM ('PUBLIC', 'OPTIONAL');

ALTER TYPE att_day_status ADD VALUE IF NOT EXISTS 'LEAVE';

CREATE TABLE leave_types (
    id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id           uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    code                 text NOT NULL CHECK (code ~ '^[A-Z0-9_-]{1,10}$'),
    name                 text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    paid                 boolean NOT NULL DEFAULT true,
    tracked              boolean NOT NULL DEFAULT true,       -- false = unlimited (e.g. leave without pay)
    accrual              leave_accrual NOT NULL DEFAULT 'YEARLY',
    annual_days          numeric(5,1) NOT NULL DEFAULT 0 CHECK (annual_days >= 0 AND annual_days <= 366),
    carry_forward_max    numeric(5,1) NOT NULL DEFAULT 0 CHECK (carry_forward_max >= 0),
    half_day_allowed     boolean NOT NULL DEFAULT true,
    gender               gender,                              -- NULL = everyone
    max_consecutive_days integer CHECK (max_consecutive_days IS NULL OR max_consecutive_days > 0),
    count_weekly_offs    boolean NOT NULL DEFAULT false,      -- sandwich rule: weekly offs inside the range count as leave
    active               boolean NOT NULL DEFAULT true,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    UNIQUE (company_id, code),
    CHECK (accrual = 'NONE' OR (tracked AND annual_days > 0))
);

CREATE TABLE holidays (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id   uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    holiday_date date NOT NULL,
    name         text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    kind         holiday_kind NOT NULL DEFAULT 'PUBLIC',
    location_id  uuid,                                        -- NULL = every location
    created_at   timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, location_id) REFERENCES locations (company_id, id)
);
CREATE UNIQUE INDEX holidays_uq ON holidays (company_id, holiday_date, COALESCE(location_id, '00000000-0000-0000-0000-000000000000'::uuid));
CREATE INDEX holidays_company_date_idx ON holidays (company_id, holiday_date);

CREATE TABLE leave_applications (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id    uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id   uuid NOT NULL,
    leave_type_id uuid NOT NULL,
    from_date     date NOT NULL,
    to_date       date NOT NULL,
    half_day      leave_half NOT NULL DEFAULT 'NONE',
    days          numeric(5,1) NOT NULL CHECK (days > 0),
    reason        text NOT NULL CHECK (length(reason) BETWEEN 3 AND 500),
    status        leave_status NOT NULL DEFAULT 'PENDING',
    decided_by    uuid,                                       -- users.id (also the canceller)
    decided_at    timestamptz,
    remarks       text,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, employee_id)   REFERENCES employees   (company_id, id),
    FOREIGN KEY (company_id, leave_type_id) REFERENCES leave_types (company_id, id),
    UNIQUE (company_id, id),
    CHECK (from_date <= to_date),
    CHECK (half_day = 'NONE' OR from_date = to_date),
    CHECK (extract(year FROM from_date) = extract(year FROM to_date))
);
CREATE INDEX leave_apps_emp_idx    ON leave_applications (employee_id, from_date DESC);
CREATE INDEX leave_apps_status_idx ON leave_applications (company_id, status, created_at DESC);

-- One row per half-day slot (1 = first half, 2 = second half). A full day is two rows.
-- The partial unique index makes overlapping leave impossible, even under concurrency.
CREATE TABLE leave_days (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id     uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    application_id uuid NOT NULL,
    employee_id    uuid NOT NULL,
    day            date NOT NULL,
    slot           smallint NOT NULL CHECK (slot IN (1, 2)),
    active         boolean NOT NULL DEFAULT true,
    FOREIGN KEY (company_id, application_id) REFERENCES leave_applications (company_id, id),
    FOREIGN KEY (company_id, employee_id)    REFERENCES employees (company_id, id)
);
CREATE UNIQUE INDEX leave_days_slot_uq ON leave_days (employee_id, day, slot) WHERE active;
CREATE INDEX leave_days_app_idx ON leave_days (application_id);
CREATE INDEX leave_days_company_day_idx ON leave_days (company_id, day) WHERE active;

-- Append-only ledger: balance = SUM(qty). Grants are idempotent through the partial unique index.
CREATE TABLE leave_ledger (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id     uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id    uuid NOT NULL,
    leave_type_id  uuid NOT NULL,
    year           integer NOT NULL CHECK (year BETWEEN 2000 AND 2200),
    txn            leave_txn NOT NULL,
    period         smallint NOT NULL DEFAULT 0 CHECK (period BETWEEN 0 AND 12),  -- month for monthly accrual
    qty            numeric(6,2) NOT NULL CHECK (qty <> 0),
    application_id uuid,
    note           text,
    created_by     uuid,
    created_at     timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, employee_id)   REFERENCES employees   (company_id, id),
    FOREIGN KEY (company_id, leave_type_id) REFERENCES leave_types (company_id, id)
);
CREATE UNIQUE INDEX leave_ledger_grant_uq ON leave_ledger (employee_id, leave_type_id, year, txn, period)
    WHERE txn IN ('ACCRUAL', 'CARRY_IN', 'LAPSE');
CREATE INDEX leave_ledger_bal_idx ON leave_ledger (employee_id, leave_type_id, year);

CREATE FUNCTION leave_ledger_immutable() RETURNS trigger LANGUAGE plpgsql AS
$$ BEGIN RAISE EXCEPTION 'leave_ledger is append-only (% not permitted)', TG_OP USING ERRCODE = 'insufficient_privilege'; END $$;
CREATE TRIGGER leave_ledger_no_update_delete BEFORE UPDATE OR DELETE ON leave_ledger
    FOR EACH ROW EXECUTE FUNCTION leave_ledger_immutable();
CREATE TRIGGER leave_ledger_no_truncate BEFORE TRUNCATE ON leave_ledger
    FOR EACH STATEMENT EXECUTE FUNCTION leave_ledger_immutable();

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['leave_types','holidays','leave_applications','leave_days','leave_ledger'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY %I ON %I USING (app_is_platform() OR company_id = app_company_id()) WITH CHECK (app_is_platform() OR company_id = app_company_id())', t || '_tenant', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['leave_types','leave_applications','leave_days'] LOOP
        EXECUTE format('GRANT SELECT, INSERT, UPDATE ON %I TO hrms_app', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['leave_types','leave_applications'] LOOP
        EXECUTE format('CREATE TRIGGER %I BEFORE UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION touch_updated_at()', t || '_touch', t);
    END LOOP;
END
$$;
GRANT SELECT, INSERT, DELETE ON holidays TO hrms_app;
GRANT SELECT, INSERT ON leave_ledger TO hrms_app;                 -- no UPDATE/DELETE/TRUNCATE
GRANT DELETE ON att_daily TO hrms_app;                            -- cancelled leave removes its LEAVE rows

-- Defaults every company starts with (admins can edit or deactivate them).
CREATE FUNCTION seed_default_leave_types(p_company uuid) RETURNS void LANGUAGE sql AS
$$
    INSERT INTO leave_types (company_id, code, name, paid, tracked, accrual, annual_days, carry_forward_max, count_weekly_offs) VALUES
        (p_company, 'CL',  'Casual Leave',        true,  true,  'YEARLY',  12, 0,  false),
        (p_company, 'SL',  'Sick Leave',          true,  true,  'YEARLY',  12, 0,  false),
        (p_company, 'EL',  'Earned Leave',        true,  true,  'MONTHLY', 15, 30, false),
        (p_company, 'LWP', 'Leave Without Pay',   false, false, 'NONE',     0, 0,  false)
    ON CONFLICT (company_id, code) DO NOTHING;
$$;
GRANT EXECUTE ON FUNCTION seed_default_leave_types(uuid) TO hrms_app;
SELECT seed_default_leave_types(id) FROM companies WHERE status = 'ACTIVE';

INSERT INTO permissions (code, description) VALUES
    ('leave.read',      'Read leave types, holidays and own balances'),
    ('leave.apply',     'Apply for and cancel own leave'),
    ('leave.approve',   'Approve or reject leave of direct reports (admin: anyone)'),
    ('leave.team.read', 'Read leave and balances of direct reports'),
    ('leave.read_all',  'Read leave and balances of the whole company'),
    ('leave.manage',    'Manage leave types and holidays; adjust balances');
INSERT INTO role_permissions (role, permission_code) VALUES
    ('COMPANY_ADMIN', 'leave.read'), ('COMPANY_ADMIN', 'leave.approve'), ('COMPANY_ADMIN', 'leave.read_all'), ('COMPANY_ADMIN', 'leave.manage'),
    ('SUPERVISOR', 'leave.read'), ('SUPERVISOR', 'leave.apply'), ('SUPERVISOR', 'leave.approve'), ('SUPERVISOR', 'leave.team.read'),
    ('EMPLOYEE', 'leave.read'), ('EMPLOYEE', 'leave.apply');

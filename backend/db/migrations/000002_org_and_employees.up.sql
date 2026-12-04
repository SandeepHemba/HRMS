-- 000002_org_and_employees.up.sql
-- Org masters (departments, designations, locations, shifts), employee master,
-- company-scoped employee-ID sequences, attendance policy columns and permissions.

CREATE TYPE employee_status AS ENUM ('ACTIVE', 'ON_NOTICE', 'SUSPENDED', 'EXITED');
CREATE TYPE gender          AS ENUM ('MALE', 'FEMALE', 'OTHER');

-- Company-level attendance policy (D11/D12): auto-absent window and reminder offset.
ALTER TABLE companies
    ADD COLUMN auto_absent_hours      integer NOT NULL DEFAULT 24,
    ADD COLUMN checkout_reminder_hours integer NOT NULL DEFAULT 22,
    ADD CONSTRAINT companies_absent_hours_range CHECK (auto_absent_hours BETWEEN 4 AND 72),
    ADD CONSTRAINT companies_reminder_before_absent CHECK (checkout_reminder_hours >= 1 AND checkout_reminder_hours < auto_absent_hours);

-- ---------------------------------------------------------------------------
-- Masters. UNIQUE (company_id, id) lets children use composite FKs so a row can
-- never reference another tenant's master even if application code is wrong.
-- ---------------------------------------------------------------------------
CREATE TABLE departments (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    code       text NOT NULL CHECK (code ~ '^[A-Z0-9_-]{1,20}$'),
    name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    parent_id  uuid,
    active     boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    UNIQUE (company_id, code),
    FOREIGN KEY (company_id, parent_id) REFERENCES departments (company_id, id),
    CHECK (parent_id IS DISTINCT FROM id)
);

CREATE TABLE designations (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    code       text NOT NULL CHECK (code ~ '^[A-Z0-9_-]{1,20}$'),
    name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    id_prefix  text NOT NULL CHECK (id_prefix ~ '^[A-Z0-9]{1,6}$'),  -- {DESG} token of the employee-ID template
    active     boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    UNIQUE (company_id, code)
);

CREATE TABLE locations (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id  uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    code        text NOT NULL CHECK (code ~ '^[A-Z0-9_-]{1,20}$'),
    name        text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    address     text NOT NULL DEFAULT '',
    capture_gps boolean NOT NULL DEFAULT false,                       -- D10: record (never enforce) browser GPS
    active      boolean NOT NULL DEFAULT true,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    UNIQUE (company_id, code)
);

CREATE TABLE shifts (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id     uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    code           text NOT NULL CHECK (code ~ '^[A-Z0-9_-]{1,20}$'),
    name           text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    start_time     time NOT NULL,
    end_time       time NOT NULL,
    is_overnight   boolean GENERATED ALWAYS AS (end_time <= start_time) STORED,
    grace_in_min   integer NOT NULL DEFAULT 10  CHECK (grace_in_min BETWEEN 0 AND 180),
    half_day_min   integer NOT NULL DEFAULT 240 CHECK (half_day_min > 0),
    full_day_min   integer NOT NULL DEFAULT 480 CHECK (full_day_min >= half_day_min),
    weekly_off     smallint[] NOT NULL DEFAULT '{0}',                 -- 0=Sunday .. 6=Saturday
    active         boolean NOT NULL DEFAULT true,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    UNIQUE (company_id, code),
    CHECK (weekly_off <@ ARRAY[0,1,2,3,4,5,6]::smallint[])
);

-- ---------------------------------------------------------------------------
-- Employees
-- ---------------------------------------------------------------------------
CREATE TABLE employees (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id     uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    user_id        uuid NOT NULL UNIQUE REFERENCES users (id) ON DELETE RESTRICT,
    emp_code       text NOT NULL,
    first_name     text NOT NULL CHECK (length(first_name) BETWEEN 1 AND 80),
    last_name      text NOT NULL DEFAULT '' CHECK (length(last_name) <= 80),
    gender         gender,
    dob            date CHECK (dob IS NULL OR dob < CURRENT_DATE),
    email          citext,
    mobile         text,
    department_id  uuid,
    designation_id uuid NOT NULL,
    location_id    uuid,
    shift_id       uuid,
    supervisor_id  uuid,
    doj            date NOT NULL,
    status         employee_status NOT NULL DEFAULT 'ACTIVE',
    exit_date      date,
    exit_reason    text,
    created_by     uuid,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    UNIQUE (company_id, emp_code),
    FOREIGN KEY (company_id, department_id)  REFERENCES departments  (company_id, id),
    FOREIGN KEY (company_id, designation_id) REFERENCES designations (company_id, id),
    FOREIGN KEY (company_id, location_id)    REFERENCES locations    (company_id, id),
    FOREIGN KEY (company_id, shift_id)       REFERENCES shifts       (company_id, id),
    FOREIGN KEY (company_id, supervisor_id)  REFERENCES employees    (company_id, id),
    CHECK (supervisor_id IS DISTINCT FROM id),
    CHECK ((status = 'EXITED') = (exit_date IS NOT NULL))
);
CREATE INDEX employees_company_status_idx ON employees (company_id, status, emp_code);
CREATE INDEX employees_supervisor_idx     ON employees (company_id, supervisor_id) WHERE supervisor_id IS NOT NULL;
CREATE INDEX employees_dept_idx           ON employees (company_id, department_id);
CREATE INDEX employees_name_idx           ON employees (company_id, lower(first_name || ' ' || last_name));

-- Employee-ID counters. scope_key is the rendered template without {SEQ}; year is 0
-- unless the company resets yearly. Increment is a single atomic UPSERT.
CREATE TABLE employee_id_sequences (
    company_id uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    scope_key  text NOT NULL,
    year       integer NOT NULL DEFAULT 0,
    next_val   bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (company_id, scope_key, year)
);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['departments','designations','locations','shifts','employees'] LOOP
        EXECUTE format('CREATE TRIGGER %I BEFORE UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION touch_updated_at()', t || '_touch', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['departments','designations','locations','shifts','employees','employee_id_sequences'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY %I ON %I USING (app_is_platform() OR company_id = app_company_id()) WITH CHECK (app_is_platform() OR company_id = app_company_id())', t || '_tenant', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE ON %I TO hrms_app', t);
    END LOOP;
END
$$;

-- ---------------------------------------------------------------------------
-- Permissions
-- ---------------------------------------------------------------------------
INSERT INTO permissions (code, description) VALUES
    ('org.read',               'Read departments, designations, locations and shifts'),
    ('org.manage',             'Create and update org masters'),
    ('employee.read',          'Read every employee of own company'),
    ('employee.read_team',     'Read own direct reports'),
    ('employee.manage',        'Create, update, deactivate employees and reset passwords'),
    ('attendance.self',        'Check in/out and view own attendance'),
    ('attendance.team.read',   'Read attendance of direct reports'),
    ('attendance.read_all',    'Read attendance and auto-absent log of the whole company'),
    ('attendance.regularize',  'Request attendance regularization'),
    ('attendance.approve',     'Approve or reject regularization requests of reports (admin: anyone)');

INSERT INTO role_permissions (role, permission_code) VALUES
    ('COMPANY_ADMIN', 'org.read'), ('COMPANY_ADMIN', 'org.manage'),
    ('COMPANY_ADMIN', 'employee.read'), ('COMPANY_ADMIN', 'employee.manage'),
    ('COMPANY_ADMIN', 'attendance.read_all'), ('COMPANY_ADMIN', 'attendance.approve'),
    ('SUPERVISOR', 'org.read'), ('SUPERVISOR', 'employee.read_team'),
    ('SUPERVISOR', 'attendance.self'), ('SUPERVISOR', 'attendance.team.read'),
    ('SUPERVISOR', 'attendance.regularize'), ('SUPERVISOR', 'attendance.approve'),
    ('EMPLOYEE', 'org.read'),
    ('EMPLOYEE', 'attendance.self'), ('EMPLOYEE', 'attendance.regularize');

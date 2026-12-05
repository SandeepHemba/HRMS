-- 000003_attendance.up.sql
-- Check-in/out sessions with the 24-hour auto-absent rule, daily roll-up,
-- regularization workflow and the auto-absent log.

CREATE TYPE att_session_state AS ENUM ('OPEN', 'CLOSED', 'AUTO_ABSENT', 'REGULARIZED');
CREATE TYPE att_day_status    AS ENUM ('PRESENT', 'HALF_DAY', 'ABSENT', 'AUTO_ABSENT');
CREATE TYPE reg_status        AS ENUM ('PENDING', 'APPROVED', 'REJECTED', 'CANCELLED');

-- One row per check-in -> check-out. deadline_at is fixed at check-in time
-- (check_in_at + company.auto_absent_hours) so later policy changes never move
-- the goalposts for a session already in flight.
CREATE TABLE att_sessions (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id        uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id       uuid NOT NULL,
    business_date     date NOT NULL,                  -- D11: shift start date for overnight shifts
    shift_id          uuid,
    state             att_session_state NOT NULL DEFAULT 'OPEN',
    check_in_at       timestamptz NOT NULL,
    check_out_at      timestamptz,
    deadline_at       timestamptz NOT NULL,
    reminder_at       timestamptz NOT NULL,           -- when the check-out reminder becomes due
    reminder_sent_at  timestamptz,
    late_min          integer NOT NULL DEFAULT 0 CHECK (late_min >= 0),
    worked_min        integer NOT NULL DEFAULT 0 CHECK (worked_min >= 0),
    check_in_ip       inet,
    check_in_ua       text,
    check_in_lat      double precision,
    check_in_lng      double precision,
    check_out_ip      inet,
    check_out_lat     double precision,
    check_out_lng     double precision,
    auto_marked_at    timestamptz,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id),
    CHECK ((state = 'OPEN') = (check_out_at IS NULL AND auto_marked_at IS NULL)
        OR state IN ('AUTO_ABSENT','REGULARIZED')),
    CHECK (check_out_at IS NULL OR check_out_at >= check_in_at),
    CHECK ((check_in_lat IS NULL) = (check_in_lng IS NULL))
);
-- At most one open session per employee: the double-check-in guard.
CREATE UNIQUE INDEX att_sessions_one_open_uq ON att_sessions (employee_id) WHERE state = 'OPEN';
-- Hot path of the 24 h monitor: only open sessions are indexed.
CREATE INDEX att_sessions_deadline_idx ON att_sessions (deadline_at) WHERE state = 'OPEN';
CREATE INDEX att_sessions_reminder_idx ON att_sessions (reminder_at) WHERE state = 'OPEN' AND reminder_sent_at IS NULL;
CREATE INDEX att_sessions_emp_date_idx ON att_sessions (employee_id, business_date);

-- Daily roll-up (one row per employee per business date).
CREATE TABLE att_daily (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id    uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id   uuid NOT NULL,
    business_date date NOT NULL,
    status        att_day_status NOT NULL,
    first_in      timestamptz,
    last_out      timestamptz,
    worked_min    integer NOT NULL DEFAULT 0,
    late_min      integer NOT NULL DEFAULT 0,
    updated_at    timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id),
    UNIQUE (employee_id, business_date)
);
CREATE INDEX att_daily_company_date_idx ON att_daily (company_id, business_date);

CREATE TABLE att_regularizations (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id    uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id   uuid NOT NULL,
    business_date date NOT NULL,
    req_in        timestamptz NOT NULL,
    req_out       timestamptz NOT NULL,
    reason        text NOT NULL CHECK (length(reason) BETWEEN 5 AND 500),
    status        reg_status NOT NULL DEFAULT 'PENDING',
    decided_by    uuid,                               -- users.id
    decided_at    timestamptz,
    remarks       text,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id),
    CHECK (req_out > req_in AND req_out - req_in <= interval '24 hours'),
    CHECK ((status = 'PENDING') = (decided_at IS NULL) OR status = 'CANCELLED')
);
CREATE UNIQUE INDEX att_reg_one_pending_uq ON att_regularizations (employee_id, business_date) WHERE status = 'PENDING';
CREATE INDEX att_reg_company_status_idx ON att_regularizations (company_id, status, created_at DESC);

-- Evidence of every system auto-absent marking and its correction.
CREATE TABLE att_auto_absent_log (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id        uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id       uuid NOT NULL,
    session_id        uuid NOT NULL UNIQUE REFERENCES att_sessions (id),
    business_date     date NOT NULL,
    check_in_at       timestamptz NOT NULL,
    deadline_at       timestamptz NOT NULL,
    marked_at         timestamptz NOT NULL DEFAULT now(),
    corrected_by      uuid,
    corrected_at      timestamptz,
    correction_reason text,
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id)
);
CREATE INDEX att_auto_absent_company_idx ON att_auto_absent_log (company_id, marked_at DESC);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['att_sessions','att_daily','att_regularizations','att_auto_absent_log'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY %I ON %I USING (app_is_platform() OR company_id = app_company_id()) WITH CHECK (app_is_platform() OR company_id = app_company_id())', t || '_tenant', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE ON %I TO hrms_app', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['att_sessions','att_daily','att_regularizations'] LOOP
        EXECUTE format('CREATE TRIGGER %I BEFORE UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION touch_updated_at()', t || '_touch', t);
    END LOOP;
END
$$;

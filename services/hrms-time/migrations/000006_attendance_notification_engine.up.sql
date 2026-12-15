-- Configurable attendance reminders and reports (contract 3.3), and the delivery log of every one of them.

-- One row per company and notification type. A type with no row uses the built-in default (see the attnotify package),
-- so a tenant that never opens the settings screen keeps today's behaviour.
CREATE TABLE attendance_notification_rules (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id        uuid NOT NULL REFERENCES companies (id) ON DELETE CASCADE,
    notification_type text NOT NULL CHECK (notification_type IN (
        'CHECKIN_REMINDER', 'CHECKOUT_REMINDER', 'MISSING_PUNCH', 'LATE_ARRIVAL', 'ABSENT',
        'REGULARIZATION_REMINDER', 'PENDING_APPROVAL', 'SUPERVISOR_SUMMARY', 'ADMIN_DAILY_REPORT', 'ADMIN_MONTHLY_REPORT')),
    enabled           boolean NOT NULL DEFAULT false,
    frequency         text NOT NULL DEFAULT 'DAILY' CHECK (frequency IN ('DAILY', 'WEEKLY', 'MONTHLY')),
    send_minute       integer NOT NULL DEFAULT 540 CHECK (send_minute BETWEEN 0 AND 1439),  -- clock time, minutes after midnight (company time zone)
    offset_min        integer NOT NULL DEFAULT 0 CHECK (offset_min BETWEEN 0 AND 720),      -- shift-relative types: minutes after shift start / end
    week_day          smallint NOT NULL DEFAULT 1 CHECK (week_day BETWEEN 0 AND 6),        -- WEEKLY: 0=Sunday .. 6=Saturday
    month_day         smallint NOT NULL DEFAULT 1 CHECK (month_day BETWEEN 1 AND 28),      -- MONTHLY: day of month
    recipients        text[] NOT NULL DEFAULT '{}' CHECK (recipients <@ ARRAY['EMPLOYEE', 'SUPERVISOR', 'ADMIN']::text[]),
    updated_by        uuid REFERENCES users (id) ON DELETE SET NULL,
    updated_at        timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, notification_type)
);

-- Every notification the engine decided on, one row per recipient. UNIQUE (company_id, dedupe_key) is what stops a
-- scheduled reminder going out twice for the same recipient, employee, date and cycle, even with several workers.
-- PENDING is the short moment between queueing the e-mail and the mailer's answer; the notifier then sets SENT or FAILED.
CREATE TABLE attendance_notification_logs (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id        uuid NOT NULL REFERENCES companies (id) ON DELETE CASCADE,
    notification_type text NOT NULL,
    trigger_event     text NOT NULL,
    recipient_email   text NOT NULL DEFAULT '',
    recipient_role    text NOT NULL CHECK (recipient_role IN ('EMPLOYEE', 'SUPERVISOR', 'ADMIN')),
    employee_id       uuid,
    attendance_date   date,
    channel           text NOT NULL DEFAULT 'EMAIL' CHECK (channel IN ('EMAIL')),
    subject           text NOT NULL DEFAULT '',
    status            text NOT NULL CHECK (status IN ('PENDING', 'SENT', 'FAILED', 'SKIPPED')),
    error_message     text NOT NULL DEFAULT '',
    dedupe_key        text NOT NULL,
    sent_at           timestamptz,
    created_at        timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, dedupe_key),
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id)
);
CREATE INDEX attendance_notification_logs_company_idx ON attendance_notification_logs (company_id, created_at DESC);
CREATE INDEX attendance_notification_logs_date_idx ON attendance_notification_logs (company_id, attendance_date);

CREATE TRIGGER attendance_notification_rules_touch BEFORE UPDATE ON attendance_notification_rules
    FOR EACH ROW EXECUTE FUNCTION touch_updated_at();

ALTER TABLE attendance_notification_rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE attendance_notification_rules FORCE ROW LEVEL SECURITY;
CREATE POLICY attendance_notification_rules_tenant ON attendance_notification_rules
    USING (app_is_platform() OR company_id = app_company_id()) WITH CHECK (app_is_platform() OR company_id = app_company_id());
ALTER TABLE attendance_notification_logs ENABLE ROW LEVEL SECURITY;
ALTER TABLE attendance_notification_logs FORCE ROW LEVEL SECURITY;
CREATE POLICY attendance_notification_logs_tenant ON attendance_notification_logs
    USING (app_is_platform() OR company_id = app_company_id()) WITH CHECK (app_is_platform() OR company_id = app_company_id());
GRANT SELECT, INSERT, UPDATE ON attendance_notification_rules, attendance_notification_logs TO hrms_app;

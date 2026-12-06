-- operations 000004_people_performance_insurance_support.up.sql
-- W13: performance reviews, group insurance, announcements, HR tickets, employee documents.
-- Every table is tenant-scoped with FORCE RLS; money is integer paise.

CREATE TABLE review_cycles (
    id                       uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id               uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    name                     text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    period_start             date NOT NULL,
    period_end               date NOT NULL,
    self_review_deadline     date NOT NULL,
    manager_review_deadline  date NOT NULL,
    status                   text NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT', 'ACTIVE', 'CLOSED')),
    created_by               uuid,
    created_at               timestamptz NOT NULL DEFAULT now(),
    updated_at               timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    UNIQUE (company_id, name),
    CHECK (period_end >= period_start),
    CHECK (self_review_deadline >= period_start),
    CHECK (manager_review_deadline >= self_review_deadline)
);

CREATE TABLE employee_goals (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id     uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    cycle_id       uuid NOT NULL,
    employee_id    uuid NOT NULL,
    assigned_by    uuid NOT NULL,
    title          text NOT NULL CHECK (length(title) BETWEEN 1 AND 160),
    description    text NOT NULL DEFAULT '' CHECK (length(description) <= 2000),
    target_metric  text NOT NULL DEFAULT '' CHECK (length(target_metric) <= 200),
    weightage_pct  integer NOT NULL CHECK (weightage_pct BETWEEN 1 AND 100),
    progress_pct   integer NOT NULL DEFAULT 0 CHECK (progress_pct BETWEEN 0 AND 100),
    status         text NOT NULL DEFAULT 'IN_PROGRESS' CHECK (status IN ('IN_PROGRESS', 'COMPLETED', 'CANCELLED')),
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    FOREIGN KEY (company_id, cycle_id)    REFERENCES review_cycles (company_id, id),
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id),
    FOREIGN KEY (company_id, assigned_by) REFERENCES employees (company_id, id)
);
CREATE INDEX employee_goals_emp_idx ON employee_goals (company_id, employee_id, cycle_id);

CREATE TABLE performance_reviews (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id       uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    cycle_id         uuid NOT NULL,
    employee_id      uuid NOT NULL,
    reviewer_id      uuid,
    self_rating      integer CHECK (self_rating BETWEEN 1 AND 5),
    self_comments    text NOT NULL DEFAULT '' CHECK (length(self_comments) <= 4000),
    manager_rating   integer CHECK (manager_rating BETWEEN 1 AND 5),
    manager_comments text NOT NULL DEFAULT '' CHECK (length(manager_comments) <= 4000),
    final_rating     integer CHECK (final_rating BETWEEN 1 AND 5),
    status           text NOT NULL DEFAULT 'PENDING_SELF' CHECK (status IN ('PENDING_SELF', 'PENDING_MANAGER', 'COMPLETED')),
    submitted_at     timestamptz,
    reviewed_at      timestamptz,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    UNIQUE (company_id, cycle_id, employee_id),
    FOREIGN KEY (company_id, cycle_id)    REFERENCES review_cycles (company_id, id),
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id),
    FOREIGN KEY (company_id, reviewer_id) REFERENCES employees (company_id, id)
);

CREATE TABLE insurance_policies (
    id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id             uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    policy_number          text NOT NULL CHECK (length(policy_number) BETWEEN 1 AND 60),
    provider_name          text NOT NULL CHECK (length(provider_name) BETWEEN 1 AND 120),
    policy_type            text NOT NULL CHECK (policy_type IN ('GROUP_HEALTH', 'GROUP_ACCIDENT', 'TERM_LIFE', 'CUSTOM')),
    sum_insured_paise      bigint NOT NULL CHECK (sum_insured_paise >= 0),
    employee_premium_paise bigint NOT NULL DEFAULT 0 CHECK (employee_premium_paise >= 0),
    employer_premium_paise bigint NOT NULL DEFAULT 0 CHECK (employer_premium_paise >= 0),
    valid_from             date NOT NULL,
    valid_to               date NOT NULL,
    is_active              boolean NOT NULL DEFAULT true,
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    UNIQUE (company_id, policy_number),
    CHECK (valid_to >= valid_from)
);

CREATE TABLE employee_insurance_enrollments (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id         uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    policy_id          uuid NOT NULL,
    employee_id        uuid NOT NULL,
    member_card_number text NOT NULL DEFAULT '' CHECK (length(member_card_number) <= 60),
    nominee_name       text NOT NULL DEFAULT '' CHECK (length(nominee_name) <= 120),
    nominee_relation   text NOT NULL DEFAULT '' CHECK (length(nominee_relation) <= 40),
    dependents_json    jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(dependents_json) = 'array' AND jsonb_array_length(dependents_json) <= 10),
    status             text NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE', 'EXPIRED', 'CANCELLED')),
    enrolled_at        timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    FOREIGN KEY (company_id, policy_id)   REFERENCES insurance_policies (company_id, id),
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id)
);
CREATE UNIQUE INDEX insurance_enroll_active_uq ON employee_insurance_enrollments (company_id, policy_id, employee_id) WHERE status = 'ACTIVE';
CREATE INDEX insurance_enroll_emp_idx ON employee_insurance_enrollments (company_id, employee_id);

CREATE TABLE announcements (
    id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id           uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    title                text NOT NULL CHECK (length(title) BETWEEN 1 AND 160),
    body                 text NOT NULL CHECK (length(body) BETWEEN 1 AND 4000),
    priority             text NOT NULL DEFAULT 'NORMAL' CHECK (priority IN ('NORMAL', 'URGENT')),
    target_department_id uuid,
    published_by         uuid,
    published_at         timestamptz NOT NULL DEFAULT now(),
    expires_at           timestamptz,
    is_active            boolean NOT NULL DEFAULT true,
    updated_at           timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    FOREIGN KEY (company_id, target_department_id) REFERENCES departments (company_id, id)
);
CREATE INDEX announcements_feed_idx ON announcements (company_id, published_at DESC);

CREATE TABLE hr_tickets (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id      uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    ticket_number   text NOT NULL,
    employee_id     uuid NOT NULL,
    category        text NOT NULL CHECK (category IN ('PAYROLL', 'ATTENDANCE', 'LEAVE', 'UNIFORM', 'DOCUMENTS', 'OTHER')),
    subject         text NOT NULL CHECK (length(subject) BETWEEN 1 AND 160),
    description     text NOT NULL CHECK (length(description) BETWEEN 1 AND 4000),
    priority        text NOT NULL DEFAULT 'NORMAL' CHECK (priority IN ('LOW', 'NORMAL', 'HIGH')),
    status          text NOT NULL DEFAULT 'OPEN' CHECK (status IN ('OPEN', 'IN_PROGRESS', 'RESOLVED', 'CLOSED')),
    assigned_to     uuid,
    attachment_key  text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    UNIQUE (company_id, ticket_number),
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id)
);
CREATE INDEX hr_tickets_emp_idx ON hr_tickets (company_id, employee_id, created_at DESC);
CREATE INDEX hr_tickets_status_idx ON hr_tickets (company_id, status, created_at DESC);

CREATE TABLE hr_ticket_messages (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id  uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    ticket_id   uuid NOT NULL,
    author_user uuid NOT NULL,
    author_role text NOT NULL,
    message     text NOT NULL CHECK (length(message) BETWEEN 1 AND 4000),
    created_at  timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, ticket_id) REFERENCES hr_tickets (company_id, id) ON DELETE CASCADE
);
CREATE INDEX hr_ticket_messages_idx ON hr_ticket_messages (company_id, ticket_id, created_at);

CREATE TABLE employee_documents (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id    uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id   uuid NOT NULL,
    doc_type      text NOT NULL CHECK (doc_type IN ('PAN', 'GOV_ID', 'DRIVING_LICENCE', 'OFFER_LETTER', 'APPOINTMENT_LETTER', 'EXPERIENCE_LETTER', 'OTHER')),
    title         text NOT NULL CHECK (length(title) BETWEEN 1 AND 160),
    file_minio_key text NOT NULL,
    content_type  text NOT NULL,
    size_bytes    bigint NOT NULL CHECK (size_bytes > 0),
    is_verified   boolean NOT NULL DEFAULT false,
    verified_by   uuid,
    verified_at   timestamptz,
    uploaded_by   uuid NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id)
);
CREATE INDEX employee_documents_emp_idx ON employee_documents (company_id, employee_id, created_at DESC);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['review_cycles','employee_goals','performance_reviews','insurance_policies','employee_insurance_enrollments','announcements','hr_tickets','hr_ticket_messages','employee_documents'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY %I ON %I USING (app_is_platform() OR company_id = app_company_id()) WITH CHECK (app_is_platform() OR company_id = app_company_id())', t || '_tenant', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO hrms_app', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['review_cycles','employee_goals','performance_reviews','insurance_policies','employee_insurance_enrollments','announcements','hr_tickets'] LOOP
        EXECUTE format('CREATE TRIGGER %I BEFORE UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION touch_updated_at()', t || '_touch', t);
    END LOOP;
END
$$;

INSERT INTO permissions (code, description) VALUES
    ('perf.manage',         'Manage review cycles and see company-wide appraisal status'),
    ('perf.team',           'Assign goals and score reviews for the direct reports'),
    ('perf.self',           'Update own goal progress and submit a self-appraisal'),
    ('insurance.manage',    'Manage insurance policies and employee enrollments'),
    ('insurance.self',      'View own insurance cover and maintain nominees'),
    ('announcement.manage', 'Publish and withdraw company announcements'),
    ('announcement.read',   'Read company announcements'),
    ('ticket.manage',       'Reply to and resolve HR support tickets'),
    ('ticket.self',         'Raise and follow own HR support tickets'),
    ('document.manage',     'View and verify employee documents'),
    ('document.self',       'Upload and view own documents');
INSERT INTO role_permissions (role, permission_code) VALUES
    ('COMPANY_ADMIN', 'perf.manage'), ('COMPANY_ADMIN', 'insurance.manage'), ('COMPANY_ADMIN', 'announcement.manage'),
    ('COMPANY_ADMIN', 'announcement.read'), ('COMPANY_ADMIN', 'ticket.manage'), ('COMPANY_ADMIN', 'document.manage'),
    ('SUPERVISOR', 'perf.team'), ('SUPERVISOR', 'perf.self'), ('SUPERVISOR', 'insurance.self'), ('SUPERVISOR', 'announcement.read'),
    ('SUPERVISOR', 'ticket.self'), ('SUPERVISOR', 'document.self'),
    ('EMPLOYEE', 'perf.self'), ('EMPLOYEE', 'insurance.self'), ('EMPLOYEE', 'announcement.read'),
    ('EMPLOYEE', 'ticket.self'), ('EMPLOYEE', 'document.self');

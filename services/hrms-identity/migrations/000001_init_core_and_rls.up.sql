-- 000001_init_core_and_rls.up.sql
-- Foundation: tenant context + RLS helpers, companies, users, sessions,
-- role/permission catalogue, immutable audit log, transactional outbox.
--
-- Runtime role model
--   hrms_owner  : owns all objects, runs migrations (the connecting role of golang-migrate).
--   hrms_app    : used by the API and worker. NOT owner, NOT BYPASSRLS -> every policy applies.
-- hrms_app is created with its password by deploy/postgres/init/01-roles.sh. If it is
-- missing (e.g. a bare dev database) a NOLOGIN role is created so the GRANTs below succeed.

CREATE EXTENSION IF NOT EXISTS citext;
CREATE EXTENSION IF NOT EXISTS pgcrypto;

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'hrms_app') THEN
        CREATE ROLE hrms_app NOLOGIN NOBYPASSRLS;
    END IF;
END
$$;

-- ---------------------------------------------------------------------------
-- Enumerations
-- ---------------------------------------------------------------------------
CREATE TYPE company_status AS ENUM ('DRAFT', 'PENDING_APPROVAL', 'ACTIVE', 'REJECTED', 'SUSPENDED');
CREATE TYPE user_role      AS ENUM ('PLATFORM_ADMIN', 'COMPANY_ADMIN', 'SUPERVISOR', 'EMPLOYEE');
CREATE TYPE user_status    AS ENUM ('ACTIVE', 'LOCKED', 'DISABLED', 'INVITED');
CREATE TYPE actor_type     AS ENUM ('USER', 'SYSTEM');

-- ---------------------------------------------------------------------------
-- Tenant context helpers.
-- Context lives in transaction-local GUCs (set_config(..., is_local => true)),
-- so it can never leak between pooled connections.
-- ---------------------------------------------------------------------------
CREATE FUNCTION app_company_id() RETURNS uuid
LANGUAGE sql STABLE PARALLEL SAFE AS
$$ SELECT NULLIF(current_setting('app.current_company_id', true), '')::uuid $$;

CREATE FUNCTION app_user_id() RETURNS uuid
LANGUAGE sql STABLE PARALLEL SAFE AS
$$ SELECT NULLIF(current_setting('app.current_user_id', true), '')::uuid $$;

CREATE FUNCTION app_user_role() RETURNS text
LANGUAGE sql STABLE PARALLEL SAFE AS
$$ SELECT NULLIF(current_setting('app.current_user_role', true), '') $$;

CREATE FUNCTION app_is_platform() RETURNS boolean
LANGUAGE sql STABLE PARALLEL SAFE AS
$$ SELECT COALESCE(NULLIF(current_setting('app.is_platform', true), '')::boolean, false) $$;

-- set_tenant_context(company, user, role, is_platform): called as the first statement
-- of every application transaction. Always transaction-local.
CREATE FUNCTION set_tenant_context(
    p_company_id  uuid,
    p_user_id     uuid,
    p_user_role   text,
    p_is_platform boolean
) RETURNS void
LANGUAGE plpgsql AS
$$
BEGIN
    PERFORM set_config('app.current_company_id', COALESCE(p_company_id::text, ''), true);
    PERFORM set_config('app.current_user_id',    COALESCE(p_user_id::text, ''),    true);
    PERFORM set_config('app.current_user_role',  COALESCE(p_user_role, ''),        true);
    PERFORM set_config('app.is_platform',        CASE WHEN p_is_platform THEN 'true' ELSE 'false' END, true);
END
$$;

CREATE FUNCTION touch_updated_at() RETURNS trigger
LANGUAGE plpgsql AS
$$
BEGIN
    NEW.updated_at = now();
    RETURN NEW;
END
$$;

-- ---------------------------------------------------------------------------
-- companies  (tenant root)
-- ---------------------------------------------------------------------------
CREATE TABLE companies (
    id                       uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code                     text NOT NULL,                 -- public login handle, e.g. ACME482
    legal_name               text NOT NULL,
    trade_name               text NOT NULL,
    gstin                    text NOT NULL,
    pan                      text NOT NULL,                 -- GSTIN chars 3-12
    gst_state_code           char(2) NOT NULL,              -- GSTIN chars 1-2
    registered_address       text NOT NULL,
    city                     text NOT NULL DEFAULT '',
    pincode                  text NOT NULL DEFAULT '',
    contact_email            citext NOT NULL,
    contact_mobile           text NOT NULL,
    gst_certificate_key      text,                          -- MinIO object key
    gst_certificate_name     text,
    gst_certificate_mime     text,
    gst_certificate_size     bigint,
    status                   company_status NOT NULL DEFAULT 'DRAFT',
    onboarding_token_hash    bytea,                         -- sha256 of step-2 token (DRAFT only)
    onboarding_expires_at    timestamptz,
    submitted_at             timestamptz,
    approved_by              uuid,
    approved_at              timestamptz,
    rejection_reason         text,
    employee_id_template     text NOT NULL DEFAULT '{DESG}{YY}{SEQ:5}',
    employee_id_reset_yearly boolean NOT NULL DEFAULT false,
    timezone                 text NOT NULL DEFAULT 'Asia/Kolkata',
    created_at               timestamptz NOT NULL DEFAULT now(),
    updated_at               timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT companies_gstin_format CHECK (gstin ~ '^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$'),
    CONSTRAINT companies_pan_format   CHECK (pan ~ '^[A-Z]{5}[0-9]{4}[A-Z]$'),
    CONSTRAINT companies_pan_matches_gstin  CHECK (substr(gstin, 3, 10) = pan),
    CONSTRAINT companies_state_matches_gstin CHECK (substr(gstin, 1, 2) = gst_state_code::text),
    CONSTRAINT companies_code_format  CHECK (code ~ '^[A-Z0-9]{4,12}$'),
    CONSTRAINT companies_draft_has_token CHECK (
        status <> 'DRAFT' OR (onboarding_token_hash IS NOT NULL AND onboarding_expires_at IS NOT NULL))
);
CREATE UNIQUE INDEX companies_code_uq  ON companies (code);
CREATE UNIQUE INDEX companies_gstin_uq ON companies (gstin) WHERE status <> 'REJECTED';
CREATE INDEX companies_status_idx      ON companies (status, created_at DESC);
CREATE TRIGGER companies_touch BEFORE UPDATE ON companies
    FOR EACH ROW EXECUTE FUNCTION touch_updated_at();

-- ---------------------------------------------------------------------------
-- users  (company_id NULL <=> PLATFORM_ADMIN)
-- ---------------------------------------------------------------------------
CREATE TABLE users (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id          uuid REFERENCES companies (id) ON DELETE RESTRICT,
    role                user_role NOT NULL,
    status              user_status NOT NULL DEFAULT 'ACTIVE',
    full_name           text NOT NULL,
    email               citext,
    mobile              text,                               -- normalised: +91XXXXXXXXXX
    employee_code       text,                               -- shop-floor login id (set by the employee module)
    password_hash       text NOT NULL,                      -- argon2id PHC string
    must_change_password boolean NOT NULL DEFAULT false,
    totp_secret_enc     bytea,                              -- AES-256-GCM ciphertext
    totp_enabled        boolean NOT NULL DEFAULT false,
    failed_attempts     integer NOT NULL DEFAULT 0,
    locked_until        timestamptz,
    last_login_at       timestamptz,
    password_changed_at timestamptz NOT NULL DEFAULT now(),
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT users_tenant_role CHECK ((role = 'PLATFORM_ADMIN') = (company_id IS NULL)),
    CONSTRAINT users_has_identifier CHECK (email IS NOT NULL OR mobile IS NOT NULL OR employee_code IS NOT NULL),
    CONSTRAINT users_mobile_format CHECK (mobile IS NULL OR mobile ~ '^\+91[6-9][0-9]{9}$'),
    CONSTRAINT users_totp_consistent CHECK (NOT totp_enabled OR totp_secret_enc IS NOT NULL)
);
CREATE UNIQUE INDEX users_company_email_uq  ON users (company_id, email)         WHERE company_id IS NOT NULL AND email IS NOT NULL;
CREATE UNIQUE INDEX users_company_mobile_uq ON users (company_id, mobile)        WHERE company_id IS NOT NULL AND mobile IS NOT NULL;
CREATE UNIQUE INDEX users_company_code_uq   ON users (company_id, employee_code) WHERE company_id IS NOT NULL AND employee_code IS NOT NULL;
CREATE UNIQUE INDEX users_platform_email_uq ON users (email) WHERE company_id IS NULL;
CREATE INDEX users_company_role_idx ON users (company_id, role);
CREATE TRIGGER users_touch BEFORE UPDATE ON users
    FOR EACH ROW EXECUTE FUNCTION touch_updated_at();

ALTER TABLE companies ADD CONSTRAINT companies_approved_by_fk
    FOREIGN KEY (approved_by) REFERENCES users (id) ON DELETE SET NULL;

-- ---------------------------------------------------------------------------
-- user_sessions  (revocable refresh tokens, rotation + reuse detection)
-- ---------------------------------------------------------------------------
CREATE TABLE user_sessions (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id         uuid REFERENCES companies (id) ON DELETE CASCADE,
    user_id            uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    family_id          uuid NOT NULL,                       -- all rotations of one login share a family
    refresh_token_hash bytea NOT NULL,                      -- sha256
    user_agent         text NOT NULL DEFAULT '',
    ip_address         inet,
    totp_setup_pending boolean NOT NULL DEFAULT false,
    created_at         timestamptz NOT NULL DEFAULT now(),
    last_used_at       timestamptz NOT NULL DEFAULT now(),
    expires_at         timestamptz NOT NULL,
    revoked_at         timestamptz,
    revoked_reason     text
);
CREATE UNIQUE INDEX user_sessions_token_uq  ON user_sessions (refresh_token_hash);
CREATE INDEX user_sessions_user_idx         ON user_sessions (user_id) WHERE revoked_at IS NULL;
CREATE INDEX user_sessions_family_idx       ON user_sessions (family_id);
CREATE INDEX user_sessions_expiry_idx       ON user_sessions (expires_at) WHERE revoked_at IS NULL;

-- ---------------------------------------------------------------------------
-- Permission catalogue + tier defaults (global reference data, no RLS)
-- ---------------------------------------------------------------------------
CREATE TABLE permissions (
    code        text PRIMARY KEY CHECK (code ~ '^[a-z_]+(\.[a-z_]+)+$'),
    description text NOT NULL
);

CREATE TABLE role_permissions (
    role            user_role NOT NULL,
    permission_code text NOT NULL REFERENCES permissions (code) ON DELETE CASCADE,
    PRIMARY KEY (role, permission_code)
);

INSERT INTO permissions (code, description) VALUES
    ('platform.company.review',  'List, approve and reject company sign-ups'),
    ('platform.company.read',    'Read any company profile and GST certificate'),
    ('company.profile.read',     'Read own company profile'),
    ('company.profile.update',   'Update own company profile and settings'),
    ('user.read',                'List users of own company'),
    ('user.manage',              'Create, update, disable users of own company'),
    ('audit.read',               'Read audit trail of own company'),
    ('auth.totp.manage',         'Enrol and manage own TOTP second factor'),
    ('profile.self.read',        'Read own profile');

INSERT INTO role_permissions (role, permission_code) VALUES
    ('PLATFORM_ADMIN', 'platform.company.review'),
    ('PLATFORM_ADMIN', 'platform.company.read'),
    ('PLATFORM_ADMIN', 'audit.read'),
    ('PLATFORM_ADMIN', 'auth.totp.manage'),
    ('PLATFORM_ADMIN', 'profile.self.read'),
    ('COMPANY_ADMIN',  'company.profile.read'),
    ('COMPANY_ADMIN',  'company.profile.update'),
    ('COMPANY_ADMIN',  'user.read'),
    ('COMPANY_ADMIN',  'user.manage'),
    ('COMPANY_ADMIN',  'audit.read'),
    ('COMPANY_ADMIN',  'auth.totp.manage'),
    ('COMPANY_ADMIN',  'profile.self.read'),
    ('SUPERVISOR',     'company.profile.read'),
    ('SUPERVISOR',     'user.read'),
    ('SUPERVISOR',     'auth.totp.manage'),
    ('SUPERVISOR',     'profile.self.read'),
    ('EMPLOYEE',       'auth.totp.manage'),
    ('EMPLOYEE',       'profile.self.read');

-- ---------------------------------------------------------------------------
-- audit_logs  (append-only)
-- ---------------------------------------------------------------------------
CREATE TABLE audit_logs (
    id              uuid NOT NULL DEFAULT gen_random_uuid(),
    company_id      uuid REFERENCES companies (id) ON DELETE RESTRICT,
    actor_type      actor_type NOT NULL DEFAULT 'USER',
    actor_user_id   uuid,                                   -- no FK: audit must outlive users
    actor_role      text NOT NULL,                          -- tier name or 'SYSTEM'
    action          text NOT NULL,
    entity_type     text NOT NULL,
    entity_id       text NOT NULL,
    previous_values jsonb,
    new_values      jsonb,
    reason          text,
    ip_address      inet,
    user_agent      text,
    request_id      text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    CONSTRAINT audit_actor_consistent CHECK (
        (actor_type = 'SYSTEM' AND actor_user_id IS NULL AND actor_role = 'SYSTEM')
        OR (actor_type = 'USER')
    )
);
CREATE INDEX audit_company_time_idx ON audit_logs (company_id, created_at DESC);
CREATE INDEX audit_entity_idx       ON audit_logs (company_id, entity_type, entity_id, created_at DESC);
CREATE INDEX audit_actor_idx        ON audit_logs (company_id, actor_user_id, created_at DESC);
CREATE INDEX audit_action_idx       ON audit_logs (company_id, action, created_at DESC);
CREATE INDEX audit_created_brin     ON audit_logs USING brin (created_at);

CREATE FUNCTION audit_logs_immutable() RETURNS trigger
LANGUAGE plpgsql AS
$$
BEGIN
    RAISE EXCEPTION 'audit_logs is append-only (% not permitted)', TG_OP
        USING ERRCODE = 'insufficient_privilege';
END
$$;

CREATE TRIGGER audit_logs_no_update_delete
    BEFORE UPDATE OR DELETE ON audit_logs
    FOR EACH ROW EXECUTE FUNCTION audit_logs_immutable();
CREATE TRIGGER audit_logs_no_truncate
    BEFORE TRUNCATE ON audit_logs
    FOR EACH STATEMENT EXECUTE FUNCTION audit_logs_immutable();

-- ---------------------------------------------------------------------------
-- outbox_events  (transactional outbox -> NATS JetStream; relay runs in hrms-worker)
-- Platform-internal table, no tenant data beyond ids: no RLS, app role has DML only.
-- ---------------------------------------------------------------------------
CREATE TABLE outbox_events (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id      uuid,
    subject         text NOT NULL,
    payload         jsonb NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    attempts        integer NOT NULL DEFAULT 0,
    last_error      text,
    published_at    timestamptz,
    failed_at       timestamptz
);
CREATE INDEX outbox_due_idx ON outbox_events (next_attempt_at, created_at)
    WHERE published_at IS NULL AND failed_at IS NULL;

-- ---------------------------------------------------------------------------
-- Row-Level Security
-- Policy shape for tenant tables:
--     is_platform  OR  company_id = current company
-- NULL company_id rows (platform admins, platform-level audit) are therefore only
-- visible/writable in platform context.
-- ---------------------------------------------------------------------------
ALTER TABLE companies     ENABLE ROW LEVEL SECURITY;
ALTER TABLE companies     FORCE  ROW LEVEL SECURITY;
CREATE POLICY companies_tenant ON companies
    USING      (app_is_platform() OR id = app_company_id())
    WITH CHECK (app_is_platform() OR id = app_company_id());

ALTER TABLE users         ENABLE ROW LEVEL SECURITY;
ALTER TABLE users         FORCE  ROW LEVEL SECURITY;
CREATE POLICY users_tenant ON users
    USING      (app_is_platform() OR company_id = app_company_id())
    WITH CHECK (app_is_platform() OR company_id = app_company_id());

ALTER TABLE user_sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE user_sessions FORCE  ROW LEVEL SECURITY;
CREATE POLICY user_sessions_tenant ON user_sessions
    USING      (app_is_platform() OR company_id = app_company_id())
    WITH CHECK (app_is_platform() OR company_id = app_company_id());

ALTER TABLE audit_logs    ENABLE ROW LEVEL SECURITY;
ALTER TABLE audit_logs    FORCE  ROW LEVEL SECURITY;
CREATE POLICY audit_logs_select ON audit_logs FOR SELECT
    USING (app_is_platform() OR company_id = app_company_id());
CREATE POLICY audit_logs_insert ON audit_logs FOR INSERT
    WITH CHECK (app_is_platform() OR company_id = app_company_id());

-- ---------------------------------------------------------------------------
-- Privileges for the application role
-- ---------------------------------------------------------------------------
GRANT USAGE ON SCHEMA public TO hrms_app;
GRANT SELECT, INSERT, UPDATE ON companies, users TO hrms_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON user_sessions TO hrms_app;
GRANT SELECT ON permissions, role_permissions TO hrms_app;
GRANT SELECT, INSERT ON audit_logs TO hrms_app;                 -- no UPDATE/DELETE/TRUNCATE
GRANT SELECT, INSERT, UPDATE, DELETE ON outbox_events TO hrms_app;
GRANT EXECUTE ON FUNCTION set_tenant_context(uuid, uuid, text, boolean) TO hrms_app;
ALTER DEFAULT PRIVILEGES IN SCHEMA public REVOKE ALL ON TABLES FROM PUBLIC;

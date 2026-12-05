-- payroll 000001_payroll.up.sql
-- Payroll settings, salary heads and structures, statutory masters, TDS, arrears and runs.
-- Money is BIGINT paise everywhere. Every table is tenant-scoped with FORCE RLS.

-- ---------------------------------------------------------------------------
-- Settings (one row per company; an optional per-location override row)
-- ---------------------------------------------------------------------------
CREATE TABLE payroll_settings (
    id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id            uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    location_id           uuid,
    days_basis            text NOT NULL DEFAULT 'CALENDAR_DAYS' CHECK (days_basis IN ('CALENDAR_DAYS', 'FIXED_30', 'FIXED_26')),
    rounding_mode         text NOT NULL DEFAULT 'NEAREST_RUPEE' CHECK (rounding_mode IN ('NEAREST_RUPEE', 'ROUND_UP', 'ROUND_DOWN', 'EXACT_2_DECIMALS')),
    attendance_cutoff_day smallint NOT NULL DEFAULT 31 CHECK (attendance_cutoff_day BETWEEN 1 AND 31),
    default_tax_regime    text NOT NULL DEFAULT 'NEW' CHECK (default_tax_regime IN ('NEW', 'OLD')),
    ot_multiplier_bp      integer NOT NULL DEFAULT 20000 CHECK (ot_multiplier_bp BETWEEN 10000 AND 40000),
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, location_id) REFERENCES locations (company_id, id),
    UNIQUE (company_id, id)
);
CREATE UNIQUE INDEX payroll_settings_scope_uq ON payroll_settings (company_id, COALESCE(location_id, '00000000-0000-0000-0000-000000000000'::uuid));

-- ---------------------------------------------------------------------------
-- Salary heads
-- ---------------------------------------------------------------------------
CREATE TABLE salary_heads (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id         uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    code               text NOT NULL CHECK (code ~ '^[A-Z][A-Z0-9_]{0,19}$'),
    name               text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    head_type          text NOT NULL CHECK (head_type IN ('EARNING', 'DEDUCTION', 'EMPLOYER_CONTRIBUTION')),
    calculation_type   text NOT NULL CHECK (calculation_type IN ('FIXED', 'PERCENTAGE_OF_HEAD', 'FORMULA', 'STATUTORY')),
    formula_expression text,
    is_taxable         boolean NOT NULL DEFAULT true,
    is_pf_wage         boolean NOT NULL DEFAULT false,
    is_esi_wage        boolean NOT NULL DEFAULT false,
    is_pt_wage         boolean NOT NULL DEFAULT true,
    rounding_mode      text CHECK (rounding_mode IN ('NEAREST_RUPEE', 'ROUND_UP', 'ROUND_DOWN', 'EXACT_2_DECIMALS')),
    display_order      integer NOT NULL DEFAULT 100,
    is_system          boolean NOT NULL DEFAULT false,   -- engine-owned lines (PF_EE, TDS ...) cannot be deleted
    is_active          boolean NOT NULL DEFAULT true,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    UNIQUE (company_id, code),
    CHECK ((calculation_type IN ('FORMULA', 'PERCENTAGE_OF_HEAD')) = (formula_expression IS NOT NULL))
);

-- ---------------------------------------------------------------------------
-- Employee payroll profile (statutory identifiers and bank details)
-- ---------------------------------------------------------------------------
CREATE TABLE employee_payroll_profiles (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id       uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id      uuid NOT NULL,
    pan              text CHECK (pan IS NULL OR pan ~ '^[A-Z]{5}[0-9]{4}[A-Z]$'),
    uan              text CHECK (uan IS NULL OR uan ~ '^[0-9]{12}$'),
    esic_no          text CHECK (esic_no IS NULL OR esic_no ~ '^[0-9]{10,17}$'),
    state_code       char(2),                         -- GST state code of the work location; NULL = company's
    bank_name        text,
    bank_account_enc text,                            -- AES-GCM (FIELD_ENCRYPTION_KEY)
    bank_account_last4 text,
    ifsc             text CHECK (ifsc IS NULL OR ifsc ~ '^[A-Z]{4}0[A-Z0-9]{6}$'),
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id),
    UNIQUE (company_id, employee_id)
);

-- ---------------------------------------------------------------------------
-- Effective-dated salary structures
-- ---------------------------------------------------------------------------
CREATE TABLE employee_salary_structures (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id          uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id         uuid NOT NULL,
    effective_from      date NOT NULL,
    effective_to        date,
    annual_ctc_paise    bigint NOT NULL CHECK (annual_ctc_paise >= 0),
    monthly_gross_paise bigint NOT NULL CHECK (monthly_gross_paise >= 0),
    monthly_net_paise   bigint NOT NULL,
    note                text,
    is_active           boolean NOT NULL DEFAULT true,
    created_by          uuid,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id),
    UNIQUE (company_id, id),
    CHECK (effective_to IS NULL OR effective_to >= effective_from)
);
CREATE UNIQUE INDEX salary_structures_open_uq ON employee_salary_structures (employee_id) WHERE effective_to IS NULL AND is_active;
CREATE UNIQUE INDEX salary_structures_from_uq ON employee_salary_structures (employee_id, effective_from) WHERE is_active;
CREATE INDEX salary_structures_emp_idx ON employee_salary_structures (company_id, employee_id, effective_from DESC);

CREATE TABLE employee_salary_components (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id       uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    structure_id     uuid NOT NULL,
    salary_head_id   uuid NOT NULL,
    amount_paise     bigint NOT NULL DEFAULT 0 CHECK (amount_paise >= 0),   -- FIXED heads; computed value for others
    formula_override text,
    FOREIGN KEY (company_id, structure_id)   REFERENCES employee_salary_structures (company_id, id) ON DELETE CASCADE,
    FOREIGN KEY (company_id, salary_head_id) REFERENCES salary_heads (company_id, id),
    UNIQUE (structure_id, salary_head_id)
);

-- ---------------------------------------------------------------------------
-- Statutory masters (effective-dated, state/area scoped) and income-tax slabs
-- ---------------------------------------------------------------------------
CREATE TABLE statutory_configs (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id     uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    config_type    text NOT NULL CHECK (config_type IN ('EPF', 'ESIC', 'PT', 'LWF', 'BONUS')),
    state_code     text NOT NULL DEFAULT 'ALL' CHECK (state_code ~ '^(ALL|[0-9]{2})$'),
    area_code      text NOT NULL DEFAULT '' CHECK (length(area_code) <= 20),
    effective_from date NOT NULL,
    effective_to   date,
    rules_json     jsonb NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    UNIQUE (company_id, config_type, state_code, area_code, effective_from),
    CHECK (effective_to IS NULL OR effective_to >= effective_from)
);

CREATE TABLE tax_regime_params (
    id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id            uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    financial_year        text NOT NULL CHECK (financial_year ~ '^[0-9]{4}-[0-9]{2}$'),
    regime                text NOT NULL CHECK (regime IN ('NEW', 'OLD')),
    std_deduction_paise   bigint NOT NULL CHECK (std_deduction_paise >= 0),
    rebate_limit_paise    bigint NOT NULL DEFAULT 0,
    rebate_max_paise      bigint NOT NULL DEFAULT 0,
    marginal_relief       boolean NOT NULL DEFAULT false,
    cess_bp               integer NOT NULL DEFAULT 400,
    updated_at            timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, financial_year, regime)
);

CREATE TABLE tax_slabs (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id     uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    financial_year text NOT NULL CHECK (financial_year ~ '^[0-9]{4}-[0-9]{2}$'),
    regime         text NOT NULL CHECK (regime IN ('NEW', 'OLD')),
    from_paise     bigint NOT NULL CHECK (from_paise >= 0),
    to_paise       bigint,
    rate_bp        integer NOT NULL CHECK (rate_bp BETWEEN 0 AND 10000),
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    CHECK (to_paise IS NULL OR to_paise > from_paise),
    UNIQUE (company_id, financial_year, regime, from_paise)
);

-- ---------------------------------------------------------------------------
-- TDS declarations
-- ---------------------------------------------------------------------------
CREATE TABLE employee_tax_declarations (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id          uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id         uuid NOT NULL,
    financial_year      text NOT NULL CHECK (financial_year ~ '^[0-9]{4}-[0-9]{2}$'),
    regime              text NOT NULL CHECK (regime IN ('NEW', 'OLD')),
    declarations_json   jsonb NOT NULL DEFAULT '{}',
    verified_json       jsonb NOT NULL DEFAULT '{}',
    declared_total_paise bigint NOT NULL DEFAULT 0 CHECK (declared_total_paise >= 0),
    verified_total_paise bigint NOT NULL DEFAULT 0 CHECK (verified_total_paise >= 0),
    verification_status text NOT NULL DEFAULT 'PENDING' CHECK (verification_status IN ('PENDING', 'VERIFIED', 'REJECTED')),
    remarks             text,
    verified_by         uuid,
    verified_at         timestamptz,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id),
    UNIQUE (company_id, id),
    UNIQUE (company_id, employee_id, financial_year)
);
CREATE INDEX tax_decl_status_idx ON employee_tax_declarations (company_id, verification_status, updated_at DESC);

-- ---------------------------------------------------------------------------
-- Runs
-- ---------------------------------------------------------------------------
CREATE TABLE payroll_runs (
    id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id             uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    pay_month              smallint NOT NULL CHECK (pay_month BETWEEN 1 AND 12),
    pay_year               smallint NOT NULL CHECK (pay_year BETWEEN 2000 AND 2200),
    cutoff_start_date      date NOT NULL,
    cutoff_end_date        date NOT NULL,
    status                 text NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT', 'PROCESSED', 'LOCKED', 'PAID')),
    total_employees        integer NOT NULL DEFAULT 0,
    total_gross_paise      bigint NOT NULL DEFAULT 0,
    total_deductions_paise bigint NOT NULL DEFAULT 0,
    total_net_paise        bigint NOT NULL DEFAULT 0,
    settings_json          jsonb NOT NULL DEFAULT '{}',   -- frozen settings used for the run
    processed_by           uuid,
    processed_at           timestamptz,
    locked_by              uuid,
    locked_at              timestamptz,
    paid_at                timestamptz,
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    UNIQUE (company_id, pay_month, pay_year),
    CHECK (cutoff_end_date >= cutoff_start_date)
);

CREATE TABLE payroll_items (
    id                      uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id              uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    run_id                  uuid NOT NULL,
    employee_id             uuid NOT NULL,
    paid_days               numeric(5,1) NOT NULL,
    lop_days                numeric(5,1) NOT NULL DEFAULT 0,
    overtime_minutes        integer NOT NULL DEFAULT 0,
    basis_days              smallint NOT NULL,
    gross_paise             bigint NOT NULL,
    taxable_gross_paise     bigint NOT NULL DEFAULT 0,
    total_deductions_paise  bigint NOT NULL,
    net_paise               bigint NOT NULL,
    tds_paise               bigint NOT NULL DEFAULT 0,
    employer_cost_paise     bigint NOT NULL DEFAULT 0,
    snapshot                jsonb NOT NULL DEFAULT '{}',  -- employee/company facts frozen for the payslip
    payslip_minio_key       text,
    status                  text NOT NULL DEFAULT 'CALCULATED' CHECK (status IN ('CALCULATED', 'FINAL', 'HELD')),
    created_at              timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, run_id)      REFERENCES payroll_runs (company_id, id) ON DELETE CASCADE,
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id),
    UNIQUE (company_id, id),
    UNIQUE (run_id, employee_id)
);
CREATE INDEX payroll_items_emp_idx ON payroll_items (company_id, employee_id, created_at DESC);

CREATE TABLE payroll_item_lines (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id    uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    item_id       uuid NOT NULL,
    head_code     text NOT NULL,
    head_name     text NOT NULL,
    head_type     text NOT NULL CHECK (head_type IN ('EARNING', 'DEDUCTION', 'EMPLOYER_CONTRIBUTION')),
    amount_paise  bigint NOT NULL,
    note          text,
    display_order integer NOT NULL DEFAULT 100,
    FOREIGN KEY (company_id, item_id) REFERENCES payroll_items (company_id, id) ON DELETE CASCADE
);
CREATE INDEX payroll_lines_item_idx ON payroll_item_lines (item_id, display_order);

-- ---------------------------------------------------------------------------
-- Arrears queue
-- ---------------------------------------------------------------------------
CREATE TABLE payroll_arrears (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id     uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id    uuid NOT NULL,
    kind           text NOT NULL CHECK (kind IN ('REVISION', 'ATTENDANCE', 'MANUAL')),
    source_month   smallint NOT NULL CHECK (source_month BETWEEN 1 AND 12),
    source_year    smallint NOT NULL,
    reason         text NOT NULL CHECK (length(reason) BETWEEN 3 AND 300),
    lop_delta      numeric(5,2) NOT NULL DEFAULT 0,       -- ATTENDANCE: +more LOP days / -LOP reversed
    delta_paise    bigint NOT NULL DEFAULT 0,             -- +pay / -recovery; ATTENDANCE rows are priced when applied
    status         text NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'APPLIED', 'CANCELLED')),
    applied_run_id uuid,
    created_by     uuid,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, employee_id)    REFERENCES employees (company_id, id),
    FOREIGN KEY (company_id, applied_run_id) REFERENCES payroll_runs (company_id, id),
    CHECK ((status = 'APPLIED') <= (applied_run_id IS NOT NULL))
);
CREATE INDEX payroll_arrears_pending_idx ON payroll_arrears (company_id, employee_id) WHERE status = 'PENDING';

-- ---------------------------------------------------------------------------
-- Attendance cut-off lock: once a run is PROCESSED/LOCKED/PAID, a later change to a day
-- inside its cut-off window is not lost and does not rewrite history; the LOP delta is
-- queued in payroll_arrears for the next open cycle.
-- ---------------------------------------------------------------------------
CREATE FUNCTION payroll_att_lop(s text) RETURNS numeric LANGUAGE sql IMMUTABLE AS $$
    SELECT CASE s WHEN 'ABSENT' THEN 1 WHEN 'AUTO_ABSENT' THEN 1 WHEN 'HALF_DAY' THEN 0.5 ELSE 0 END::numeric
$$;

CREATE FUNCTION payroll_queue_late_attendance() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public AS $$
DECLARE r payroll_runs; old_lop numeric; new_lop numeric;
BEGIN
    SELECT * INTO r FROM payroll_runs
     WHERE company_id = NEW.company_id AND status IN ('PROCESSED', 'LOCKED', 'PAID')
       AND NEW.business_date BETWEEN cutoff_start_date AND cutoff_end_date
     LIMIT 1;
    IF NOT FOUND THEN RETURN NEW; END IF;
    IF TG_OP = 'INSERT' THEN
        -- a missing working day was counted as LOP; holidays were not
        IF EXISTS (SELECT 1 FROM holidays h WHERE h.company_id = NEW.company_id AND h.holiday_date = NEW.business_date) THEN RETURN NEW; END IF;
        old_lop := 1;
    ELSE
        old_lop := payroll_att_lop(OLD.status::text);
    END IF;
    new_lop := payroll_att_lop(NEW.status::text);
    IF new_lop <> old_lop THEN
        INSERT INTO payroll_arrears (company_id, employee_id, kind, source_month, source_year, reason, lop_delta)
        VALUES (NEW.company_id, NEW.employee_id, 'ATTENDANCE', r.pay_month, r.pay_year,
                'Attendance changed after cut-off for ' || NEW.business_date, new_lop - old_lop);
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER att_daily_payroll_lock AFTER INSERT OR UPDATE OF status ON att_daily
    FOR EACH ROW EXECUTE FUNCTION payroll_queue_late_attendance();

-- ---------------------------------------------------------------------------
-- RLS, grants, touch triggers
-- ---------------------------------------------------------------------------
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['payroll_settings','salary_heads','employee_payroll_profiles','employee_salary_structures','employee_salary_components',
        'statutory_configs','tax_regime_params','tax_slabs','employee_tax_declarations','payroll_runs','payroll_items','payroll_item_lines','payroll_arrears'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY %I ON %I USING (app_is_platform() OR company_id = app_company_id()) WITH CHECK (app_is_platform() OR company_id = app_company_id())', t || '_tenant', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO hrms_app', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['payroll_settings','salary_heads','employee_payroll_profiles','employee_salary_structures','statutory_configs','tax_regime_params','tax_slabs',
        'employee_tax_declarations','payroll_runs','payroll_arrears'] LOOP
        EXECUTE format('CREATE TRIGGER %I BEFORE UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION touch_updated_at()', t || '_touch', t);
    END LOOP;
END
$$;

-- ---------------------------------------------------------------------------
-- Permissions
-- ---------------------------------------------------------------------------
INSERT INTO permissions (code, description) VALUES
    ('payroll.settings.manage',   'View and change payroll settings and statutory/tax masters'),
    ('payroll.heads.manage',      'Manage salary heads and formulas'),
    ('payroll.structures.manage', 'Fix and revise employee salary structures'),
    ('payroll.runs.process',      'Preview, create and process payroll runs and download reports'),
    ('payroll.runs.lock',         'Lock payroll runs and mark them paid'),
    ('payroll.tds.verify',        'Verify employee tax declarations'),
    ('payroll.self.view',         'View own salary structure, payslips and submit tax declarations');
INSERT INTO role_permissions (role, permission_code)
SELECT 'COMPANY_ADMIN', c FROM unnest(ARRAY['payroll.settings.manage','payroll.heads.manage','payroll.structures.manage','payroll.runs.process','payroll.runs.lock','payroll.tds.verify']) c;
INSERT INTO role_permissions (role, permission_code) VALUES
    ('SUPERVISOR', 'payroll.self.view'), ('EMPLOYEE', 'payroll.self.view');

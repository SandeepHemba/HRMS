-- payroll 000003_fnf_insurance.up.sql
-- Full-and-final settlement (D9) and the INSURANCE_DED salary head for group-insurance premiums.

-- Insurance premium head for companies whose payroll was already initialised.
INSERT INTO salary_heads (company_id, code, name, head_type, calculation_type, is_taxable, is_pf_wage, is_esi_wage, is_pt_wage, display_order, is_system)
SELECT company_id, 'INSURANCE_DED', 'Insurance Premium', 'DEDUCTION', 'STATUTORY', false, false, false, false, 145, true
FROM payroll_settings
ON CONFLICT DO NOTHING;

-- Required notice period per designation (days). A designation without a row uses 30 days.
CREATE TABLE fnf_notice_policies (
    id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id           uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    designation_id       uuid NOT NULL,
    required_notice_days integer NOT NULL CHECK (required_notice_days BETWEEN 0 AND 365),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, designation_id),
    FOREIGN KEY (company_id, designation_id) REFERENCES designations (company_id, id)
);

-- Leave types that are paid out on exit, and the most days that can be encashed. No row = not encashable.
CREATE TABLE fnf_encashment_rules (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id          uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    leave_type_id       uuid NOT NULL,
    max_encashable_days numeric(5,1) NOT NULL CHECK (max_encashable_days > 0 AND max_encashable_days <= 366),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, leave_type_id),
    FOREIGN KEY (company_id, leave_type_id) REFERENCES leave_types (company_id, id)
);

CREATE TABLE fnf_settlements (
    id                       uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id               uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id              uuid NOT NULL,
    status                   text NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT', 'APPROVED', 'SETTLED')),
    last_working_day         date NOT NULL,
    exit_reason              text NOT NULL CHECK (length(exit_reason) BETWEEN 5 AND 500),
    encashment_basis         text NOT NULL DEFAULT 'BASIC_26' CHECK (encashment_basis IN ('BASIC_26', 'GROSS_30')),
    monthly_gross_paise      bigint NOT NULL DEFAULT 0,
    monthly_basic_da_paise   bigint NOT NULL DEFAULT 0,
    required_notice_days     integer NOT NULL DEFAULT 0,
    notice_served_days       integer NOT NULL DEFAULT 0,
    notice_shortfall_days    integer NOT NULL DEFAULT 0,
    notice_recovery_paise    bigint NOT NULL DEFAULT 0 CHECK (notice_recovery_paise >= 0),
    completed_years          integer NOT NULL DEFAULT 0,
    gratuity_eligible        boolean NOT NULL DEFAULT false,
    gratuity_paise           bigint NOT NULL DEFAULT 0 CHECK (gratuity_paise >= 0),
    leave_encashment_days    numeric(6,2) NOT NULL DEFAULT 0,
    leave_encashment_paise   bigint NOT NULL DEFAULT 0 CHECK (leave_encashment_paise >= 0),
    loan_recovery_paise      bigint NOT NULL DEFAULT 0 CHECK (loan_recovery_paise >= 0),
    advance_recovery_paise   bigint NOT NULL DEFAULT 0 CHECK (advance_recovery_paise >= 0),
    uniform_recovery_paise   bigint NOT NULL DEFAULT 0 CHECK (uniform_recovery_paise >= 0),
    manual_adjustment_paise  bigint NOT NULL DEFAULT 0,
    manual_adjustment_reason text NOT NULL DEFAULT '',
    total_earnings_paise     bigint NOT NULL DEFAULT 0,
    total_recoveries_paise   bigint NOT NULL DEFAULT 0,
    net_payable_paise        bigint NOT NULL DEFAULT 0,   -- negative = the employee owes the company
    breakdown_json           jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_by               uuid,
    approved_by              uuid,
    approved_at              timestamptz,
    settled_by               uuid,
    settled_at               timestamptz,
    settlement_pdf_minio_key text,
    created_at               timestamptz NOT NULL DEFAULT now(),
    updated_at               timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id),
    CHECK (manual_adjustment_paise = 0 OR length(trim(manual_adjustment_reason)) >= 5),
    CHECK ((status = 'SETTLED') = (settled_at IS NOT NULL))
);
-- One settlement per employee: a draft or approved one blocks a second, and a settled one ends the file.
CREATE UNIQUE INDEX fnf_one_per_employee ON fnf_settlements (company_id, employee_id);
CREATE INDEX fnf_status_idx ON fnf_settlements (company_id, status, created_at DESC);

-- A settled F&F is the legal record of the exit: it can no longer be changed or deleted.
CREATE FUNCTION fnf_settled_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.status = 'SETTLED' THEN
        RAISE EXCEPTION 'a settled full-and-final record is immutable' USING ERRCODE = 'restrict_violation';
    END IF;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER fnf_settled_lock BEFORE UPDATE OR DELETE ON fnf_settlements FOR EACH ROW EXECUTE FUNCTION fnf_settled_immutable();

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['fnf_notice_policies','fnf_encashment_rules','fnf_settlements'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY %I ON %I USING (app_is_platform() OR company_id = app_company_id()) WITH CHECK (app_is_platform() OR company_id = app_company_id())', t || '_tenant', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO hrms_app', t);
    END LOOP;
    EXECUTE 'CREATE TRIGGER fnf_settlements_touch BEFORE UPDATE ON fnf_settlements FOR EACH ROW EXECUTE FUNCTION touch_updated_at()';
END
$$;

INSERT INTO permissions (code, description) VALUES ('fnf.manage', 'Calculate, approve and settle full-and-final settlements');
INSERT INTO role_permissions (role, permission_code) VALUES ('COMPANY_ADMIN', 'fnf.manage');

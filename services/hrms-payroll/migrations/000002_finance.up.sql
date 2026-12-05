-- payroll 000002_finance.up.sql
-- Loans and salary advances (with EMI schedules recovered through payroll), expense and travel
-- claims, and program advances. Money is BIGINT paise. Every table is tenant-scoped with FORCE RLS.

CREATE TABLE loan_advance_heads (
    id                      uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id              uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    code                    text NOT NULL CHECK (code ~ '^[A-Z][A-Z0-9_]{0,19}$'),
    name                    text NOT NULL,
    category                text NOT NULL CHECK (category IN ('LOAN', 'SALARY_ADVANCE')),
    max_amount_paise        bigint NOT NULL CHECK (max_amount_paise > 0),
    max_tenure_months       smallint NOT NULL CHECK (max_tenure_months BETWEEN 1 AND 120),
    annual_interest_rate_bps integer NOT NULL DEFAULT 0 CHECK (annual_interest_rate_bps BETWEEN 0 AND 6000),
    interest_method         text NOT NULL DEFAULT 'REDUCING' CHECK (interest_method IN ('FLAT', 'REDUCING')),
    min_service_months      smallint NOT NULL DEFAULT 0 CHECK (min_service_months >= 0),
    is_active               boolean NOT NULL DEFAULT true,
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, code),
    UNIQUE (company_id, id)
);

CREATE TABLE employee_loans (
    id                       uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id               uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id              uuid NOT NULL,
    head_id                  uuid NOT NULL,
    requested_paise          bigint NOT NULL CHECK (requested_paise > 0),
    principal_paise          bigint NOT NULL CHECK (principal_paise > 0),
    interest_rate_bps        integer NOT NULL DEFAULT 0,
    interest_method          text NOT NULL DEFAULT 'REDUCING' CHECK (interest_method IN ('FLAT', 'REDUCING')),
    tenure_months            smallint NOT NULL CHECK (tenure_months BETWEEN 1 AND 120),
    emi_amount_paise         bigint NOT NULL DEFAULT 0,
    total_payable_paise      bigint NOT NULL DEFAULT 0,
    outstanding_paise        bigint NOT NULL DEFAULT 0 CHECK (outstanding_paise >= 0),
    disbursement_date        date,
    start_deduction_month    smallint CHECK (start_deduction_month BETWEEN 1 AND 12),
    start_deduction_year     smallint,
    reason                   text,
    status                   text NOT NULL CHECK (status IN ('PENDING_SUPERVISOR', 'PENDING_ADMIN', 'APPROVED', 'DISBURSED', 'CLOSED', 'REJECTED')),
    supervisor_reviewed_by   uuid,
    supervisor_reviewed_at   timestamptz,
    supervisor_notes         text,
    admin_reviewed_by        uuid,
    admin_reviewed_at        timestamptz,
    admin_notes              text,
    closed_at                timestamptz,
    created_at               timestamptz NOT NULL DEFAULT now(),
    updated_at               timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id),
    FOREIGN KEY (company_id, head_id) REFERENCES loan_advance_heads (company_id, id),
    UNIQUE (company_id, id)
);
CREATE INDEX employee_loans_emp_idx ON employee_loans (company_id, employee_id, status);

CREATE TABLE loan_repayment_schedule (
    id                       uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id               uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    loan_id                  uuid NOT NULL,
    employee_id              uuid NOT NULL,
    installment_no           smallint NOT NULL,
    due_month                smallint NOT NULL CHECK (due_month BETWEEN 1 AND 12),
    due_year                 smallint NOT NULL,
    principal_component_paise bigint NOT NULL CHECK (principal_component_paise >= 0),
    interest_component_paise bigint NOT NULL CHECK (interest_component_paise >= 0),
    emi_paise                bigint NOT NULL CHECK (emi_paise > 0),
    paid_paise               bigint NOT NULL DEFAULT 0 CHECK (paid_paise >= 0 AND paid_paise <= emi_paise),
    reserved_paise           bigint NOT NULL DEFAULT 0 CHECK (reserved_paise >= 0 AND paid_paise + reserved_paise <= emi_paise),
    status                   text NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'DEDUCTED', 'SKIPPED', 'PREPAID')),
    payroll_run_id           uuid,
    created_at               timestamptz NOT NULL DEFAULT now(),
    updated_at               timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, loan_id) REFERENCES employee_loans (company_id, id) ON DELETE CASCADE,
    UNIQUE (loan_id, installment_no)
);
CREATE INDEX loan_schedule_due_idx ON loan_repayment_schedule (company_id, status, due_year, due_month);

-- Amounts payroll recovers from salary that are not loan instalments (unspent program advances).
CREATE TABLE finance_recoveries (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id       uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id      uuid NOT NULL,
    source_type      text NOT NULL CHECK (source_type IN ('PROGRAM_ADVANCE')),
    source_id        uuid NOT NULL,
    amount_paise     bigint NOT NULL CHECK (amount_paise > 0),
    recovered_paise  bigint NOT NULL DEFAULT 0 CHECK (recovered_paise >= 0 AND recovered_paise <= amount_paise),
    reserved_paise   bigint NOT NULL DEFAULT 0 CHECK (reserved_paise >= 0 AND recovered_paise + reserved_paise <= amount_paise),
    status           text NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'DEDUCTED', 'WAIVED')),
    payroll_run_id   uuid,
    note             text,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id)
);

CREATE TABLE expense_heads (
    id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id             uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    code                   text NOT NULL CHECK (code ~ '^[A-Z][A-Z0-9_]{0,19}$'),
    name                   text NOT NULL,
    expense_type           text NOT NULL CHECK (expense_type IN ('GENERAL_REIMBURSEMENT', 'TRAVEL_ACTUAL', 'TRAVEL_PER_KM', 'TRAVEL_FIXED_ALLOWANCE', 'FOOD', 'MATERIAL_PURCHASE')),
    rate_per_km_paise      bigint NOT NULL DEFAULT 0 CHECK (rate_per_km_paise >= 0),
    fixed_allowance_paise  bigint NOT NULL DEFAULT 0 CHECK (fixed_allowance_paise >= 0),
    max_limit_paise        bigint NOT NULL DEFAULT 0 CHECK (max_limit_paise >= 0),
    requires_receipt       boolean NOT NULL DEFAULT false,
    is_active              boolean NOT NULL DEFAULT true,
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, code),
    UNIQUE (company_id, id),
    CHECK (expense_type <> 'TRAVEL_PER_KM' OR rate_per_km_paise > 0),
    CHECK (expense_type <> 'TRAVEL_FIXED_ALLOWANCE' OR fixed_allowance_paise > 0)
);

CREATE TABLE program_advances (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id          uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id         uuid NOT NULL,
    program_name        text NOT NULL,
    purpose             text,
    requested_paise     bigint NOT NULL CHECK (requested_paise > 0),
    approved_paise      bigint NOT NULL DEFAULT 0 CHECK (approved_paise >= 0),
    adjusted_paise      bigint NOT NULL DEFAULT 0 CHECK (adjusted_paise >= 0),
    balance_paise       bigint NOT NULL DEFAULT 0 CHECK (balance_paise >= 0),
    status              text NOT NULL CHECK (status IN ('PENDING_SUPERVISOR', 'PENDING_ADMIN', 'DISBURSED', 'PARTIALLY_ADJUSTED', 'SETTLED', 'REJECTED')),
    settlement_mode     text CHECK (settlement_mode IN ('REFUND', 'PAYROLL')),
    disbursed_at        date,
    payment_ref         text,
    supervisor_reviewed_by uuid, supervisor_reviewed_at timestamptz, supervisor_notes text,
    admin_reviewed_by   uuid, admin_reviewed_at timestamptz, admin_notes text,
    settled_at          timestamptz,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id),
    UNIQUE (company_id, id)
);
CREATE INDEX program_advances_emp_idx ON program_advances (company_id, employee_id, status);

CREATE TABLE expense_claims (
    id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id           uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id          uuid NOT NULL,
    claim_no             integer NOT NULL,
    title                text NOT NULL,
    program_advance_id   uuid,
    status               text NOT NULL CHECK (status IN ('DRAFT', 'PENDING_SUPERVISOR', 'PENDING_ADMIN', 'APPROVED', 'REIMBURSED', 'SETTLED', 'REJECTED')),
    total_claimed_paise  bigint NOT NULL DEFAULT 0,
    total_approved_paise bigint NOT NULL DEFAULT 0,
    advance_adjusted_paise bigint NOT NULL DEFAULT 0,
    net_payable_paise    bigint NOT NULL DEFAULT 0,
    payment_ref          text,
    reimbursed_at        timestamptz,
    supervisor_reviewed_by uuid, supervisor_reviewed_at timestamptz, supervisor_notes text,
    admin_reviewed_by    uuid, admin_reviewed_at timestamptz, admin_notes text,
    submitted_at         timestamptz,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id),
    FOREIGN KEY (company_id, program_advance_id) REFERENCES program_advances (company_id, id),
    UNIQUE (company_id, claim_no),
    UNIQUE (company_id, id)
);
CREATE INDEX expense_claims_emp_idx ON expense_claims (company_id, employee_id, status);

CREATE TABLE expense_claim_lines (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id         uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    claim_id           uuid NOT NULL,
    expense_head_id    uuid NOT NULL,
    expense_date       date NOT NULL,
    description        text,
    distance_km        numeric(8,2),
    claimed_paise      bigint NOT NULL CHECK (claimed_paise > 0),
    approved_paise     bigint NOT NULL DEFAULT 0 CHECK (approved_paise >= 0),
    receipt_minio_key  text,
    receipt_filename   text,
    created_at         timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, claim_id) REFERENCES expense_claims (company_id, id) ON DELETE CASCADE,
    FOREIGN KEY (company_id, expense_head_id) REFERENCES expense_heads (company_id, id),
    CHECK (approved_paise <= claimed_paise)
);
CREATE INDEX expense_lines_claim_idx ON expense_claim_lines (claim_id);

-- A recovery or instalment reserved by a draft payroll run is released when the run is regenerated.
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['loan_advance_heads','employee_loans','loan_repayment_schedule','finance_recoveries','expense_heads','program_advances','expense_claims','expense_claim_lines'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY %I ON %I USING (app_is_platform() OR company_id = app_company_id()) WITH CHECK (app_is_platform() OR company_id = app_company_id())', t || '_tenant', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO hrms_app', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['loan_advance_heads','employee_loans','loan_repayment_schedule','finance_recoveries','expense_heads','program_advances','expense_claims'] LOOP
        EXECUTE format('CREATE TRIGGER %I BEFORE UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION touch_updated_at()', t || '_touch', t);
    END LOOP;
END
$$;

INSERT INTO permissions (code, description) VALUES
    ('finance.heads.manage',     'Manage loan, advance and expense heads'),
    ('finance.loans.approve',    'Approve, disburse, skip, prepay and foreclose loans and advances'),
    ('finance.expenses.approve', 'Final approval and reimbursement of expense claims and program advances'),
    ('finance.team.review',      'Review loans, expenses and program advances of the direct team'),
    ('finance.self',             'Apply for loans, advances and expense claims and view own records');
INSERT INTO role_permissions (role, permission_code)
SELECT 'COMPANY_ADMIN', c FROM unnest(ARRAY['finance.heads.manage','finance.loans.approve','finance.expenses.approve']) c;
INSERT INTO role_permissions (role, permission_code) VALUES
    ('SUPERVISOR', 'finance.team.review'), ('SUPERVISOR', 'finance.self'), ('EMPLOYEE', 'finance.self');

-- operations 000002: GST masters, parties, vouchers and party ledger, replacement requests,
-- delivery confirmation and salary recoveries for chargeable uniform losses.

CREATE TABLE inv_gst_slabs (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 60),
    hsn_code   text CHECK (hsn_code IS NULL OR hsn_code ~ '^[0-9]{4,8}$'),
    rate_bps   integer NOT NULL CHECK (rate_bps BETWEEN 0 AND 4000),   -- 500 = 5.00%
    is_active  boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    UNIQUE (company_id, name)
);

ALTER TABLE inv_item_groups ADD COLUMN gst_slab_id uuid, ADD COLUMN hsn_code text CHECK (hsn_code IS NULL OR hsn_code ~ '^[0-9]{4,8}$'),
    ADD FOREIGN KEY (company_id, gst_slab_id) REFERENCES inv_gst_slabs (company_id, id);
ALTER TABLE inv_items ADD COLUMN gst_slab_id uuid,
    ADD FOREIGN KEY (company_id, gst_slab_id) REFERENCES inv_gst_slabs (company_id, id);

CREATE TABLE inv_parties (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id    uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    party_type    text NOT NULL CHECK (party_type IN ('SUPPLIER', 'EMPLOYEE')),
    employee_id   uuid,
    name          text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    gstin         text CHECK (gstin IS NULL OR gstin ~ '^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$'),
    state_code    char(2) NOT NULL CHECK (state_code ~ '^[0-9]{2}$'),
    contact_phone text,
    contact_email text,
    address       text,
    is_active     boolean NOT NULL DEFAULT true,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id),
    CHECK ((party_type = 'EMPLOYEE') = (employee_id IS NOT NULL)),
    CHECK (gstin IS NULL OR substr(gstin, 1, 2) = state_code)
);
CREATE UNIQUE INDEX inv_parties_employee_uq ON inv_parties (company_id, employee_id) WHERE employee_id IS NOT NULL;
CREATE UNIQUE INDEX inv_parties_gstin_uq ON inv_parties (company_id, gstin) WHERE gstin IS NOT NULL;

-- Sequential voucher numbers per company and type, handed out under the row lock of the UPSERT.
CREATE TABLE inv_voucher_counters (
    company_id   uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    voucher_type text NOT NULL,
    last_no      integer NOT NULL DEFAULT 0,
    PRIMARY KEY (company_id, voucher_type)
);

CREATE TABLE inv_vouchers (
    id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id           uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    voucher_type         text NOT NULL CHECK (voucher_type IN ('PURCHASE', 'SALE', 'ISSUE', 'RETURN', 'RECEIPT', 'PAYMENT', 'ADJUSTMENT')),
    voucher_no           integer NOT NULL,
    voucher_date         date NOT NULL,
    party_id             uuid,
    store_id             uuid,
    invoice_number       text,
    tax_type             text NOT NULL DEFAULT 'NONE' CHECK (tax_type IN ('NONE', 'INTRA', 'INTER')),
    place_of_supply      char(2),
    taxable_amount_paise bigint NOT NULL DEFAULT 0 CHECK (taxable_amount_paise >= 0),
    cgst_paise           bigint NOT NULL DEFAULT 0 CHECK (cgst_paise >= 0),
    sgst_paise           bigint NOT NULL DEFAULT 0 CHECK (sgst_paise >= 0),
    igst_paise           bigint NOT NULL DEFAULT 0 CHECK (igst_paise >= 0),
    total_amount_paise   bigint NOT NULL DEFAULT 0 CHECK (total_amount_paise >= 0),
    payment_mode         text,
    ref_voucher_id       uuid,
    notes                text,
    created_by           uuid,
    created_at           timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    UNIQUE (company_id, voucher_type, voucher_no),
    FOREIGN KEY (company_id, party_id) REFERENCES inv_parties (company_id, id),
    FOREIGN KEY (company_id, store_id) REFERENCES inv_stores (company_id, id),
    FOREIGN KEY (company_id, ref_voucher_id) REFERENCES inv_vouchers (company_id, id),
    CHECK (total_amount_paise = taxable_amount_paise + cgst_paise + sgst_paise + igst_paise OR voucher_type IN ('RECEIPT', 'PAYMENT'))
);
CREATE INDEX inv_vouchers_date_idx ON inv_vouchers (company_id, voucher_date DESC);
CREATE INDEX inv_vouchers_party_idx ON inv_vouchers (company_id, party_id, voucher_date);

CREATE TABLE inv_voucher_lines (
    id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id           uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    voucher_id           uuid NOT NULL,
    item_id              uuid NOT NULL,
    size                 text NOT NULL DEFAULT '',
    qty                  integer NOT NULL CHECK (qty > 0),
    rate_paise           bigint NOT NULL CHECK (rate_paise >= 0),
    taxable_amount_paise bigint NOT NULL CHECK (taxable_amount_paise >= 0),
    hsn_code             text,
    gst_rate_bps         integer NOT NULL DEFAULT 0,
    cgst_paise           bigint NOT NULL DEFAULT 0,
    sgst_paise           bigint NOT NULL DEFAULT 0,
    igst_paise           bigint NOT NULL DEFAULT 0,
    total_amount_paise   bigint NOT NULL,
    FOREIGN KEY (company_id, voucher_id) REFERENCES inv_vouchers (company_id, id),
    FOREIGN KEY (company_id, item_id) REFERENCES inv_items (company_id, id)
);
CREATE INDEX inv_voucher_lines_voucher_idx ON inv_voucher_lines (company_id, voucher_id);

-- Append-only party ledger. Suppliers: purchases credit (we owe), payments debit.
-- Employees: sales debit (they owe), receipts credit. Balance = debits - credits.
CREATE TABLE inv_party_ledger (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id   uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    party_id     uuid NOT NULL,
    voucher_id   uuid NOT NULL,
    entry_date   date NOT NULL,
    debit_paise  bigint NOT NULL DEFAULT 0 CHECK (debit_paise >= 0),
    credit_paise bigint NOT NULL DEFAULT 0 CHECK (credit_paise >= 0),
    narration    text,
    created_at   timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, party_id) REFERENCES inv_parties (company_id, id),
    FOREIGN KEY (company_id, voucher_id) REFERENCES inv_vouchers (company_id, id),
    CHECK ((debit_paise > 0) <> (credit_paise > 0))
);
CREATE INDEX inv_party_ledger_idx ON inv_party_ledger (company_id, party_id, entry_date);

ALTER TABLE inv_stock_ledger ADD COLUMN voucher_id uuid;
ALTER TABLE inv_stock_ledger ADD FOREIGN KEY (company_id, voucher_id) REFERENCES inv_vouchers (company_id, id);

ALTER TABLE inv_allocations ADD COLUMN confirmed_at timestamptz, ADD COLUMN confirmed_by uuid;

CREATE TABLE inv_replacement_requests (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id          uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id         uuid NOT NULL,
    allocation_id       uuid NOT NULL,
    item_id             uuid NOT NULL,
    qty                 integer NOT NULL DEFAULT 1 CHECK (qty BETWEEN 1 AND 100),
    requested_size      text NOT NULL DEFAULT '',
    reason              text NOT NULL CHECK (reason IN ('WORN_OUT', 'DAMAGED', 'LOST', 'SIZE_CHANGE')),
    employee_note       text,
    is_chargeable       boolean NOT NULL DEFAULT false,
    charge_amount_paise bigint NOT NULL DEFAULT 0 CHECK (charge_amount_paise >= 0),
    status              text NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'APPROVED', 'REJECTED', 'FULFILLED')),
    reviewed_by         uuid,
    reviewed_at         timestamptz,
    review_notes        text,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id),
    FOREIGN KEY (company_id, allocation_id) REFERENCES inv_allocations (company_id, id),
    FOREIGN KEY (company_id, item_id) REFERENCES inv_items (company_id, id)
);
CREATE INDEX inv_replacement_status_idx ON inv_replacement_requests (company_id, status, created_at DESC);

-- hrms-payroll reads these and updates reserved/recovered amounts while it runs a pay cycle.
CREATE TABLE inv_salary_recoveries (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id     uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id    uuid NOT NULL,
    source_type    text NOT NULL CHECK (source_type IN ('SCRAP_RETURN', 'CHARGEABLE_REPLACEMENT')),
    source_id      uuid NOT NULL,
    amount_paise   bigint NOT NULL CHECK (amount_paise > 0),
    recovered_paise bigint NOT NULL DEFAULT 0 CHECK (recovered_paise >= 0),
    reserved_paise bigint NOT NULL DEFAULT 0 CHECK (reserved_paise >= 0),
    status         text NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'DEDUCTED', 'WAIVED')),
    payroll_run_id uuid,
    note           text,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id),
    CHECK (recovered_paise + reserved_paise <= amount_paise)
);
CREATE INDEX inv_recoveries_pending_idx ON inv_salary_recoveries (company_id, employee_id) WHERE status = 'PENDING';

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['inv_gst_slabs','inv_parties','inv_voucher_counters','inv_vouchers','inv_voucher_lines','inv_party_ledger','inv_replacement_requests','inv_salary_recoveries'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY %I ON %I USING (app_is_platform() OR company_id = app_company_id()) WITH CHECK (app_is_platform() OR company_id = app_company_id())', t || '_tenant', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO hrms_app', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['inv_gst_slabs','inv_parties','inv_replacement_requests','inv_salary_recoveries'] LOOP
        EXECUTE format('CREATE TRIGGER %I BEFORE UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION touch_updated_at()', t || '_touch', t);
    END LOOP;
END
$$;

CREATE TRIGGER inv_party_ledger_no_change BEFORE UPDATE OR DELETE ON inv_party_ledger FOR EACH ROW EXECUTE FUNCTION inv_ledger_immutable();
CREATE TRIGGER inv_vouchers_no_change BEFORE UPDATE OR DELETE ON inv_vouchers FOR EACH ROW EXECUTE FUNCTION inv_ledger_immutable();
CREATE TRIGGER inv_voucher_lines_no_change BEFORE UPDATE OR DELETE ON inv_voucher_lines FOR EACH ROW EXECUTE FUNCTION inv_ledger_immutable();

INSERT INTO permissions (code, description) VALUES
    ('inventory.vouchers.manage', 'Post inventory vouchers and manage suppliers, GST slabs and recoveries'),
    ('inventory.reports.view',    'View and export inventory statements and GST registers'),
    ('inventory.requests.review', 'Review employee uniform replacement requests');
INSERT INTO role_permissions (role, permission_code) VALUES
    ('COMPANY_ADMIN', 'inventory.vouchers.manage'), ('COMPANY_ADMIN', 'inventory.reports.view'), ('COMPANY_ADMIN', 'inventory.requests.review');

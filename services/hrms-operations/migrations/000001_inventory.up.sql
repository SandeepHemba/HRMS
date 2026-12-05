-- operations 000001_inventory.up.sql
-- Uniform and inventory core: item masters, stores, an append-only stock ledger with a
-- non-negative balance, designation entitlements and employee allocations.
-- Every table is tenant-scoped with FORCE RLS.

CREATE TABLE inv_item_groups (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    code       text NOT NULL CHECK (code ~ '^[A-Z][A-Z0-9_]{0,19}$'),
    name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    is_active  boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    UNIQUE (company_id, code)
);

CREATE TABLE inv_items (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id       uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    group_id         uuid,
    code             text NOT NULL CHECK (code ~ '^[A-Z][A-Z0-9_-]{0,29}$'),
    name             text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    item_type        text NOT NULL DEFAULT 'UNIFORM' CHECK (item_type IN ('UNIFORM', 'ACCESSORY', 'PPE', 'OTHER')),
    uom              text NOT NULL DEFAULT 'PCS' CHECK (length(uom) BETWEEN 1 AND 10),
    hsn_code         text CHECK (hsn_code IS NULL OR hsn_code ~ '^[0-9]{4,8}$'),
    size_applicable  boolean NOT NULL DEFAULT false,
    sizes            text[] NOT NULL DEFAULT '{}',
    unit_cost_paise  bigint NOT NULL DEFAULT 0 CHECK (unit_cost_paise >= 0),
    reorder_level    integer NOT NULL DEFAULT 0 CHECK (reorder_level >= 0),
    is_active        boolean NOT NULL DEFAULT true,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    UNIQUE (company_id, code),
    FOREIGN KEY (company_id, group_id) REFERENCES inv_item_groups (company_id, id),
    CHECK (size_applicable OR cardinality(sizes) = 0)
);

CREATE TABLE inv_stores (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id  uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    code        text NOT NULL CHECK (code ~ '^[A-Z][A-Z0-9_-]{0,19}$'),
    name        text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    location_id uuid,
    is_active   boolean NOT NULL DEFAULT true,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    UNIQUE (company_id, code),
    FOREIGN KEY (company_id, location_id) REFERENCES locations (company_id, id)
);

-- Quantity on hand per store, item and size ('' for items without sizes).
CREATE TABLE inv_stock_balance (
    company_id uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    store_id   uuid NOT NULL,
    item_id    uuid NOT NULL,
    size       text NOT NULL DEFAULT '',
    qty        integer NOT NULL DEFAULT 0 CHECK (qty >= 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (company_id, store_id, item_id, size),
    FOREIGN KEY (company_id, store_id) REFERENCES inv_stores (company_id, id),
    FOREIGN KEY (company_id, item_id) REFERENCES inv_items (company_id, id)
);

-- Append-only: every stock movement is a signed row; balances can be rebuilt from it.
CREATE TABLE inv_stock_ledger (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id      uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    store_id        uuid NOT NULL,
    item_id         uuid NOT NULL,
    size            text NOT NULL DEFAULT '',
    txn_type        text NOT NULL CHECK (txn_type IN ('RECEIPT', 'ISSUE', 'RETURN', 'ADJUSTMENT', 'DAMAGE')),
    qty             integer NOT NULL CHECK (qty <> 0),   -- signed: + into the store, - out of it
    unit_cost_paise bigint NOT NULL DEFAULT 0 CHECK (unit_cost_paise >= 0),
    txn_date        date NOT NULL,
    ref_type        text,
    ref_id          uuid,
    supplier        text,
    invoice_no      text,
    note            text,
    created_by      uuid,
    created_at      timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, store_id) REFERENCES inv_stores (company_id, id),
    FOREIGN KEY (company_id, item_id) REFERENCES inv_items (company_id, id)
);
CREATE INDEX inv_stock_ledger_item_idx ON inv_stock_ledger (company_id, item_id, txn_date DESC);
CREATE INDEX inv_stock_ledger_store_idx ON inv_stock_ledger (company_id, store_id, txn_date DESC);

CREATE FUNCTION inv_ledger_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'inv_stock_ledger is append-only' USING ERRCODE = 'integrity_constraint_violation';
END $$;
CREATE TRIGGER inv_stock_ledger_no_change BEFORE UPDATE OR DELETE ON inv_stock_ledger
    FOR EACH ROW EXECUTE FUNCTION inv_ledger_immutable();

-- What a designation is entitled to, and how often it is replaced.
CREATE TABLE inv_entitlements (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id     uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    designation_id uuid NOT NULL,
    item_id        uuid NOT NULL,
    qty            integer NOT NULL CHECK (qty BETWEEN 1 AND 100),
    cycle_days     integer NOT NULL DEFAULT 365 CHECK (cycle_days BETWEEN 1 AND 3650),
    created_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, designation_id, item_id),
    FOREIGN KEY (company_id, designation_id) REFERENCES designations (company_id, id),
    FOREIGN KEY (company_id, item_id) REFERENCES inv_items (company_id, id)
);

CREATE TABLE inv_employee_sizes (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id  uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id uuid NOT NULL,
    size_key    text NOT NULL CHECK (size_key ~ '^[A-Z][A-Z0-9_]{0,19}$'),   -- SHIRT, TROUSER, SHOE ...
    size        text NOT NULL CHECK (length(size) BETWEEN 1 AND 10),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, employee_id, size_key),
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id)
);

CREATE TABLE inv_allocations (
    id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id            uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id           uuid NOT NULL,
    item_id               uuid NOT NULL,
    store_id              uuid NOT NULL,
    size                  text NOT NULL DEFAULT '',
    qty                   integer NOT NULL CHECK (qty > 0),
    returned_qty          integer NOT NULL DEFAULT 0 CHECK (returned_qty >= 0),
    issue_date            date NOT NULL,
    next_replacement_date date,
    status                text NOT NULL DEFAULT 'ISSUED' CHECK (status IN ('ISSUED', 'RETURNED')),
    issued_by             uuid,
    note                  text,
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    CHECK (returned_qty <= qty),
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id),
    FOREIGN KEY (company_id, item_id) REFERENCES inv_items (company_id, id),
    FOREIGN KEY (company_id, store_id) REFERENCES inv_stores (company_id, id)
);
CREATE INDEX inv_allocations_emp_idx ON inv_allocations (company_id, employee_id, issue_date DESC);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['inv_item_groups','inv_items','inv_stores','inv_stock_balance','inv_stock_ledger','inv_entitlements','inv_employee_sizes','inv_allocations'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY %I ON %I USING (app_is_platform() OR company_id = app_company_id()) WITH CHECK (app_is_platform() OR company_id = app_company_id())', t || '_tenant', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO hrms_app', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['inv_item_groups','inv_items','inv_stores','inv_allocations'] LOOP
        EXECUTE format('CREATE TRIGGER %I BEFORE UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION touch_updated_at()', t || '_touch', t);
    END LOOP;
END
$$;

INSERT INTO permissions (code, description) VALUES
    ('inventory.manage', 'Manage item masters, stores, entitlements and stock'),
    ('inventory.issue',  'Issue and take back uniform items for employees'),
    ('inventory.self.view', 'View own uniform allocations and maintain own sizes');
INSERT INTO role_permissions (role, permission_code) VALUES
    ('COMPANY_ADMIN', 'inventory.manage'), ('COMPANY_ADMIN', 'inventory.issue'),
    ('SUPERVISOR', 'inventory.self.view'), ('EMPLOYEE', 'inventory.self.view');

-- Tax proof verification: one reviewable line per declared section, the files that support it, and the
-- company's actual-proof mode.
CREATE TABLE employee_tax_declaration_lines (
    company_id              uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    declaration_id          uuid NOT NULL,
    section                 text NOT NULL CHECK (section IN ('80C', '80D', 'HRA', '80CCD', 'OTHER')),
    declared_paise          bigint NOT NULL CHECK (declared_paise >= 0),        -- for HRA: the annual rent
    declared_eligible_paise bigint NOT NULL CHECK (declared_eligible_paise >= 0), -- for HRA: the exemption
    status                  text NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'APPROVED', 'REJECTED')),
    verified_paise          bigint CHECK (verified_paise >= 0),
    verified_eligible_paise bigint CHECK (verified_eligible_paise >= 0),
    reviewer_remarks        text,
    reviewed_by             uuid,
    reviewed_at             timestamptz,
    updated_at              timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (declaration_id, section),
    CHECK (status <> 'APPROVED' OR (verified_paise IS NOT NULL AND verified_eligible_paise IS NOT NULL)),
    FOREIGN KEY (company_id, declaration_id) REFERENCES employee_tax_declarations (company_id, id) ON DELETE CASCADE
);

CREATE TABLE employee_tax_proofs (
    id             uuid PRIMARY KEY,
    company_id     uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    declaration_id uuid NOT NULL,
    section        text NOT NULL CHECK (section IN ('80C', '80D', 'HRA', '80CCD', 'OTHER')),
    file_name      text NOT NULL CHECK (length(file_name) BETWEEN 1 AND 200),
    content_type   text NOT NULL CHECK (content_type IN ('application/pdf', 'image/jpeg', 'image/png')),
    size_bytes     bigint NOT NULL CHECK (size_bytes > 0),
    minio_key      text NOT NULL,
    uploaded_by    uuid,
    uploaded_at    timestamptz NOT NULL DEFAULT now(),
    removed_at     timestamptz,
    FOREIGN KEY (company_id, declaration_id) REFERENCES employee_tax_declarations (company_id, id) ON DELETE CASCADE
);
CREATE INDEX employee_tax_proofs_idx ON employee_tax_proofs (company_id, declaration_id) WHERE removed_at IS NULL;

CREATE TABLE tax_proof_settings (
    company_id     uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    financial_year text NOT NULL CHECK (financial_year ~ '^[0-9]{4}-[0-9]{2}$'),
    mode           text NOT NULL CHECK (mode IN ('OFF', 'Q4', 'ON')),
    updated_by     uuid,
    updated_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (company_id, financial_year)
);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['employee_tax_declaration_lines', 'employee_tax_proofs', 'tax_proof_settings'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY %I ON %I USING (app_is_platform() OR company_id = app_company_id()) WITH CHECK (app_is_platform() OR company_id = app_company_id())', t || '_tenant', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO hrms_app', t);
    END LOOP;
END $$;

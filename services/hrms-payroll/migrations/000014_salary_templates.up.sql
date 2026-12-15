-- Group salary fixation (agreement 3.1.D): reusable structure templates scoped by project, location, department,
-- designation and/or area, bulk-applied to the matching employees as ordinary effective-dated structures.
CREATE TABLE salary_structure_templates (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id          uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    code                text NOT NULL CHECK (code ~ '^[A-Z][A-Z0-9_-]{0,19}$'),
    name                text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    description         text NOT NULL DEFAULT '' CHECK (length(description) <= 300),
    -- Scope: every column left empty is a global template that matches everyone.
    project_id          uuid,
    location_id         uuid,
    department_id       uuid,
    designation_id      uuid,
    area_code           text NOT NULL DEFAULT '' CHECK (length(area_code) <= 20),   -- payroll state code of the employee
    -- Reference figures worked out when the template was saved (informational; each employee is priced on their own facts).
    annual_ctc_paise    bigint NOT NULL DEFAULT 0 CHECK (annual_ctc_paise >= 0),
    monthly_gross_paise bigint NOT NULL DEFAULT 0 CHECK (monthly_gross_paise >= 0),
    is_active           boolean NOT NULL DEFAULT true,
    created_by          uuid,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    UNIQUE (company_id, code),
    FOREIGN KEY (company_id, project_id)     REFERENCES projects     (company_id, id),
    FOREIGN KEY (company_id, location_id)    REFERENCES locations    (company_id, id),
    FOREIGN KEY (company_id, department_id)  REFERENCES departments  (company_id, id),
    FOREIGN KEY (company_id, designation_id) REFERENCES designations (company_id, id)
);

CREATE TABLE salary_template_components (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id       uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    template_id      uuid NOT NULL,
    salary_head_id   uuid NOT NULL,
    amount_paise     bigint NOT NULL DEFAULT 0 CHECK (amount_paise >= 0),
    formula_override text,
    FOREIGN KEY (company_id, template_id)    REFERENCES salary_structure_templates (company_id, id) ON DELETE CASCADE,
    FOREIGN KEY (company_id, salary_head_id) REFERENCES salary_heads (company_id, id),
    UNIQUE (template_id, salary_head_id)
);

-- One row per bulk fixation: what was applied, from when, and to how many employees.
CREATE TABLE salary_template_applications (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id      uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    template_id     uuid NOT NULL,
    effective_from  date NOT NULL,
    applied_count   integer NOT NULL CHECK (applied_count >= 0),
    skipped_count   integer NOT NULL CHECK (skipped_count >= 0),
    overwrite       boolean NOT NULL DEFAULT false,
    note            text NOT NULL DEFAULT '',
    applied_by      uuid,
    created_at      timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, template_id) REFERENCES salary_structure_templates (company_id, id)
);
CREATE INDEX salary_template_applications_idx ON salary_template_applications (company_id, template_id, created_at DESC);

-- Provenance: which template a structure came from (NULL for individually fixed or overridden salaries).
ALTER TABLE employee_salary_structures ADD COLUMN template_id uuid;
ALTER TABLE employee_salary_structures ADD CONSTRAINT salary_structures_template_fk FOREIGN KEY (company_id, template_id) REFERENCES salary_structure_templates (company_id, id);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['salary_structure_templates','salary_template_components','salary_template_applications'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY %I ON %I USING (app_is_platform() OR company_id = app_company_id()) WITH CHECK (app_is_platform() OR company_id = app_company_id())', t || '_tenant', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO hrms_app', t);
    END LOOP;
END
$$;
CREATE TRIGGER salary_structure_templates_touch BEFORE UPDATE ON salary_structure_templates FOR EACH ROW EXECUTE FUNCTION touch_updated_at();

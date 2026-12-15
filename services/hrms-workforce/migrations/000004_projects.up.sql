-- Project master (agreement 3.1.A) and the primary project of an employee (3.1.B).
-- An employee belongs to one primary project at a time; attendance, payroll and expense reports filter by it.
CREATE TABLE projects (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id  uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    code        text NOT NULL CHECK (code ~ '^[A-Z0-9_-]{1,20}$'),
    name        text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    client_name text NOT NULL DEFAULT '' CHECK (length(client_name) <= 120),
    location_id uuid,
    start_date  date,
    end_date    date,
    status      text NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('PLANNED', 'ACTIVE', 'ON_HOLD', 'COMPLETED')),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, id),
    UNIQUE (company_id, code),
    FOREIGN KEY (company_id, location_id) REFERENCES locations (company_id, id),
    CHECK (end_date IS NULL OR start_date IS NULL OR end_date >= start_date)
);

ALTER TABLE employees ADD COLUMN project_id uuid;
ALTER TABLE employees ADD CONSTRAINT employees_project_fk FOREIGN KEY (company_id, project_id) REFERENCES projects (company_id, id);
CREATE INDEX employees_project_idx ON employees (company_id, project_id) WHERE project_id IS NOT NULL;

CREATE TRIGGER projects_touch BEFORE UPDATE ON projects FOR EACH ROW EXECUTE FUNCTION touch_updated_at();
ALTER TABLE projects ENABLE ROW LEVEL SECURITY;
ALTER TABLE projects FORCE ROW LEVEL SECURITY;
CREATE POLICY projects_tenant ON projects
    USING (app_is_platform() OR company_id = app_company_id()) WITH CHECK (app_is_platform() OR company_id = app_company_id());
GRANT SELECT, INSERT, UPDATE ON projects TO hrms_app;

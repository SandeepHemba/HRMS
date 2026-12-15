-- Transfer and promotion history (agreement 3.1.B). One row per recorded movement; rows are never edited or deleted.
CREATE TABLE employee_transfers_promotions (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id         uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id        uuid NOT NULL,
    type               text NOT NULL CHECK (type IN ('TRANSFER', 'PROMOTION', 'TRANSFER_AND_PROMOTION')),
    effective_date     date NOT NULL,
    old_department_id  uuid,
    new_department_id  uuid,
    old_designation_id uuid,
    new_designation_id uuid,
    old_location_id    uuid,
    new_location_id    uuid,
    old_project_id     uuid,
    new_project_id     uuid,
    old_supervisor_id  uuid,
    new_supervisor_id  uuid,
    remarks            text NOT NULL DEFAULT '' CHECK (length(remarks) <= 500),
    -- ACTION: the Record Transfer / Promotion action. PROFILE_UPDATE: recorded automatically from a profile edit.
    source             text NOT NULL DEFAULT 'ACTION' CHECK (source IN ('ACTION', 'PROFILE_UPDATE')),
    approved_by        uuid REFERENCES users (id) ON DELETE RESTRICT,
    created_at         timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id),
    FOREIGN KEY (company_id, old_department_id)  REFERENCES departments  (company_id, id),
    FOREIGN KEY (company_id, new_department_id)  REFERENCES departments  (company_id, id),
    FOREIGN KEY (company_id, old_designation_id) REFERENCES designations (company_id, id),
    FOREIGN KEY (company_id, new_designation_id) REFERENCES designations (company_id, id),
    FOREIGN KEY (company_id, old_location_id)    REFERENCES locations    (company_id, id),
    FOREIGN KEY (company_id, new_location_id)    REFERENCES locations    (company_id, id),
    FOREIGN KEY (company_id, old_project_id)     REFERENCES projects     (company_id, id),
    FOREIGN KEY (company_id, new_project_id)     REFERENCES projects     (company_id, id),
    FOREIGN KEY (company_id, old_supervisor_id)  REFERENCES employees    (company_id, id),
    FOREIGN KEY (company_id, new_supervisor_id)  REFERENCES employees    (company_id, id)
);
CREATE INDEX employee_movements_emp_idx ON employee_transfers_promotions (company_id, employee_id, effective_date DESC, created_at DESC);

ALTER TABLE employee_transfers_promotions ENABLE ROW LEVEL SECURITY;
ALTER TABLE employee_transfers_promotions FORCE ROW LEVEL SECURITY;
CREATE POLICY employee_movements_tenant ON employee_transfers_promotions
    USING (app_is_platform() OR company_id = app_company_id()) WITH CHECK (app_is_platform() OR company_id = app_company_id());
GRANT SELECT, INSERT ON employee_transfers_promotions TO hrms_app;

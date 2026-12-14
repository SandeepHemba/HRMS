-- Hold Salary / Stop Payment. The hold is keyed by (run, employee), not by payslip row, because a
-- DRAFT run replaces its payslip rows on every recalculation. payroll_items carries the current
-- flag so every reader of a payslip sees it.
ALTER TABLE payroll_items
    ADD COLUMN payout_status text NOT NULL DEFAULT 'PAYABLE' CHECK (payout_status IN ('PAYABLE', 'ON_HOLD', 'RELEASED')),
    ADD COLUMN hold_reason   text;

CREATE TABLE payroll_salary_holds (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id     uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    run_id         uuid NOT NULL,
    employee_id    uuid NOT NULL,
    status         text NOT NULL DEFAULT 'ON_HOLD' CHECK (status IN ('ON_HOLD', 'RELEASED')),
    reason         text NOT NULL CHECK (length(reason) BETWEEN 3 AND 300),
    held_by        uuid,
    held_at        timestamptz NOT NULL DEFAULT now(),
    release_method text CHECK (release_method IN ('DIRECT', 'NEXT_RUN')),
    released_by    uuid,
    released_at    timestamptz,
    release_run_id uuid,          -- the later run carrying a NEXT_RUN release
    paid_at        timestamptz,   -- the released money has been paid
    updated_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (run_id, employee_id),
    CHECK ((status = 'RELEASED') = (release_method IS NOT NULL)),
    FOREIGN KEY (company_id, run_id)         REFERENCES payroll_runs (company_id, id) ON DELETE CASCADE,
    FOREIGN KEY (company_id, release_run_id) REFERENCES payroll_runs (company_id, id),
    FOREIGN KEY (company_id, employee_id)    REFERENCES employees (company_id, id)
);
CREATE INDEX payroll_salary_holds_pending_idx ON payroll_salary_holds (company_id, employee_id)
    WHERE release_method = 'NEXT_RUN' AND paid_at IS NULL;

ALTER TABLE payroll_salary_holds ENABLE ROW LEVEL SECURITY;
ALTER TABLE payroll_salary_holds FORCE ROW LEVEL SECURITY;
CREATE POLICY payroll_salary_holds_tenant ON payroll_salary_holds
    USING (app_is_platform() OR company_id = app_company_id()) WITH CHECK (app_is_platform() OR company_id = app_company_id());
GRANT SELECT, INSERT, UPDATE, DELETE ON payroll_salary_holds TO hrms_app;
CREATE TRIGGER payroll_salary_holds_touch BEFORE UPDATE ON payroll_salary_holds FOR EACH ROW EXECUTE FUNCTION touch_updated_at();

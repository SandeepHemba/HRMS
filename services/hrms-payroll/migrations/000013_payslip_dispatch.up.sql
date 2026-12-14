-- Payslip e-mail dispatch: one row per payslip of a paid run that HR asked to send. A row is claimed
-- (batch_id, claimed_at) while a send is under way, so two requests never mail the same payslip twice.
CREATE TABLE payroll_payslip_dispatch (
    company_id  uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    run_id      uuid NOT NULL,
    employee_id uuid NOT NULL,
    status      text NOT NULL DEFAULT 'NOT_SENT' CHECK (status IN ('NOT_SENT', 'SENT', 'FAILED')),
    sent_to     text,
    sent_at     timestamptz,
    error       text NOT NULL DEFAULT '' CHECK (length(error) <= 500),
    attempts    integer NOT NULL DEFAULT 0,
    batch_id    uuid,
    claimed_at  timestamptz,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (run_id, employee_id),
    CHECK ((status = 'SENT') = (sent_at IS NOT NULL)),
    FOREIGN KEY (company_id, run_id)      REFERENCES payroll_runs (company_id, id) ON DELETE CASCADE,
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id)
);

ALTER TABLE payroll_payslip_dispatch ENABLE ROW LEVEL SECURITY;
ALTER TABLE payroll_payslip_dispatch FORCE ROW LEVEL SECURITY;
CREATE POLICY payroll_payslip_dispatch_tenant ON payroll_payslip_dispatch
    USING (app_is_platform() OR company_id = app_company_id()) WITH CHECK (app_is_platform() OR company_id = app_company_id());
GRANT SELECT, INSERT, UPDATE, DELETE ON payroll_payslip_dispatch TO hrms_app;
CREATE TRIGGER payroll_payslip_dispatch_touch BEFORE UPDATE ON payroll_payslip_dispatch FOR EACH ROW EXECUTE FUNCTION touch_updated_at();

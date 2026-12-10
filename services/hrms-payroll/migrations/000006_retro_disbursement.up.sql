-- Disbursement of missed-salary adjustments: queueing into the next regular run, off-cycle payouts and the
-- links to the payment ledger.
ALTER TABLE payroll_retro_adjustments
    ADD COLUMN queued_by         uuid,
    ADD COLUMN queued_at         timestamptz,
    ADD COLUMN paid_at           timestamptz,
    ADD COLUMN paid_by           uuid,
    ADD COLUMN payment_record_id uuid;

ALTER TABLE payroll_payment_records ADD CONSTRAINT payroll_payment_records_company_id_key UNIQUE (company_id, id);
ALTER TABLE payroll_retro_adjustments
    ADD CONSTRAINT payroll_retro_payment_fk FOREIGN KEY (company_id, payment_record_id) REFERENCES payroll_payment_records (company_id, id);

-- a payslip is paid once, and a retro adjustment is paid off-cycle once
CREATE UNIQUE INDEX payroll_payment_regular_uq ON payroll_payment_records (run_id, employee_id) WHERE kind = 'REGULAR_RUN' AND status <> 'FAILED';
CREATE UNIQUE INDEX payroll_payment_offcycle_uq ON payroll_payment_records (retro_adjustment_id) WHERE kind = 'OFF_CYCLE_RETRO' AND status <> 'FAILED';

-- a queued adjustment is included by at most one run at a time, and only queued ones are
ALTER TABLE payroll_retro_adjustments
    ADD CONSTRAINT payroll_retro_applied_chk CHECK (applied_run_id IS NULL OR status IN ('QUEUED_NEXT_RUN', 'PAID'));

-- what was paid is history: a PAID adjustment never changes
CREATE FUNCTION payroll_retro_paid_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.status = 'PAID' THEN
        RAISE EXCEPTION 'a PAID missed-salary adjustment cannot be changed' USING ERRCODE = 'integrity_constraint_violation';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER payroll_retro_paid_guard BEFORE UPDATE ON payroll_retro_adjustments
    FOR EACH ROW EXECUTE FUNCTION payroll_retro_paid_guard();

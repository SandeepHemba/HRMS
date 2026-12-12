-- One-off earnings and deductions an administrator adds to a DRAFT payslip. They are inputs of the
-- calculation (not results), so recalculating a draft keeps them.
CREATE TABLE payroll_manual_lines (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id   uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    run_id       uuid NOT NULL,
    employee_id  uuid NOT NULL,
    line_type    text NOT NULL CHECK (line_type IN ('EARNING', 'DEDUCTION')),
    head_code    text,
    label        text NOT NULL CHECK (length(label) BETWEEN 1 AND 80),
    amount_paise bigint NOT NULL CHECK (amount_paise > 0),
    note         text NOT NULL CHECK (length(note) BETWEEN 3 AND 300),
    created_by   uuid,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, run_id) REFERENCES payroll_runs (company_id, id) ON DELETE CASCADE,
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id)
);
CREATE INDEX payroll_manual_lines_run_idx ON payroll_manual_lines (company_id, run_id, employee_id);

ALTER TABLE payroll_manual_lines ENABLE ROW LEVEL SECURITY;
ALTER TABLE payroll_manual_lines FORCE ROW LEVEL SECURITY;
CREATE POLICY payroll_manual_lines_tenant ON payroll_manual_lines
    USING (app_is_platform() OR company_id = app_company_id()) WITH CHECK (app_is_platform() OR company_id = app_company_id());
GRANT SELECT, INSERT, UPDATE, DELETE ON payroll_manual_lines TO hrms_app;
CREATE TRIGGER payroll_manual_lines_touch BEFORE UPDATE ON payroll_manual_lines FOR EACH ROW EXECUTE FUNCTION touch_updated_at();

-- ---------------------------------------------------------------------------
-- Loss of pay of one day: the same rules as dayLOP in domain/payroll/dayrules.go.
-- Changed: paid half-day leave now covers the other half of a HALF_DAY or unrecorded working day.
-- ---------------------------------------------------------------------------
CREATE OR REPLACE FUNCTION payroll_day_lop(p_emp uuid, p_date date, p_status text) RETURNS numeric
LANGUAGE plpgsql STABLE AS $$
DECLARE e employees; unpaid int; paid int; rest boolean;
BEGIN
    SELECT * INTO e FROM employees WHERE id = p_emp;
    IF NOT FOUND OR p_date < e.doj OR (e.exit_date IS NOT NULL AND p_date > e.exit_date) THEN RETURN NULL; END IF;
    SELECT LEAST(count(*) FILTER (WHERE NOT t.paid), 2)::int, LEAST(count(*) FILTER (WHERE t.paid), 2)::int INTO unpaid, paid
      FROM leave_days d
      JOIN leave_applications a ON a.id = d.application_id AND a.status = 'APPROVED'
      JOIN leave_types t ON t.id = a.leave_type_id
     WHERE d.employee_id = p_emp AND d.active AND d.day = p_date;
    IF p_status IN ('ABSENT', 'AUTO_ABSENT') THEN RETURN (2 - paid) * 0.5; END IF;
    IF p_status = 'HALF_DAY' THEN RETURN CASE WHEN paid > 0 THEN 0 ELSE 0.5 END; END IF;
    IF p_status = 'LEAVE' THEN RETURN unpaid * 0.5; END IF;
    IF p_status IS NOT NULL THEN RETURN 0; END IF;                 -- PRESENT, WEEK_OFF
    rest := EXTRACT(dow FROM p_date)::smallint = ANY (COALESCE((SELECT sh.weekly_off FROM shifts sh WHERE sh.id = e.shift_id), '{0}'::smallint[]))
        OR EXISTS (SELECT 1 FROM holidays h WHERE h.company_id = e.company_id AND h.holiday_date = p_date AND h.kind = 'PUBLIC'
                      AND (h.location_id IS NULL OR h.location_id = e.location_id));
    IF rest OR p_date > current_date THEN RETURN unpaid * 0.5; END IF;
    RETURN (2 - paid) * 0.5;
END $$;

-- ---------------------------------------------------------------------------
-- The punch path of the cut-off trigger measured a day without the employee's shift or leave: a punch
-- on a weekly off paid the day a second time. Both paths now use payroll_day_lop.
-- ---------------------------------------------------------------------------
CREATE OR REPLACE FUNCTION payroll_queue_late_attendance() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public AS $$
DECLARE r payroll_runs; old_lop numeric; new_lop numeric;
BEGIN
    SELECT * INTO r FROM payroll_runs
     WHERE company_id = NEW.company_id AND status IN ('PROCESSED', 'LOCKED', 'PAID')
       AND NEW.business_date BETWEEN cutoff_start_date AND cutoff_end_date
     LIMIT 1;
    IF NOT FOUND THEN RETURN NEW; END IF;
    old_lop := payroll_day_lop(NEW.employee_id, NEW.business_date, CASE WHEN TG_OP = 'INSERT' THEN NULL ELSE OLD.status::text END);
    new_lop := payroll_day_lop(NEW.employee_id, NEW.business_date, NEW.status::text);
    IF old_lop IS NULL OR new_lop IS NULL THEN RETURN NEW; END IF;   -- outside the employee's service
    IF NEW.source <> 'EMPLOYEE_PUNCH' THEN
        PERFORM payroll_record_retro_day(r, NEW, CASE WHEN TG_OP = 'INSERT' THEN NULL ELSE OLD.status::text END, old_lop, new_lop);
    ELSIF new_lop <> old_lop THEN
        INSERT INTO payroll_arrears (company_id, employee_id, kind, source_month, source_year, reason, lop_delta)
        VALUES (NEW.company_id, NEW.employee_id, 'ATTENDANCE', r.pay_month, r.pay_year,
                'Attendance changed after cut-off for ' || NEW.business_date, new_lop - old_lop);
    END IF;
    RETURN NEW;
END $$;

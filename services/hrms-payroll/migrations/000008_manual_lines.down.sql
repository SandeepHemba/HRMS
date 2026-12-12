-- restore the loss-of-pay rules and trigger of 000004, then drop the manual lines
CREATE OR REPLACE FUNCTION payroll_day_lop(p_emp uuid, p_date date, p_status text) RETURNS numeric
LANGUAGE plpgsql STABLE AS $$
DECLARE e employees; unpaid int; anyleave int;
BEGIN
    SELECT * INTO e FROM employees WHERE id = p_emp;
    IF NOT FOUND OR p_date < e.doj OR (e.exit_date IS NOT NULL AND p_date > e.exit_date) THEN RETURN NULL; END IF;
    SELECT count(*) FILTER (WHERE NOT t.paid)::int, count(*)::int INTO unpaid, anyleave
      FROM leave_days d
      JOIN leave_applications a ON a.id = d.application_id AND a.status = 'APPROVED'
      JOIN leave_types t ON t.id = a.leave_type_id
     WHERE d.employee_id = p_emp AND d.active AND d.day = p_date;
    IF p_status IN ('ABSENT', 'AUTO_ABSENT') THEN RETURN 1; END IF;
    IF p_status = 'HALF_DAY' THEN RETURN 0.5 + LEAST(unpaid, 1) * 0.5; END IF;
    IF p_status = 'LEAVE' THEN RETURN LEAST(unpaid, 2) * 0.5; END IF;
    IF p_status IS NOT NULL THEN RETURN 0; END IF;                 -- PRESENT, WEEK_OFF
    IF anyleave > 0 THEN RETURN LEAST(unpaid, 2) * 0.5; END IF;
    IF EXTRACT(dow FROM p_date)::smallint = ANY (COALESCE((SELECT sh.weekly_off FROM shifts sh WHERE sh.id = e.shift_id), '{0}'::smallint[])) THEN RETURN 0; END IF;
    IF EXISTS (SELECT 1 FROM holidays h WHERE h.company_id = e.company_id AND h.holiday_date = p_date AND h.kind = 'PUBLIC'
                  AND (h.location_id IS NULL OR h.location_id = e.location_id)) THEN RETURN 0; END IF;
    IF p_date > current_date THEN RETURN 0; END IF;
    RETURN 1;
END $$;

CREATE OR REPLACE FUNCTION payroll_queue_late_attendance() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public AS $$
DECLARE r payroll_runs; old_lop numeric; new_lop numeric;
BEGIN
    IF NEW.source <> 'EMPLOYEE_PUNCH' THEN
        SELECT * INTO r FROM payroll_runs
         WHERE company_id = NEW.company_id AND status IN ('PROCESSED', 'LOCKED', 'PAID')
           AND NEW.business_date BETWEEN cutoff_start_date AND cutoff_end_date
         LIMIT 1;
        IF NOT FOUND THEN RETURN NEW; END IF;
        old_lop := payroll_day_lop(NEW.employee_id, NEW.business_date, CASE WHEN TG_OP = 'INSERT' THEN NULL ELSE OLD.status::text END);
        new_lop := payroll_day_lop(NEW.employee_id, NEW.business_date, NEW.status::text);
        IF old_lop IS NULL OR new_lop IS NULL THEN RETURN NEW; END IF;   -- outside the employee's service
        PERFORM payroll_record_retro_day(r, NEW, CASE WHEN TG_OP = 'INSERT' THEN NULL ELSE OLD.status::text END, old_lop, new_lop);
        RETURN NEW;
    END IF;

    -- legacy path (unchanged)
    SELECT * INTO r FROM payroll_runs
     WHERE company_id = NEW.company_id AND status IN ('PROCESSED', 'LOCKED', 'PAID')
       AND NEW.business_date BETWEEN cutoff_start_date AND cutoff_end_date
     LIMIT 1;
    IF NOT FOUND THEN RETURN NEW; END IF;
    IF TG_OP = 'INSERT' THEN
        -- a missing working day was counted as LOP; holidays were not
        IF EXISTS (SELECT 1 FROM holidays h WHERE h.company_id = NEW.company_id AND h.holiday_date = NEW.business_date) THEN RETURN NEW; END IF;
        old_lop := 1;
    ELSE
        old_lop := payroll_att_lop(OLD.status::text);
    END IF;
    new_lop := payroll_att_lop(NEW.status::text);
    IF new_lop <> old_lop THEN
        INSERT INTO payroll_arrears (company_id, employee_id, kind, source_month, source_year, reason, lop_delta)
        VALUES (NEW.company_id, NEW.employee_id, 'ATTENDANCE', r.pay_month, r.pay_year,
                'Attendance changed after cut-off for ' || NEW.business_date, new_lop - old_lop);
    END IF;
    RETURN NEW;
END $$;

DROP TABLE IF EXISTS payroll_manual_lines;

-- restore the original cut-off trigger function from 000001, then drop everything this migration added
CREATE OR REPLACE FUNCTION payroll_queue_late_attendance() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public AS $$
DECLARE r payroll_runs; old_lop numeric; new_lop numeric;
BEGIN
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
DROP FUNCTION IF EXISTS payroll_record_retro_day(payroll_runs, att_daily, text, numeric, numeric);
DROP TABLE IF EXISTS payroll_payment_records;
DROP FUNCTION IF EXISTS payroll_payment_records_guard();
DROP TABLE IF EXISTS payroll_retro_adjustment_days;
DROP TABLE IF EXISTS payroll_retro_adjustments;
DROP FUNCTION IF EXISTS payroll_day_lop(uuid, date, text);

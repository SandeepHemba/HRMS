-- Pre-approved overtime / extra-work slots. Time worked beyond a shift is attendance, not pay: overtime is
-- payable only inside a slot a supervisor or company admin assigned for that employee and date.
CREATE TABLE att_ot_slots (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id    uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id   uuid NOT NULL,
    business_date date NOT NULL,
    starts_at     timestamptz NOT NULL,
    ends_at       timestamptz NOT NULL,
    max_minutes   integer NOT NULL CHECK (max_minutes BETWEEN 1 AND 960),
    reason        text NOT NULL CHECK (length(reason) BETWEEN 3 AND 500),
    status        text NOT NULL DEFAULT 'APPROVED' CHECK (status IN ('APPROVED', 'CANCELLED')),
    created_by    uuid NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    cancelled_by  uuid,
    cancelled_at  timestamptz,
    FOREIGN KEY (company_id, employee_id) REFERENCES employees (company_id, id),
    CHECK (ends_at > starts_at AND ends_at - starts_at <= interval '16 hours')
);
CREATE UNIQUE INDEX att_ot_slots_one_uq ON att_ot_slots (company_id, employee_id, business_date) WHERE status = 'APPROVED';
CREATE INDEX att_ot_slots_date_idx ON att_ot_slots (company_id, business_date);

ALTER TABLE att_ot_slots ENABLE ROW LEVEL SECURITY;
ALTER TABLE att_ot_slots FORCE ROW LEVEL SECURITY;
CREATE POLICY att_ot_slots_tenant ON att_ot_slots
    USING (app_is_platform() OR company_id = app_company_id()) WITH CHECK (app_is_platform() OR company_id = app_company_id());
GRANT SELECT, INSERT, UPDATE ON att_ot_slots TO hrms_app;
CREATE TRIGGER att_ot_slots_touch BEFORE UPDATE ON att_ot_slots FOR EACH ROW EXECUTE FUNCTION touch_updated_at();

-- Payable overtime of one day, in minutes: the time actually worked inside the approved slot, never more
-- than the slot allows. A verified manual day counts by its own in/out times, a punch day by its closed
-- sessions (an open or auto-absent session proves nothing).
CREATE FUNCTION att_ot_minutes(p_emp uuid, p_date date) RETURNS integer LANGUAGE plpgsql STABLE AS $$
DECLARE s att_ot_slots; d att_daily; secs numeric;
BEGIN
    SELECT * INTO s FROM att_ot_slots WHERE employee_id = p_emp AND business_date = p_date AND status = 'APPROVED';
    IF NOT FOUND THEN RETURN 0; END IF;
    SELECT * INTO d FROM att_daily WHERE employee_id = p_emp AND business_date = p_date;
    IF FOUND AND d.source <> 'EMPLOYEE_PUNCH' THEN
        secs := GREATEST(EXTRACT(epoch FROM LEAST(d.last_out, s.ends_at) - GREATEST(d.first_in, s.starts_at)), 0);
        IF d.first_in IS NULL OR d.last_out IS NULL THEN secs := 0; END IF;
    ELSE
        SELECT COALESCE(sum(GREATEST(EXTRACT(epoch FROM LEAST(x.check_out_at, s.ends_at) - GREATEST(x.check_in_at, s.starts_at)), 0)), 0) INTO secs
          FROM att_sessions x
         WHERE x.employee_id = p_emp AND x.state IN ('CLOSED', 'REGULARIZED') AND x.check_out_at IS NOT NULL
           AND x.check_in_at < s.ends_at AND x.check_out_at > s.starts_at;
    END IF;
    RETURN LEAST(floor(secs / 60)::integer, s.max_minutes);
END $$;

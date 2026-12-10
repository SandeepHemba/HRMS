-- Post-payroll missed-salary recovery, step 4: structured retroactive attendance adjustments,
-- a permanent payment ledger, and a trigger that routes verified/manual attendance edits made
-- after a payroll cut-off into those adjustments. Punch and regularization changes keep using
-- the legacy payroll_arrears path (the legacy branch below is unchanged).

-- ---------------------------------------------------------------------------
-- What payroll counted as loss of pay on one day, in days. Mirrors the run computation
-- (domain/payroll/compute.go): NULL when the date is outside the employee's service, because
-- attendance cannot change pay there.
-- p_status NULL = no attendance row existed (a working day with no record counts as 1 LOP day;
-- a weekly off, a public holiday or approved leave does not).
-- ---------------------------------------------------------------------------
CREATE FUNCTION payroll_day_lop(p_emp uuid, p_date date, p_status text) RETURNS numeric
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

-- ---------------------------------------------------------------------------
-- Retroactive attendance adjustments: one open adjustment per employee per source run,
-- with one detail row per affected date. Amounts are filled when the adjustment is priced.
-- ---------------------------------------------------------------------------
CREATE TABLE payroll_retro_adjustments (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id         uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id        uuid NOT NULL,
    run_id             uuid NOT NULL,                       -- the PROCESSED/LOCKED/PAID run whose cut-off window contains the dates
    source_month       smallint NOT NULL CHECK (source_month BETWEEN 1 AND 12),
    source_year        smallint NOT NULL,
    status             text NOT NULL DEFAULT 'PENDING'
                       CHECK (status IN ('PENDING', 'QUEUED_NEXT_RUN', 'PAID', 'CANCELLED', 'VOID')),
    payable_days_delta numeric(6,2) NOT NULL DEFAULT 0,     -- + more payable days, - days to recover
    dates_count        integer NOT NULL DEFAULT 0,          -- dates with a non-zero delta
    last_verified_by   uuid,
    last_verified_at   timestamptz,
    -- pricing (filled by the missed-salary calculation)
    original_net_paise bigint,                              -- what the source payslip paid
    gross_paise        bigint,
    statutory_paise    bigint,                              -- employee-side PF/ESI/PT/TDS on the adjustment
    net_paise          bigint,
    pricing_json       jsonb NOT NULL DEFAULT '{}',
    priced_at          timestamptz,
    -- disbursement
    disbursement       text CHECK (disbursement IN ('NEXT_RUN', 'OFF_CYCLE')),
    applied_run_id     uuid,                                -- the regular run that included it
    cancel_reason      text,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, employee_id)    REFERENCES employees (company_id, id),
    FOREIGN KEY (company_id, run_id)         REFERENCES payroll_runs (company_id, id),
    FOREIGN KEY (company_id, applied_run_id) REFERENCES payroll_runs (company_id, id),
    UNIQUE (company_id, id)
);
-- edits made after the cut-off accumulate in the one open adjustment of the employee and run
CREATE UNIQUE INDEX payroll_retro_open_uq ON payroll_retro_adjustments (company_id, employee_id, run_id) WHERE status IN ('PENDING', 'VOID');
CREATE INDEX payroll_retro_status_idx ON payroll_retro_adjustments (company_id, status, employee_id);

CREATE TABLE payroll_retro_adjustment_days (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id       uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    adjustment_id    uuid NOT NULL,
    employee_id      uuid NOT NULL,
    business_date    date NOT NULL,
    old_status       text NOT NULL,                         -- status when payroll was settled; MISSING = no row
    new_status       text NOT NULL,
    orig_lop         numeric(4,2) NOT NULL,                 -- LOP days settled for this date
    new_lop          numeric(4,2) NOT NULL,                 -- LOP days now
    payable_delta    numeric(4,2) GENERATED ALWAYS AS (orig_lop - new_lop) STORED,
    source           text NOT NULL,
    verified_by      uuid,
    verified_at      timestamptz,
    verification_note text,
    client_reference text,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, adjustment_id) REFERENCES payroll_retro_adjustments (company_id, id) ON DELETE CASCADE,
    UNIQUE (adjustment_id, business_date)
);
CREATE INDEX payroll_retro_days_emp_idx ON payroll_retro_adjustment_days (company_id, employee_id, business_date);

-- ---------------------------------------------------------------------------
-- Payment ledger: every disbursement (regular-run payslip or off-cycle retro payout) is
-- recorded here permanently. PAID rows are immutable and nothing is ever deleted.
-- ---------------------------------------------------------------------------
CREATE TABLE payroll_payment_records (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id          uuid NOT NULL REFERENCES companies (id) ON DELETE RESTRICT,
    employee_id         uuid NOT NULL,
    kind                text NOT NULL CHECK (kind IN ('REGULAR_RUN', 'OFF_CYCLE_RETRO')),
    run_id              uuid,
    retro_adjustment_id uuid,
    amount_paise        bigint NOT NULL CHECK (amount_paise > 0),
    payment_mode        text CHECK (payment_mode IN ('BANK_TRANSFER', 'NEFT', 'RTGS', 'IMPS', 'UPI', 'CHEQUE', 'CASH', 'OTHER')),
    payment_reference   text CHECK (payment_reference IS NULL OR length(payment_reference) BETWEEN 1 AND 100),
    paid_on             date,
    status              text NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'PAID', 'FAILED')),
    note                text CHECK (note IS NULL OR length(note) <= 500),
    created_by          uuid,
    paid_by             uuid,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (company_id, employee_id)         REFERENCES employees (company_id, id),
    FOREIGN KEY (company_id, run_id)              REFERENCES payroll_runs (company_id, id),
    FOREIGN KEY (company_id, retro_adjustment_id) REFERENCES payroll_retro_adjustments (company_id, id),
    CHECK ((kind = 'REGULAR_RUN' AND run_id IS NOT NULL) OR (kind = 'OFF_CYCLE_RETRO' AND retro_adjustment_id IS NOT NULL)),
    CHECK (status <> 'PAID' OR (payment_reference IS NOT NULL AND payment_mode IS NOT NULL AND paid_on IS NOT NULL))
);
CREATE INDEX payroll_payment_emp_idx ON payroll_payment_records (company_id, employee_id, created_at DESC);
CREATE INDEX payroll_payment_adj_idx ON payroll_payment_records (retro_adjustment_id) WHERE retro_adjustment_id IS NOT NULL;

CREATE FUNCTION payroll_payment_records_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'payroll_payment_records rows are permanent' USING ERRCODE = 'integrity_constraint_violation';
    END IF;
    IF OLD.status = 'PAID' THEN
        RAISE EXCEPTION 'a PAID payment record cannot be changed' USING ERRCODE = 'integrity_constraint_violation';
    END IF;
    IF NEW.kind <> OLD.kind OR NEW.amount_paise <> OLD.amount_paise OR NEW.employee_id <> OLD.employee_id
       OR NEW.run_id IS DISTINCT FROM OLD.run_id OR NEW.retro_adjustment_id IS DISTINCT FROM OLD.retro_adjustment_id THEN
        RAISE EXCEPTION 'what a payment record pays cannot be changed' USING ERRCODE = 'integrity_constraint_violation';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER payroll_payment_records_guard BEFORE UPDATE OR DELETE ON payroll_payment_records
    FOR EACH ROW EXECUTE FUNCTION payroll_payment_records_guard();

-- ---------------------------------------------------------------------------
-- Recording one verified/manual change into the open adjustment of the employee and run.
-- The settled baseline of a date is what payroll counted when the run was made (or what an
-- earlier PAID adjustment settled): OLD.status of the row being changed. Repeated edits keep
-- the first baseline and move only the "now" side, so A->B->A nets to zero and is never paid twice.
-- ---------------------------------------------------------------------------
CREATE FUNCTION payroll_record_retro_day(r payroll_runs, n att_daily, old_status text, old_lop numeric, new_lop numeric)
RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path = public AS $$
DECLARE adj uuid; total numeric; cnt integer;
BEGIN
    SELECT id INTO adj FROM payroll_retro_adjustments
     WHERE company_id = n.company_id AND employee_id = n.employee_id AND run_id = r.id AND status IN ('PENDING', 'VOID')
     FOR UPDATE;
    IF NOT FOUND THEN
        IF old_lop = new_lop THEN RETURN; END IF;                       -- nothing to record and nothing open
        INSERT INTO payroll_retro_adjustments (company_id, employee_id, run_id, source_month, source_year)
        VALUES (n.company_id, n.employee_id, r.id, r.pay_month, r.pay_year) RETURNING id INTO adj;
    END IF;
    INSERT INTO payroll_retro_adjustment_days (company_id, adjustment_id, employee_id, business_date, old_status, new_status, orig_lop, new_lop,
                                               source, verified_by, verified_at, verification_note, client_reference)
    VALUES (n.company_id, adj, n.employee_id, n.business_date, COALESCE(old_status, 'MISSING'), n.status::text, old_lop, new_lop,
            n.source::text, n.verified_by, n.verified_at, n.verification_note, n.client_reference)
    ON CONFLICT (adjustment_id, business_date) DO UPDATE SET
        new_status = EXCLUDED.new_status, new_lop = EXCLUDED.new_lop, source = EXCLUDED.source, verified_by = EXCLUDED.verified_by,
        verified_at = EXCLUDED.verified_at, verification_note = EXCLUDED.verification_note, client_reference = EXCLUDED.client_reference,
        updated_at = now();
    SELECT COALESCE(sum(payable_delta), 0), count(*) FILTER (WHERE payable_delta <> 0) INTO total, cnt
      FROM payroll_retro_adjustment_days WHERE adjustment_id = adj;
    UPDATE payroll_retro_adjustments SET payable_days_delta = total, dates_count = cnt,
           status = CASE WHEN total = 0 THEN 'VOID' ELSE 'PENDING' END,
           last_verified_by = n.verified_by, last_verified_at = n.verified_at, updated_at = now()
     WHERE id = adj;
END $$;

-- ---------------------------------------------------------------------------
-- The cut-off trigger. Punch-derived days (EMPLOYEE_PUNCH, including regularizations, which are
-- recomputed into punch days) take the original path into payroll_arrears, byte-for-byte as in
-- 000001. Supervisor / client / admin verified days become structured retro adjustments.
-- ---------------------------------------------------------------------------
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

-- ---------------------------------------------------------------------------
-- RLS, grants, touch triggers
-- ---------------------------------------------------------------------------
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['payroll_retro_adjustments', 'payroll_retro_adjustment_days', 'payroll_payment_records'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY %I ON %I USING (app_is_platform() OR company_id = app_company_id()) WITH CHECK (app_is_platform() OR company_id = app_company_id())', t || '_tenant', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE ON %I TO hrms_app', t);
        EXECUTE format('CREATE TRIGGER %I BEFORE UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION touch_updated_at()', t || '_touch', t);
    END LOOP;
END
$$;

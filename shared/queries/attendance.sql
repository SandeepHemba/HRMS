-- name: InsertAttSession :one
INSERT INTO att_sessions (
    company_id, employee_id, business_date, shift_id, check_in_at, deadline_at, reminder_at, late_min,
    check_in_ip, check_in_ua, check_in_lat, check_in_lng
) VALUES (
    @company_id, @employee_id, @business_date, sqlc.narg(shift_id), @check_in_at, @deadline_at, @reminder_at, @late_min,
    sqlc.narg(check_in_ip), sqlc.narg(check_in_ua), sqlc.narg(check_in_lat), sqlc.narg(check_in_lng)
) RETURNING *;

-- name: GetOpenSessionForUpdate :one
SELECT * FROM att_sessions WHERE employee_id = $1 AND state = 'OPEN' FOR UPDATE;

-- name: GetOpenSession :one
SELECT * FROM att_sessions WHERE employee_id = $1 AND state = 'OPEN';

-- name: CloseAttSession :one
UPDATE att_sessions SET state = 'CLOSED', check_out_at = @check_out_at, worked_min = @worked_min,
    check_out_ip = sqlc.narg(check_out_ip), check_out_lat = sqlc.narg(check_out_lat), check_out_lng = sqlc.narg(check_out_lng)
WHERE id = @id RETURNING *;

-- name: InsertRegularizedSession :one
INSERT INTO att_sessions (company_id, employee_id, business_date, shift_id, state, check_in_at, check_out_at, worked_min, deadline_at, reminder_at)
VALUES (@company_id, @employee_id, @business_date, sqlc.narg(shift_id), 'REGULARIZED', @check_in_at, @check_out_at, @worked_min, @check_out_at, @check_in_at)
RETURNING *;

-- name: ClaimExpiredSessions :many
SELECT * FROM att_sessions WHERE state = 'OPEN' AND deadline_at <= now()
ORDER BY deadline_at LIMIT $1 FOR UPDATE SKIP LOCKED;

-- name: ClaimReminderSessions :many
SELECT * FROM att_sessions
WHERE state = 'OPEN' AND reminder_sent_at IS NULL AND reminder_at <= now() AND deadline_at > now()
ORDER BY reminder_at LIMIT $1 FOR UPDATE SKIP LOCKED;

-- name: MarkReminderSent :exec
UPDATE att_sessions SET reminder_sent_at = now() WHERE id = $1;

-- name: MarkSessionAutoAbsent :exec
UPDATE att_sessions SET state = 'AUTO_ABSENT', auto_marked_at = now() WHERE id = $1 AND state = 'OPEN';

-- name: InsertAutoAbsentLog :exec
INSERT INTO att_auto_absent_log (company_id, employee_id, session_id, business_date, check_in_at, deadline_at)
VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (session_id) DO NOTHING;

-- name: CorrectAutoAbsentLog :exec
UPDATE att_auto_absent_log SET corrected_by = @corrected_by, corrected_at = now(), correction_reason = @reason
WHERE employee_id = @employee_id AND business_date = @business_date AND corrected_at IS NULL;

-- name: ListAutoAbsentLog :many
SELECT l.*, e.emp_code, trim(e.first_name || ' ' || e.last_name) AS employee_name
FROM att_auto_absent_log l JOIN employees e ON e.id = l.employee_id
WHERE l.business_date BETWEEN @from_date AND @to_date
  AND (sqlc.narg(scope_supervisor)::uuid IS NULL OR e.supervisor_id = sqlc.narg(scope_supervisor))
ORDER BY l.marked_at DESC LIMIT 500;

-- name: DaySummary :one
-- Roll-up inputs for one employee-day. Sessions that were auto-marked contribute no minutes.
-- first_in/last_out are the Unix epoch when absent (sqlc cannot type a nullable aggregate).
SELECT
    COALESCE(sum(worked_min) FILTER (WHERE state IN ('CLOSED','REGULARIZED')), 0)::int        AS worked_min,
    COALESCE(min(check_in_at) FILTER (WHERE state IN ('CLOSED','REGULARIZED','OPEN')), 'epoch'::timestamptz)::timestamptz AS first_in,
    COALESCE(max(check_out_at) FILTER (WHERE state IN ('CLOSED','REGULARIZED')), 'epoch'::timestamptz)::timestamptz AS last_out,
    COALESCE((array_agg(late_min ORDER BY check_in_at) FILTER (WHERE state <> 'AUTO_ABSENT'))[1], 0)::int AS late_min,
    COALESCE(bool_or(state = 'AUTO_ABSENT'), false)::boolean                                   AS has_auto_absent,
    COALESCE(bool_or(state = 'OPEN'), false)::boolean                                          AS has_open
FROM att_sessions WHERE employee_id = $1 AND business_date = $2;

-- name: UpsertAttDaily :exec
INSERT INTO att_daily (company_id, employee_id, business_date, status, first_in, last_out, worked_min, late_min)
VALUES (@company_id, @employee_id, @business_date, @status, sqlc.narg(first_in), sqlc.narg(last_out), @worked_min, @late_min)
ON CONFLICT (employee_id, business_date) DO UPDATE SET
    status = EXCLUDED.status, first_in = EXCLUDED.first_in, last_out = EXCLUDED.last_out,
    worked_min = EXCLUDED.worked_min, late_min = EXCLUDED.late_min, updated_at = now(),
    -- a supervisor's verification of a punch day only stands while the day's data is unchanged
    verified_by = CASE WHEN (att_daily.status, att_daily.first_in, att_daily.last_out, att_daily.worked_min)
                            IS DISTINCT FROM (EXCLUDED.status, EXCLUDED.first_in, EXCLUDED.last_out, EXCLUDED.worked_min) THEN NULL ELSE att_daily.verified_by END,
    verified_at = CASE WHEN (att_daily.status, att_daily.first_in, att_daily.last_out, att_daily.worked_min)
                            IS DISTINCT FROM (EXCLUDED.status, EXCLUDED.first_in, EXCLUDED.last_out, EXCLUDED.worked_min) THEN NULL ELSE att_daily.verified_at END,
    verification_note = CASE WHEN (att_daily.status, att_daily.first_in, att_daily.last_out, att_daily.worked_min)
                            IS DISTINCT FROM (EXCLUDED.status, EXCLUDED.first_in, EXCLUDED.last_out, EXCLUDED.worked_min) THEN NULL ELSE att_daily.verification_note END
WHERE att_daily.source = 'EMPLOYEE_PUNCH'; -- a supervisor/admin/client-verified day is never rewritten from punches

-- name: ListMyDaily :many
SELECT * FROM att_daily WHERE employee_id = @employee_id AND business_date BETWEEN @from_date AND @to_date
ORDER BY business_date DESC;

-- name: ListTeamDaily :many
SELECT d.*, e.emp_code, trim(e.first_name || ' ' || e.last_name) AS employee_name, pr.code AS project_code
FROM att_daily d JOIN employees e ON e.id = d.employee_id
LEFT JOIN projects pr ON pr.id = e.project_id
WHERE d.business_date BETWEEN @from_date AND @to_date
  AND (sqlc.narg(scope_supervisor)::uuid IS NULL OR e.supervisor_id = sqlc.narg(scope_supervisor))
  AND (sqlc.narg(employee_id)::uuid IS NULL OR d.employee_id = sqlc.narg(employee_id))
  AND (sqlc.narg(project_id)::uuid IS NULL OR e.project_id = sqlc.narg(project_id))
ORDER BY d.business_date DESC, e.emp_code LIMIT 1000;

-- name: ListMySessions :many
SELECT * FROM att_sessions WHERE employee_id = @employee_id AND business_date = @business_date ORDER BY check_in_at;

-- name: CountOverlappingSessions :one
SELECT count(*)::int FROM att_sessions
WHERE employee_id = @employee_id AND state IN ('OPEN','CLOSED','REGULARIZED')
  AND check_in_at < @req_out AND COALESCE(check_out_at, 'infinity'::timestamptz) > @req_in;

-- name: InsertRegularization :one
INSERT INTO att_regularizations (company_id, employee_id, business_date, req_in, req_out, reason)
VALUES (@company_id, @employee_id, @business_date, @req_in, @req_out, @reason) RETURNING *;

-- name: GetRegularizationForUpdate :one
SELECT * FROM att_regularizations WHERE id = $1 FOR UPDATE;

-- name: DecideRegularization :one
UPDATE att_regularizations SET status = @status, decided_by = @decided_by, decided_at = now(), remarks = sqlc.narg(remarks)
WHERE id = @id AND status = 'PENDING' RETURNING *;

-- name: CancelRegularization :one
UPDATE att_regularizations SET status = 'CANCELLED', decided_at = now()
WHERE id = @id AND status = 'PENDING' RETURNING *;

-- name: ListRegularizations :many
SELECT r.*, e.emp_code, trim(e.first_name || ' ' || e.last_name) AS employee_name
FROM att_regularizations r JOIN employees e ON e.id = r.employee_id
WHERE (sqlc.narg(status)::reg_status IS NULL OR r.status = sqlc.narg(status))
  AND (sqlc.narg(employee_id)::uuid IS NULL OR r.employee_id = sqlc.narg(employee_id))
  AND (sqlc.narg(scope_supervisor)::uuid IS NULL OR e.supervisor_id = sqlc.narg(scope_supervisor))
ORDER BY r.created_at DESC LIMIT 200;

-- name: GetEmployeeNameCode :one
SELECT emp_code, trim(first_name || ' ' || last_name) AS full_name, email::text AS email, supervisor_id, shift_id
FROM employees WHERE id = $1;

-- name: GetAttDaily :one
SELECT * FROM att_daily WHERE employee_id = $1 AND business_date = $2;

-- name: UpsertManualAttDaily :exec
-- Writes a supervisor / client / admin verified day. Unlike UpsertAttDaily it always wins.
INSERT INTO att_daily (company_id, employee_id, business_date, status, first_in, last_out, worked_min, late_min,
                       source, verified_by, verified_at, verification_note, client_reference)
VALUES (@company_id, @employee_id, @business_date, @status, sqlc.narg(first_in), sqlc.narg(last_out), @worked_min, 0,
        @source, @verified_by, now(), @verification_note, sqlc.narg(client_reference))
ON CONFLICT (employee_id, business_date) DO UPDATE SET
    status = EXCLUDED.status, first_in = EXCLUDED.first_in, last_out = EXCLUDED.last_out,
    worked_min = EXCLUDED.worked_min, late_min = 0, source = EXCLUDED.source, verified_by = EXCLUDED.verified_by,
    verified_at = EXCLUDED.verified_at, verification_note = EXCLUDED.verification_note,
    client_reference = EXCLUDED.client_reference, updated_at = now();

-- name: InsertAttDailyHistory :exec
INSERT INTO att_daily_history (company_id, employee_id, business_date, action, old_status, new_status, old_source, new_source,
                               old_first_in, old_last_out, new_first_in, new_last_out, reason, client_reference, actor_id)
VALUES (@company_id, @employee_id, @business_date, @action, sqlc.narg(old_status), @new_status, sqlc.narg(old_source), @new_source,
        sqlc.narg(old_first_in), sqlc.narg(old_last_out), sqlc.narg(new_first_in), sqlc.narg(new_last_out), @reason,
        sqlc.narg(client_reference), @actor_id);

-- name: ListAttDailyHistory :many
SELECT * FROM att_daily_history WHERE employee_id = @employee_id AND business_date BETWEEN @from_date AND @to_date
ORDER BY business_date DESC, created_at DESC;

-- name: MarkAttDailyVerified :exec
-- Records a supervisor's verification without touching status, times or source (a verified punch stays EMPLOYEE_PUNCH).
UPDATE att_daily SET verified_by = @verified_by, verified_at = now(), verification_note = sqlc.narg(verification_note)
WHERE employee_id = @employee_id AND business_date = @business_date;

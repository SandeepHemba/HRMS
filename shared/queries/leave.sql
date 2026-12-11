-- ---- leave types ----
-- name: ListLeaveTypes :many
SELECT * FROM leave_types ORDER BY code;

-- name: GetLeaveType :one
SELECT * FROM leave_types WHERE id = $1;

-- name: CreateLeaveType :one
INSERT INTO leave_types (company_id, code, name, paid, tracked, accrual, annual_days, carry_forward_max,
    half_day_allowed, gender, max_consecutive_days, count_weekly_offs)
VALUES (@company_id, @code, @name, @paid, @tracked, @accrual, @annual_days, @carry_forward_max,
    @half_day_allowed, sqlc.narg(gender), sqlc.narg(max_consecutive_days), @count_weekly_offs)
RETURNING *;

-- name: UpdateLeaveType :one
UPDATE leave_types SET name = @name, paid = @paid, tracked = @tracked, accrual = @accrual, annual_days = @annual_days,
    carry_forward_max = @carry_forward_max, half_day_allowed = @half_day_allowed, gender = sqlc.narg(gender),
    max_consecutive_days = sqlc.narg(max_consecutive_days), count_weekly_offs = @count_weekly_offs, active = @active
WHERE id = @id RETURNING *;

-- name: SeedDefaultLeaveTypes :exec
SELECT seed_default_leave_types($1);

-- name: ListCompaniesWithoutLeaveTypes :many
SELECT c.id FROM companies c
WHERE c.status = 'ACTIVE' AND NOT EXISTS (SELECT 1 FROM leave_types t WHERE t.company_id = c.id);

-- ---- holidays ----
-- name: ListHolidays :many
SELECT h.*, l.name AS location_name FROM holidays h LEFT JOIN locations l ON l.id = h.location_id
WHERE h.holiday_date BETWEEN @from_date AND @to_date ORDER BY h.holiday_date, h.name;

-- name: CreateHoliday :one
INSERT INTO holidays (company_id, holiday_date, name, kind, location_id)
VALUES (@company_id, @holiday_date, @name, @kind, sqlc.narg(location_id)) RETURNING *;

-- name: DeleteHoliday :one
DELETE FROM holidays WHERE id = $1 RETURNING *;

-- name: ListPublicHolidayDates :many
-- Public holidays that apply to an employee: company-wide ones and those of their location.
SELECT DISTINCT holiday_date FROM holidays
WHERE kind = 'PUBLIC' AND holiday_date BETWEEN @from_date AND @to_date
  AND (location_id IS NULL OR location_id = sqlc.narg(location_id)::uuid);

-- ---- applications ----
-- name: InsertLeaveApp :one
INSERT INTO leave_applications (company_id, employee_id, leave_type_id, from_date, to_date, half_day, days, reason)
VALUES (@company_id, @employee_id, @leave_type_id, @from_date, @to_date, @half_day, @days, @reason) RETURNING *;

-- name: GetLeaveAppForUpdate :one
SELECT * FROM leave_applications WHERE id = $1 FOR UPDATE;

-- name: DecideLeaveApp :one
UPDATE leave_applications SET status = @status, decided_by = @decided_by, decided_at = now(), remarks = sqlc.narg(remarks)
WHERE id = @id AND status = 'PENDING' RETURNING *;

-- name: CancelLeaveApp :one
UPDATE leave_applications SET status = 'CANCELLED', decided_by = @decided_by, decided_at = now(), remarks = sqlc.narg(remarks)
WHERE id = @id AND status IN ('PENDING', 'APPROVED') RETURNING *;

-- name: InsertLeaveDay :exec
INSERT INTO leave_days (company_id, application_id, employee_id, day, slot) VALUES ($1, $2, $3, $4, $5);

-- name: DeactivateLeaveDays :many
UPDATE leave_days SET active = false WHERE application_id = $1 AND active RETURNING day;

-- name: ListFullLeaveDays :many
-- Dates of an application where both halves are on leave.
SELECT day FROM leave_days WHERE application_id = $1 AND active GROUP BY day HAVING count(*) = 2 ORDER BY day;

-- name: CountLeaveSlots :one
SELECT count(*)::int FROM leave_days WHERE employee_id = $1 AND day = $2 AND active;

-- name: ListLeaveApps :many
SELECT a.*, e.emp_code, trim(e.first_name || ' ' || e.last_name)::text AS employee_name, t.code AS type_code, t.name AS type_name
FROM leave_applications a
JOIN employees e ON e.id = a.employee_id
JOIN leave_types t ON t.id = a.leave_type_id
WHERE (sqlc.narg(status)::leave_status IS NULL OR a.status = sqlc.narg(status))
  AND (sqlc.narg(employee_id)::uuid IS NULL OR a.employee_id = sqlc.narg(employee_id))
  AND (sqlc.narg(scope_supervisor)::uuid IS NULL OR e.supervisor_id = sqlc.narg(scope_supervisor))
  AND a.to_date >= @from_date AND a.from_date <= @to_date
ORDER BY a.created_at DESC LIMIT 500;

-- ---- ledger ----
-- name: InsertLedger :exec
INSERT INTO leave_ledger (company_id, employee_id, leave_type_id, year, txn, period, qty, application_id, note, created_by)
VALUES (@company_id, @employee_id, @leave_type_id, @year, @txn, @period, @qty, sqlc.narg(application_id), sqlc.narg(note), sqlc.narg(created_by));

-- name: InsertLedgerOnce :execrows
INSERT INTO leave_ledger (company_id, employee_id, leave_type_id, year, txn, period, qty, note)
VALUES (@company_id, @employee_id, @leave_type_id, @year, @txn, @period, @qty, sqlc.narg(note))
ON CONFLICT (employee_id, leave_type_id, year, txn, period) WHERE txn IN ('ACCRUAL', 'CARRY_IN', 'LAPSE') DO NOTHING;

-- name: LeaveBalance :one
SELECT COALESCE(sum(qty), 0)::float8 AS balance FROM leave_ledger WHERE employee_id = $1 AND leave_type_id = $2 AND year = $3;

-- name: LeaveBalances :many
-- Per leave type for one employee-year: ledger balance plus pending/approved day totals.
SELECT t.id AS leave_type_id, t.code, t.name, t.paid, t.tracked,
       COALESCE((SELECT sum(l.qty) FROM leave_ledger l WHERE l.employee_id = @employee_id AND l.leave_type_id = t.id AND l.year = @year), 0)::float8 AS balance,
       COALESCE((SELECT sum(a.days) FROM leave_applications a WHERE a.employee_id = @employee_id AND a.leave_type_id = t.id
                 AND a.status = 'PENDING' AND extract(year FROM a.from_date) = @year), 0)::float8 AS pending_days,
       COALESCE((SELECT sum(a.days) FROM leave_applications a WHERE a.employee_id = @employee_id AND a.leave_type_id = t.id
                 AND a.status = 'APPROVED' AND extract(year FROM a.from_date) = @year), 0)::float8 AS taken_days
FROM leave_types t WHERE t.active ORDER BY t.code;

-- name: ListAccrualCandidates :many
-- Every active employee crossed with every active, tracked, accruing leave type they qualify for.
SELECT e.id AS employee_id, e.company_id, e.doj, c.timezone, t.id AS leave_type_id, t.accrual, t.annual_days, t.carry_forward_max
FROM employees e
JOIN companies c ON c.id = e.company_id AND c.status = 'ACTIVE'
JOIN leave_types t ON t.company_id = e.company_id AND t.active AND t.tracked AND t.accrual <> 'NONE'
WHERE e.status IN ('ACTIVE', 'ON_NOTICE') AND (t.gender IS NULL OR t.gender = e.gender)
ORDER BY e.company_id, e.id;

-- ---- attendance integration ----
-- name: UpsertLeaveDaily :exec
INSERT INTO att_daily (company_id, employee_id, business_date, status) VALUES ($1, $2, $3, 'LEAVE')
ON CONFLICT (employee_id, business_date) DO UPDATE SET status = 'LEAVE', updated_at = now() WHERE att_daily.worked_min = 0 AND att_daily.source = 'EMPLOYEE_PUNCH';

-- name: DeleteLeaveDaily :exec
DELETE FROM att_daily WHERE employee_id = $1 AND business_date = $2 AND status = 'LEAVE' AND source = 'EMPLOYEE_PUNCH';

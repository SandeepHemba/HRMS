-- name: NextEmployeeSeq :one
-- Atomic per-(company, scope, year) counter; the row lock serialises concurrent hires.
INSERT INTO employee_id_sequences (company_id, scope_key, year, next_val)
VALUES (@company_id, @scope_key, @year, 1)
ON CONFLICT (company_id, scope_key, year)
DO UPDATE SET next_val = employee_id_sequences.next_val + 1
RETURNING next_val;

-- name: CreateEmployee :one
INSERT INTO employees (
    company_id, user_id, emp_code, first_name, last_name, gender, dob, email, mobile,
    department_id, designation_id, location_id, project_id, shift_id, supervisor_id, doj, created_by
) VALUES (
    @company_id, @user_id, @emp_code, @first_name, @last_name, sqlc.narg(gender), sqlc.narg(dob), sqlc.narg(email)::citext, sqlc.narg(mobile),
    sqlc.narg(department_id), @designation_id, sqlc.narg(location_id), sqlc.narg(project_id), sqlc.narg(shift_id), sqlc.narg(supervisor_id), @doj, sqlc.narg(created_by)
) RETURNING *;

-- name: GetEmployeeRow :one
SELECT e.*, u.role AS user_role, u.status AS user_status,
       d.name AS department_name, g.name AS designation_name, l.name AS location_name, s.name AS shift_name,
       pr.code AS project_code, pr.name AS project_name,
       sup.emp_code AS supervisor_code, COALESCE(trim(sup.first_name || ' ' || sup.last_name), '')::text AS supervisor_name
FROM employees e
JOIN users u ON u.id = e.user_id
LEFT JOIN departments  d   ON d.id = e.department_id
LEFT JOIN designations g   ON g.id = e.designation_id
LEFT JOIN locations    l   ON l.id = e.location_id
LEFT JOIN shifts       s   ON s.id = e.shift_id
LEFT JOIN projects     pr  ON pr.id = e.project_id
LEFT JOIN employees    sup ON sup.id = e.supervisor_id
WHERE e.id = $1;

-- name: GetEmployeeByUser :one
SELECT * FROM employees WHERE user_id = $1;

-- name: GetEmployeeForUpdate :one
SELECT * FROM employees WHERE id = $1 FOR UPDATE;

-- name: ListEmployeeRows :many
SELECT e.*, u.role AS user_role, u.status AS user_status,
       d.name AS department_name, g.name AS designation_name, l.name AS location_name, s.name AS shift_name,
       pr.code AS project_code, pr.name AS project_name,
       sup.emp_code AS supervisor_code, COALESCE(trim(sup.first_name || ' ' || sup.last_name), '')::text AS supervisor_name,
       count(*) OVER()::bigint AS total
FROM employees e
JOIN users u ON u.id = e.user_id
LEFT JOIN departments  d   ON d.id = e.department_id
LEFT JOIN designations g   ON g.id = e.designation_id
LEFT JOIN locations    l   ON l.id = e.location_id
LEFT JOIN shifts       s   ON s.id = e.shift_id
LEFT JOIN projects     pr  ON pr.id = e.project_id
LEFT JOIN employees    sup ON sup.id = e.supervisor_id
WHERE (sqlc.narg(status)::employee_status IS NULL OR e.status = sqlc.narg(status))
  AND (sqlc.narg(department_id)::uuid IS NULL OR e.department_id = sqlc.narg(department_id))
  AND (sqlc.narg(project_id)::uuid IS NULL OR e.project_id = sqlc.narg(project_id))
  AND (sqlc.narg(supervisor_id)::uuid IS NULL OR e.supervisor_id = sqlc.narg(supervisor_id))
  AND (sqlc.narg(scope_supervisor)::uuid IS NULL OR e.supervisor_id = sqlc.narg(scope_supervisor))
  AND (sqlc.narg(q)::text IS NULL
       OR e.emp_code ILIKE '%' || sqlc.narg(q) || '%'
       OR (e.first_name || ' ' || e.last_name) ILIKE '%' || sqlc.narg(q) || '%')
ORDER BY e.emp_code
LIMIT @page_size OFFSET @page_offset;

-- name: UpdateEmployee :one
UPDATE employees SET
    first_name = @first_name, last_name = @last_name, gender = sqlc.narg(gender), dob = sqlc.narg(dob),
    email = sqlc.narg(email)::citext, mobile = sqlc.narg(mobile),
    department_id = sqlc.narg(department_id), designation_id = @designation_id,
    location_id = sqlc.narg(location_id), project_id = sqlc.narg(project_id), shift_id = sqlc.narg(shift_id), supervisor_id = sqlc.narg(supervisor_id)
WHERE id = @id RETURNING *;

-- name: SetEmployeeExit :one
UPDATE employees SET status = @status, exit_date = sqlc.narg(exit_date), exit_reason = sqlc.narg(exit_reason)
WHERE id = @id RETURNING *;

-- name: GetEmployeeByID :one
SELECT * FROM employees WHERE id = $1;

-- name: GetEmployeeByCode :one
SELECT * FROM employees WHERE upper(emp_code) = upper($1);

-- name: EmployeeSupervisorUser :one
-- The user account of an employee's supervisor (for notification fallback e-mail).
SELECT su.email::text AS email, se.id AS supervisor_employee_id
FROM employees e
JOIN employees se ON se.id = e.supervisor_id
JOIN users su ON su.id = se.user_id
WHERE e.id = $1;

-- name: ListCompanyAdminEmails :many
SELECT email::text AS email FROM users
WHERE company_id = $1 AND role = 'COMPANY_ADMIN' AND status = 'ACTIVE' AND email IS NOT NULL;

-- name: InsertEmployeeMovement :one
INSERT INTO employee_transfers_promotions (
    company_id, employee_id, type, effective_date,
    old_department_id, new_department_id, old_designation_id, new_designation_id, old_location_id, new_location_id,
    old_project_id, new_project_id, old_supervisor_id, new_supervisor_id, remarks, source, approved_by
) VALUES (
    @company_id, @employee_id, @type, @effective_date,
    sqlc.narg(old_department_id), sqlc.narg(new_department_id), sqlc.narg(old_designation_id), sqlc.narg(new_designation_id), sqlc.narg(old_location_id), sqlc.narg(new_location_id),
    sqlc.narg(old_project_id), sqlc.narg(new_project_id), sqlc.narg(old_supervisor_id), sqlc.narg(new_supervisor_id), @remarks, @source, sqlc.narg(approved_by)
) RETURNING id;

-- name: ListEmployeeMovements :many
SELECT m.id, m.type, m.effective_date, m.remarks, m.source, m.created_at,
       m.old_department_id, m.new_department_id, m.old_designation_id, m.new_designation_id, m.old_location_id, m.new_location_id,
       m.old_project_id, m.new_project_id, m.old_supervisor_id, m.new_supervisor_id,
       od.name AS old_department, nd.name AS new_department, og.name AS old_designation, ng.name AS new_designation,
       ol.name AS old_location, nl.name AS new_location, op.code AS old_project, np.code AS new_project,
       COALESCE(trim(os.first_name || ' ' || os.last_name), '')::text AS old_supervisor,
       COALESCE(trim(ns.first_name || ' ' || ns.last_name), '')::text AS new_supervisor,
       COALESCE(au.full_name, '')::text AS approved_by_name
FROM employee_transfers_promotions m
LEFT JOIN departments  od ON od.id = m.old_department_id  LEFT JOIN departments  nd ON nd.id = m.new_department_id
LEFT JOIN designations og ON og.id = m.old_designation_id LEFT JOIN designations ng ON ng.id = m.new_designation_id
LEFT JOIN locations    ol ON ol.id = m.old_location_id    LEFT JOIN locations    nl ON nl.id = m.new_location_id
LEFT JOIN projects     op ON op.id = m.old_project_id     LEFT JOIN projects     np ON np.id = m.new_project_id
LEFT JOIN employees    os ON os.id = m.old_supervisor_id  LEFT JOIN employees    ns ON ns.id = m.new_supervisor_id
LEFT JOIN users        au ON au.id = m.approved_by
WHERE m.employee_id = @employee_id
ORDER BY m.effective_date DESC, m.created_at DESC;

-- name: UpdateEmployeePlacement :exec
UPDATE employees SET department_id = sqlc.narg(department_id), designation_id = @designation_id, location_id = sqlc.narg(location_id),
    project_id = sqlc.narg(project_id), supervisor_id = sqlc.narg(supervisor_id)
WHERE id = @id;

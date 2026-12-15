-- Org masters (RLS scopes every statement to the caller's company)

-- name: ListDepartments :many
SELECT * FROM departments ORDER BY code;

-- name: GetDepartment :one
SELECT * FROM departments WHERE id = $1;

-- name: CreateDepartment :one
INSERT INTO departments (company_id, code, name, parent_id) VALUES (@company_id, @code, @name, sqlc.narg(parent_id)) RETURNING *;

-- name: UpdateDepartment :one
UPDATE departments SET name = @name, parent_id = sqlc.narg(parent_id), active = @active WHERE id = @id RETURNING *;

-- name: ListDesignations :many
SELECT * FROM designations ORDER BY code;

-- name: GetDesignation :one
SELECT * FROM designations WHERE id = $1;

-- name: CreateDesignation :one
INSERT INTO designations (company_id, code, name, id_prefix) VALUES (@company_id, @code, @name, @id_prefix) RETURNING *;

-- name: UpdateDesignation :one
UPDATE designations SET name = @name, id_prefix = @id_prefix, active = @active WHERE id = @id RETURNING *;

-- name: ListLocations :many
SELECT * FROM locations ORDER BY code;

-- name: GetLocation :one
SELECT * FROM locations WHERE id = $1;

-- name: CreateLocation :one
INSERT INTO locations (company_id, code, name, address, capture_gps) VALUES (@company_id, @code, @name, @address, @capture_gps) RETURNING *;

-- name: UpdateLocation :one
UPDATE locations SET name = @name, address = @address, capture_gps = @capture_gps, active = @active WHERE id = @id RETURNING *;

-- name: ListProjects :many
SELECT p.*, l.name AS location_name,
       (SELECT count(*) FROM employees e WHERE e.project_id = p.id AND e.status <> 'EXITED')::bigint AS employee_count
FROM projects p LEFT JOIN locations l ON l.id = p.location_id
ORDER BY p.code;

-- name: GetProject :one
SELECT * FROM projects WHERE id = $1;

-- name: CreateProject :one
INSERT INTO projects (company_id, code, name, client_name, location_id, start_date, end_date, status)
VALUES (@company_id, @code, @name, @client_name, sqlc.narg(location_id), sqlc.narg(start_date), sqlc.narg(end_date), @status) RETURNING *;

-- name: UpdateProject :one
UPDATE projects SET name = @name, client_name = @client_name, location_id = sqlc.narg(location_id),
       start_date = sqlc.narg(start_date), end_date = sqlc.narg(end_date), status = @status
WHERE id = @id RETURNING *;

-- name: ListShifts :many
SELECT * FROM shifts ORDER BY code;

-- name: GetShift :one
SELECT * FROM shifts WHERE id = $1;

-- name: CreateShift :one
INSERT INTO shifts (company_id, code, name, start_time, end_time, grace_in_min, half_day_min, full_day_min, weekly_off) VALUES (@company_id, @code, @name, @start_time, @end_time, @grace_in_min, @half_day_min, @full_day_min, @weekly_off) RETURNING *;

-- name: UpdateShift :one
UPDATE shifts SET name = @name, start_time = @start_time, end_time = @end_time, grace_in_min = @grace_in_min, half_day_min = @half_day_min, full_day_min = @full_day_min, weekly_off = @weekly_off, active = @active WHERE id = @id RETURNING *;

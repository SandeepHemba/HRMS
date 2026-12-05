-- name: CreateUser :one
INSERT INTO users (
    company_id, role, status, full_name, email, mobile, employee_code,
    password_hash, must_change_password
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9
)
RETURNING *;

-- name: GetUserByID :one
SELECT * FROM users WHERE id = $1;

-- name: GetUserByIDForUpdate :one
SELECT * FROM users WHERE id = $1 FOR UPDATE;

-- name: FindUserForLogin :one
-- company_id NULL resolves platform administrators (company_id IS NULL).
SELECT * FROM users
WHERE company_id IS NOT DISTINCT FROM sqlc.narg(company_id)::uuid
  AND (
        (sqlc.narg(email)::citext IS NOT NULL AND email = sqlc.narg(email)::citext)
     OR (sqlc.narg(mobile)::text  IS NOT NULL AND mobile = sqlc.narg(mobile)::text)
     OR (sqlc.narg(employee_code)::text IS NOT NULL AND employee_code = sqlc.narg(employee_code)::text)
  )
LIMIT 1;

-- name: RecordLoginFailure :one
UPDATE users
SET failed_attempts = failed_attempts + 1,
    locked_until = CASE
        WHEN failed_attempts + 1 >= @max_attempts::int
        THEN now() + make_interval(secs => @lock_seconds::int)
        ELSE locked_until END
WHERE id = @id
RETURNING failed_attempts, locked_until;

-- name: RecordLoginSuccess :exec
UPDATE users
SET failed_attempts = 0, locked_until = NULL, last_login_at = now()
WHERE id = $1;

-- name: SetTOTPSecret :exec
UPDATE users SET totp_secret_enc = $2, totp_enabled = false WHERE id = $1;

-- name: EnableTOTP :exec
UPDATE users SET totp_enabled = true WHERE id = $1 AND totp_secret_enc IS NOT NULL;

-- name: DisableTOTP :exec
UPDATE users SET totp_enabled = false, totp_secret_enc = NULL WHERE id = $1;

-- name: CountPlatformAdmins :one
SELECT count(*) FROM users WHERE role = 'PLATFORM_ADMIN';

-- name: ListPlatformAdminEmails :many
SELECT email::text AS email FROM users
WHERE role = 'PLATFORM_ADMIN' AND status = 'ACTIVE' AND email IS NOT NULL;

-- name: SetPassword :exec
UPDATE users
SET password_hash = @password_hash, must_change_password = @must_change,
    password_changed_at = now(), failed_attempts = 0, locked_until = NULL
WHERE id = @id;

-- name: UpdateUserProfile :exec
UPDATE users SET full_name = @full_name, email = sqlc.narg(email)::citext, mobile = sqlc.narg(mobile)::text WHERE id = @id;

-- name: SetUserStatus :exec
UPDATE users SET status = @status WHERE id = @id;

-- name: SetUserRole :exec
UPDATE users SET role = @role WHERE id = @id;

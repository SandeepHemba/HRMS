-- name: CreateSession :one
INSERT INTO user_sessions (
    id, company_id, user_id, family_id, refresh_token_hash,
    user_agent, ip_address, totp_setup_pending, expires_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9
)
RETURNING *;

-- name: GetSessionByTokenHashForUpdate :one
SELECT * FROM user_sessions WHERE refresh_token_hash = $1 FOR UPDATE;

-- name: RevokeSession :exec
UPDATE user_sessions
SET revoked_at = now(), revoked_reason = $2
WHERE id = $1 AND revoked_at IS NULL;

-- name: RevokeSessionFamily :many
UPDATE user_sessions
SET revoked_at = now(), revoked_reason = $2
WHERE family_id = $1 AND revoked_at IS NULL
RETURNING id;

-- name: RevokeUserSessions :many
UPDATE user_sessions
SET revoked_at = now(), revoked_reason = $2
WHERE user_id = $1 AND revoked_at IS NULL
RETURNING id;

-- name: TouchSession :exec
UPDATE user_sessions SET last_used_at = now() WHERE id = $1;

-- name: ClearSessionTOTPPending :exec
UPDATE user_sessions SET totp_setup_pending = false WHERE user_id = $1 AND revoked_at IS NULL;

-- name: DeleteExpiredSessions :execrows
DELETE FROM user_sessions
WHERE expires_at < now() - interval '7 days';

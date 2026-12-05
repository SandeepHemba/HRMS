-- name: InsertOutboxEvent :exec
INSERT INTO outbox_events (id, company_id, subject, payload)
VALUES ($1, $2, $3, $4);

-- name: ClaimDueOutboxEvents :many
SELECT * FROM outbox_events
WHERE published_at IS NULL AND failed_at IS NULL AND next_attempt_at <= now()
ORDER BY created_at
LIMIT $1
FOR UPDATE SKIP LOCKED;

-- name: MarkOutboxPublished :exec
UPDATE outbox_events SET published_at = now(), last_error = NULL WHERE id = $1;

-- name: MarkOutboxAttemptFailed :exec
UPDATE outbox_events
SET attempts = attempts + 1,
    last_error = @last_error,
    next_attempt_at = now() + make_interval(secs => @backoff_seconds::int),
    failed_at = CASE WHEN attempts + 1 >= @max_attempts::int THEN now() ELSE NULL END
WHERE id = @id;

-- name: DeletePublishedOutboxBefore :execrows
DELETE FROM outbox_events WHERE published_at IS NOT NULL AND published_at < $1;

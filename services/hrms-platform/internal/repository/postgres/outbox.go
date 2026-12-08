// Package postgres implements the platform's storage interfaces on PostgreSQL. All statements
// are the parameterized sqlc queries in shared/db; each unit of work runs in one system-context
// transaction (outbox and session maintenance are cross-tenant by nature).
package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-platform/internal/domain/outbox"
	"github.com/SandeepHemba/HRMS/shared/db"
	pg "github.com/SandeepHemba/HRMS/shared/platform/postgres"
)

// OutboxUoW runs outbox claim/publish/mark steps atomically.
type OutboxUoW struct{ DB *pg.DB }

func (u OutboxUoW) Do(ctx context.Context, fn func(ctx context.Context, tx outbox.Tx) error) error {
	return u.DB.WithSystemTx(ctx, func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		return fn(ctx, outboxTx{q})
	})
}

type outboxTx struct{ q *db.Queries }

func (t outboxTx) ClaimDue(ctx context.Context, limit int32) ([]outbox.Event, error) {
	rows, err := t.q.ClaimDueOutboxEvents(ctx, limit)
	if err != nil {
		return nil, err
	}
	out := make([]outbox.Event, len(rows))
	for i, r := range rows {
		out[i] = outbox.Event{ID: r.ID, Subject: r.Subject, Payload: r.Payload, Attempts: r.Attempts}
	}
	return out, nil
}

func (t outboxTx) MarkPublished(ctx context.Context, id uuid.UUID) error {
	return t.q.MarkOutboxPublished(ctx, id)
}

func (t outboxTx) MarkFailed(ctx context.Context, id uuid.UUID, lastError string, backoffSeconds, maxAttempts int32) error {
	return t.q.MarkOutboxAttemptFailed(ctx, db.MarkOutboxAttemptFailedParams{
		ID: id, LastError: &lastError, BackoffSeconds: backoffSeconds, MaxAttempts: maxAttempts,
	})
}

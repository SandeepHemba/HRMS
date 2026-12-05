// Package outbox implements the transactional outbox: events are inserted in the
// same transaction as the state change and relayed to NATS JetStream by hrms-platform.
package outbox

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/platform/postgres"
)

// Enqueue stores an event in the caller's transaction.
func Enqueue(ctx context.Context, q *db.Queries, companyID *uuid.UUID, subject string, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("outbox: marshal %s: %w", subject, err)
	}
	if err := q.InsertOutboxEvent(ctx, db.InsertOutboxEventParams{
		ID: uuid.New(), CompanyID: companyID, Subject: subject, Payload: b,
	}); err != nil {
		return fmt.Errorf("outbox: insert %s: %w", subject, err)
	}
	return nil
}

// Purge removes published events older than retention.
func Purge(ctx context.Context, d *postgres.DB, retention time.Duration) (int64, error) {
	var n int64
	err := d.WithSystemTx(ctx, func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		var e error
		n, e = q.DeletePublishedOutboxBefore(ctx, ptr(time.Now().Add(-retention)))
		return e
	})
	return n, err
}

func ptr[T any](v T) *T { return &v }

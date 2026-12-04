// Package outbox implements the transactional outbox: events are inserted in the
// same transaction as the state change and relayed to NATS JetStream by the worker.
package outbox

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/backend/internal/db"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/nats"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/postgres"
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

// Relay polls due events and publishes them with Nats-Msg-Id = event id, so a retry
// after a crash between publish and commit is de-duplicated by JetStream.
type Relay struct {
	DB          *postgres.DB
	NATS        *nats.Client
	Log         *slog.Logger
	Batch       int32
	MaxAttempts int32
	Interval    time.Duration
}

func (r *Relay) Run(ctx context.Context) {
	if r.Batch == 0 {
		r.Batch = 50
	}
	if r.MaxAttempts == 0 {
		r.MaxAttempts = 10
	}
	if r.Interval == 0 {
		r.Interval = time.Second
	}
	t := time.NewTicker(r.Interval)
	defer t.Stop()
	for {
		if n, err := r.drain(ctx); err != nil {
			r.Log.ErrorContext(ctx, "outbox relay", "error", err)
		} else if n == int(r.Batch) {
			continue // more work pending, don't wait for the next tick
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (r *Relay) drain(ctx context.Context) (int, error) {
	n := 0
	err := r.DB.WithSystemTx(ctx, func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		evs, err := q.ClaimDueOutboxEvents(ctx, r.Batch)
		if err != nil {
			return err
		}
		n = len(evs)
		for _, ev := range evs {
			pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			perr := r.NATS.Publish(pctx, ev.Subject, ev.ID.String(), ev.Payload)
			cancel()
			if perr != nil {
				backoff := int32(min(300, 1<<min(ev.Attempts+1, 8)))
				msg := perr.Error()
				if err := q.MarkOutboxAttemptFailed(ctx, db.MarkOutboxAttemptFailedParams{
					ID: ev.ID, LastError: &msg, BackoffSeconds: backoff, MaxAttempts: r.MaxAttempts,
				}); err != nil {
					return err
				}
				continue
			}
			if err := q.MarkOutboxPublished(ctx, ev.ID); err != nil {
				return err
			}
		}
		return nil
	})
	return n, err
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

// Package outbox is the relay's business logic: claim due events, publish each to the message
// bus keyed by its event id, and record success or a backed-off failure. It has no SQL and no
// NATS imports; storage and the bus are interfaces.
package outbox

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
)

// Event is one row of the transactional outbox.
type Event struct {
	ID       uuid.UUID
	Subject  string
	Payload  []byte
	Attempts int32
}

// Publisher puts an event on the bus. msgID makes a retry after a crash between publish and
// commit idempotent (JetStream de-duplicates on it).
type Publisher interface {
	Publish(ctx context.Context, subject, msgID string, payload []byte) error
}

// Tx is one open claim transaction. Rows claimed by ClaimDue stay locked until the
// surrounding UnitOfWork commits, so concurrent relays never publish the same event twice.
type Tx interface {
	ClaimDue(ctx context.Context, limit int32) ([]Event, error)
	MarkPublished(ctx context.Context, id uuid.UUID) error
	MarkFailed(ctx context.Context, id uuid.UUID, lastError string, backoffSeconds, maxAttempts int32) error
}

// UnitOfWork runs fn in a single database transaction.
type UnitOfWork interface {
	Do(ctx context.Context, fn func(ctx context.Context, tx Tx) error) error
}

// Relay drains the outbox.
type Relay struct {
	UoW         UnitOfWork
	Bus         Publisher
	Log         *slog.Logger
	Batch       int32
	MaxAttempts int32
	Interval    time.Duration
}

// WithDefaults fills the zero values with the production defaults.
func (r *Relay) WithDefaults() *Relay {
	if r.Batch == 0 {
		r.Batch = 50
	}
	if r.MaxAttempts == 0 {
		r.MaxAttempts = 10
	}
	if r.Interval == 0 {
		r.Interval = time.Second
	}
	return r
}

// Backoff is the retry delay in seconds after the given number of failed attempts: 2^(attempts+1), in practice
// capped at 256 (the shift is limited to 8 bits before the 300 s ceiling can apply; kept as originally deployed).
func Backoff(attempts int32) int32 { return int32(min(300, 1<<min(attempts+1, 8))) }

// Drain publishes one batch and reports how many events were claimed.
func (r *Relay) Drain(ctx context.Context) (int, error) {
	n := 0
	err := r.UoW.Do(ctx, func(ctx context.Context, tx Tx) error {
		evs, err := tx.ClaimDue(ctx, r.Batch)
		if err != nil {
			return err
		}
		n = len(evs)
		for _, ev := range evs {
			pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			perr := r.Bus.Publish(pctx, ev.Subject, ev.ID.String(), ev.Payload)
			cancel()
			if perr != nil {
				if err := tx.MarkFailed(ctx, ev.ID, perr.Error(), Backoff(ev.Attempts), r.MaxAttempts); err != nil {
					return err
				}
				continue
			}
			if err := tx.MarkPublished(ctx, ev.ID); err != nil {
				return err
			}
		}
		return nil
	})
	return n, err
}

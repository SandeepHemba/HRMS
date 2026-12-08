// Package worker runs the platform's background loops: the outbox relay, the NATS JetStream
// notification consumers and housekeeping. Each loop stops when its context ends.
package worker

import (
	"context"
	"time"

	"github.com/SandeepHemba/HRMS/services/hrms-platform/internal/domain/outbox"
)

// RunRelay drains the outbox every interval, immediately re-draining while batches come back full.
func RunRelay(ctx context.Context, r *outbox.Relay) {
	r.WithDefaults()
	t := time.NewTicker(r.Interval)
	defer t.Stop()
	for {
		if n, err := r.Drain(ctx); err != nil {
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

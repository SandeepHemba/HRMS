package worker

import (
	"context"
	"log/slog"
	"time"

	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/domain/attnotify"
)

// Notifier evaluates the attendance notification rules of every company once a minute. Passes are idempotent: the
// delivery log's dedupe key stops a reminder repeating, so overlapping workers or a restart cannot double-send.
type Notifier struct {
	Svc      *attnotify.Service
	Log      *slog.Logger
	Interval time.Duration
}

// Run evaluates every Interval until ctx is cancelled.
func (n *Notifier) Run(ctx context.Context) {
	iv := n.Interval
	if iv <= 0 {
		iv = time.Minute
	}
	t := time.NewTicker(iv)
	defer t.Stop()
	for {
		if r, err := n.Svc.RunAll(ctx); err != nil {
			n.Log.ErrorContext(ctx, "attendance notifications", "error", err)
		} else if r.Queued+r.Skipped > 0 {
			n.Log.InfoContext(ctx, "attendance notifications", "queued", r.Queued, "skipped", r.Skipped)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

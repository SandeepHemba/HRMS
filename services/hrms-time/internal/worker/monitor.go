// Package worker runs hrms-time's background jobs: the 24-hour attendance monitor, leave
// accrual and the default-leave-types sweep and consumer. Workers only schedule and
// report; the rules live in the domain services they call.
package worker

import (
	"context"
	"log/slog"
	"time"

	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/domain/attendance"
)

// Monitor enforces the auto-absent rule and raises check-out reminders. Every pass is
// idempotent and safe to run on several workers at once: the domain claims rows with
// FOR UPDATE SKIP LOCKED and a session leaves the OPEN state in the same transaction that
// raises its event.
type Monitor struct {
	Svc      *attendance.Service
	Log      *slog.Logger
	Interval time.Duration
	Batch    int
	// Now is retained for callers that inject a clock into a copy of the monitor. The
	// monitor itself decides from the deadlines stored in the database, not from this clock.
	Now func() time.Time
}

// Run executes passes every Interval until ctx is cancelled.
func (m *Monitor) Run(ctx context.Context) {
	iv := m.Interval
	if iv <= 0 {
		iv = 30 * time.Second
	}
	t := time.NewTicker(iv)
	defer t.Stop()
	for {
		if r, a, err := m.RunOnce(ctx); err != nil {
			m.Log.ErrorContext(ctx, "attendance monitor", "error", err)
		} else if r+a > 0 {
			m.Log.InfoContext(ctx, "attendance monitor", "reminders", r, "auto_absent", a)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// RunOnce drains all due reminders and expired sessions and reports the counts.
func (m *Monitor) RunOnce(ctx context.Context) (reminders, marked int, err error) {
	batch := m.Batch
	if batch <= 0 {
		batch = attendance.DefaultBatch
	}
	for {
		var n int
		if n, err = m.Svc.SendReminders(ctx, batch); err != nil {
			return
		}
		reminders += n
		if n < batch {
			break
		}
	}
	for {
		var n int
		if n, err = m.Svc.MarkExpired(ctx, batch); err != nil {
			return
		}
		marked += n
		if n < batch {
			break
		}
	}
	return
}

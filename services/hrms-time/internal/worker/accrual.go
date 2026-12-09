package worker

import (
	"context"
	"log/slog"
	"time"

	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/domain/leave"
)

// Accrual runs the leave-accrual job on a schedule.
type Accrual struct {
	Svc      *leave.Accrual
	Log      *slog.Logger
	Interval time.Duration
}

// Run executes passes every Interval until ctx is cancelled.
func (a *Accrual) Run(ctx context.Context) {
	iv := a.Interval
	if iv <= 0 {
		iv = time.Hour
	}
	t := time.NewTicker(iv)
	defer t.Stop()
	for {
		if n, err := a.RunOnce(ctx); err != nil {
			a.Log.ErrorContext(ctx, "leave accrual", "error", err)
		} else if n > 0 {
			a.Log.InfoContext(ctx, "leave accrual", "ledger_entries", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// RunOnce processes every active employee and returns the number of new ledger lines.
func (a *Accrual) RunOnce(ctx context.Context) (int, error) { return a.Svc.Run(ctx) }

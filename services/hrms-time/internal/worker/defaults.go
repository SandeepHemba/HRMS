package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/domain/defaults"
	"github.com/SandeepHemba/HRMS/shared/events"
	"github.com/SandeepHemba/HRMS/shared/platform/nats"
)

// Defaults gives newly approved companies their standard leave types: it consumes
// hrms.company.approved and also sweeps periodically.
type Defaults struct {
	Svc      *defaults.Seeder
	Log      *slog.Logger
	Interval time.Duration
}

// Handle consumes hrms.company.approved.
func (d *Defaults) Handle(ctx context.Context, m jetstream.Msg) error {
	var ev events.CompanyEvent
	if err := json.Unmarshal(m.Data(), &ev); err != nil {
		return &nats.TermError{Err: fmt.Errorf("decode %s: %w", m.Subject(), err)}
	}
	return d.Svc.Seed(ctx, ev.CompanyID)
}

// RunOnce seeds every ACTIVE company that has no leave types yet and returns how many.
func (d *Defaults) RunOnce(ctx context.Context) (int, error) { return d.Svc.SeedMissing(ctx) }

// Run sweeps every Interval until ctx is cancelled.
func (d *Defaults) Run(ctx context.Context) {
	iv := d.Interval
	if iv <= 0 {
		iv = time.Hour
	}
	t := time.NewTicker(iv)
	defer t.Stop()
	for {
		if n, err := d.RunOnce(ctx); err != nil {
			d.Log.ErrorContext(ctx, "leave defaults sweep", "error", err)
		} else if n > 0 {
			d.Log.InfoContext(ctx, "leave defaults seeded", "companies", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

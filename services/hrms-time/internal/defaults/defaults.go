// Package defaults gives every newly approved company its standard leave types. It
// reacts to hrms.company.approved and also sweeps periodically, so a missed event or
// a company approved before this service existed is repaired.
package defaults

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/events"
	"github.com/SandeepHemba/HRMS/shared/platform/nats"
	"github.com/SandeepHemba/HRMS/shared/platform/postgres"
)

type Seeder struct {
	DB       *postgres.DB
	Log      *slog.Logger
	Interval time.Duration
}

func (s *Seeder) seed(ctx context.Context, company uuid.UUID) error {
	return s.DB.WithSystemTx(ctx, func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		return q.SeedDefaultLeaveTypes(ctx, company)
	})
}

// Handle consumes hrms.company.approved.
func (s *Seeder) Handle(ctx context.Context, m jetstream.Msg) error {
	var ev events.CompanyEvent
	if err := json.Unmarshal(m.Data(), &ev); err != nil {
		return &nats.TermError{Err: fmt.Errorf("decode %s: %w", m.Subject(), err)}
	}
	return s.seed(ctx, ev.CompanyID)
}

// RunOnce seeds every ACTIVE company that has no leave types yet and returns how many.
func (s *Seeder) RunOnce(ctx context.Context) (int, error) {
	var ids []uuid.UUID
	err := s.DB.WithSystemTx(ctx, func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		var e error
		ids, e = q.ListCompaniesWithoutLeaveTypes(ctx)
		return e
	})
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if err := s.seed(ctx, id); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

func (s *Seeder) Run(ctx context.Context) {
	if s.Interval <= 0 {
		s.Interval = time.Hour
	}
	t := time.NewTicker(s.Interval)
	defer t.Stop()
	for {
		if n, err := s.RunOnce(ctx); err != nil {
			s.Log.ErrorContext(ctx, "leave defaults sweep", "error", err)
		} else if n > 0 {
			s.Log.InfoContext(ctx, "leave defaults seeded", "companies", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

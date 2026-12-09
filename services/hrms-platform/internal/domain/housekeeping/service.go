// Package housekeeping holds the periodic clean-up rules: expired sessions and old
// published outbox rows.
package housekeeping

import (
	"context"
	"log/slog"
	"time"
)

// Repository is the storage the clean-up needs.
type Repository interface {
	PurgeExpiredSessions(ctx context.Context) (int64, error)
	PurgePublishedOutbox(ctx context.Context, olderThan time.Duration) (int64, error)
}

// Service performs one clean-up pass.
type Service struct {
	Repo            Repository
	Log             *slog.Logger
	OutboxRetention time.Duration
}

// RunOnce purges expired sessions and outbox rows older than the retention. Failures are
// logged and do not stop the other step.
func (s *Service) RunOnce(ctx context.Context) {
	if n, err := s.Repo.PurgeExpiredSessions(ctx); err != nil {
		s.Log.Error("session purge", "error", err)
	} else if n > 0 {
		s.Log.Info("expired sessions purged", "count", n)
	}
	if n, err := s.Repo.PurgePublishedOutbox(ctx, s.OutboxRetention); err != nil {
		s.Log.Error("outbox purge", "error", err)
	} else if n > 0 {
		s.Log.Info("outbox purged", "count", n)
	}
}

package housekeeping

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"
)

type repoSpy struct {
	sessErr   error
	retention time.Duration
	outboxRan bool
}

func (r *repoSpy) PurgeExpiredSessions(context.Context) (int64, error) { return 3, r.sessErr }
func (r *repoSpy) PurgePublishedOutbox(_ context.Context, d time.Duration) (int64, error) {
	r.outboxRan, r.retention = true, d
	return 1, nil
}

func TestRunOnceKeepsGoingAfterAFailedStep(t *testing.T) {
	r := &repoSpy{sessErr: errors.New("db blip")}
	(&Service{Repo: r, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), OutboxRetention: 7 * 24 * time.Hour}).RunOnce(context.Background())
	if !r.outboxRan || r.retention != 7*24*time.Hour {
		t.Fatalf("outbox purge must still run with the configured retention: %+v", r)
	}
}

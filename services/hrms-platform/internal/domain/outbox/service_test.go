package outbox

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"
)

type fakeTx struct {
	due       []Event
	published []uuid.UUID
	failed    map[uuid.UUID]int32 // id -> backoff
	lastErr   map[uuid.UUID]string
}

func (f *fakeTx) ClaimDue(_ context.Context, limit int32) ([]Event, error) { return f.due, nil }
func (f *fakeTx) MarkPublished(_ context.Context, id uuid.UUID) error {
	f.published = append(f.published, id)
	return nil
}
func (f *fakeTx) MarkFailed(_ context.Context, id uuid.UUID, lastError string, backoff, _ int32) error {
	f.failed[id], f.lastErr[id] = backoff, lastError
	return nil
}

type fakeUoW struct{ tx *fakeTx }

func (u fakeUoW) Do(ctx context.Context, fn func(context.Context, Tx) error) error {
	return fn(ctx, u.tx)
}

type fakeBus struct {
	failSubject string
	sent        map[string]string // msgID -> subject
}

func (b *fakeBus) Publish(_ context.Context, subject, msgID string, _ []byte) error {
	if subject == b.failSubject {
		return errors.New("bus down")
	}
	b.sent[msgID] = subject
	return nil
}

func TestBackoffDoublesAndCaps(t *testing.T) {
	want := map[int32]int32{0: 2, 1: 4, 2: 8, 3: 16, 4: 32, 5: 64, 6: 128, 7: 256, 8: 256, 20: 256}
	for attempts, w := range want {
		if got := Backoff(attempts); got != w {
			t.Errorf("Backoff(%d)=%d want %d", attempts, got, w)
		}
	}
}

func TestDrainPublishesWithEventIDAndBacksOffFailures(t *testing.T) {
	ok, bad := Event{ID: uuid.New(), Subject: "hrms.ok", Payload: []byte(`{}`)}, Event{ID: uuid.New(), Subject: "hrms.bad", Attempts: 3}
	tx := &fakeTx{due: []Event{ok, bad}, failed: map[uuid.UUID]int32{}, lastErr: map[uuid.UUID]string{}}
	bus := &fakeBus{failSubject: "hrms.bad", sent: map[string]string{}}
	r := (&Relay{UoW: fakeUoW{tx}, Bus: bus, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}).WithDefaults()

	n, err := r.Drain(context.Background())
	if err != nil || n != 2 {
		t.Fatalf("drain: n=%d err=%v", n, err)
	}
	if bus.sent[ok.ID.String()] != "hrms.ok" {
		t.Fatalf("event must be published keyed by its id: %v", bus.sent)
	}
	if len(tx.published) != 1 || tx.published[0] != ok.ID {
		t.Fatalf("only the delivered event is marked published: %v", tx.published)
	}
	if tx.failed[bad.ID] != Backoff(3) || tx.lastErr[bad.ID] != "bus down" {
		t.Fatalf("failed event must record error and backoff: %v %v", tx.failed, tx.lastErr)
	}
}

func TestWithDefaults(t *testing.T) {
	r := (&Relay{}).WithDefaults()
	if r.Batch != 50 || r.MaxAttempts != 10 || r.Interval.Seconds() != 1 {
		t.Fatalf("defaults changed: %+v", r)
	}
}

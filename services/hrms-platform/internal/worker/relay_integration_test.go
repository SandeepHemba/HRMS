//go:build integration

package worker

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/SandeepHemba/HRMS/services/hrms-platform/internal/domain/notification"
	domainoutbox "github.com/SandeepHemba/HRMS/services/hrms-platform/internal/domain/outbox"
	repo "github.com/SandeepHemba/HRMS/services/hrms-platform/internal/repository/postgres"
	"github.com/SandeepHemba/HRMS/shared/config"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/events"
	"github.com/SandeepHemba/HRMS/shared/outbox"
	"github.com/SandeepHemba/HRMS/shared/platform/nats"
	"github.com/SandeepHemba/HRMS/shared/testutil"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type captureMailer struct {
	mu   sync.Mutex
	sent []struct {
		to            []string
		subject, body string
	}
}

func (c *captureMailer) Send(_ context.Context, to []string, subject, body string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sent = append(c.sent, struct {
		to            []string
		subject, body string
	}{to, subject, body})
	return nil
}
func (c *captureMailer) n() int { c.mu.Lock(); defer c.mu.Unlock(); return len(c.sent) }

func TestOutboxToJetStreamToMail(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	env := testutil.Start(t)

	ns, err := server.NewServer(&server.Options{Port: -1, JetStream: true, StoreDir: t.TempDir(), NoLog: true, NoSigs: true})
	if err != nil {
		t.Fatal(err)
	}
	go ns.Start()
	if !ns.ReadyForConnections(10 * time.Second) {
		t.Fatal("nats not ready")
	}
	defer ns.Shutdown()

	nc, err := nats.New(ctx, config.NATS{URL: ns.ClientURL(), StreamName: "HRMS", Subjects: []string{"hrms.>"}}, "test")
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mailer := &captureMailer{}
	n := &notification.CompanyNotifier{Admins: repo.Admins{DB: env.App}, Mailer: mailer, Log: log, PublicURL: "https://hrms.test"}
	if _, err := env.Owner.Exec(ctx, `INSERT INTO users (role, full_name, email, password_hash) VALUES ('PLATFORM_ADMIN','P','ops@hrms.io','x')`); err != nil {
		t.Fatal(err)
	}
	cc, err := nc.Consume(ctx, "notify-company", []string{events.ConsumerFilter}, 5, Adapt(n))
	if err != nil {
		t.Fatal(err)
	}
	defer cc.Stop()

	ev := events.CompanyEvent{CompanyID: uuid.New(), CompanyCode: "ACME001", LegalName: "Acme Pvt Ltd", GSTIN: "07AAGFF2194N1Z1", AdminName: "Priya", AdminEmail: "priya@acme.co", ContactEmail: "hr@acme.co"}
	if err := env.App.WithSystemTx(ctx, func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		if err := outbox.Enqueue(ctx, q, nil, events.SubjectCompanySubmitted, ev); err != nil {
			return err
		}
		return outbox.Enqueue(ctx, q, nil, events.SubjectCompanyApproved, ev)
	}); err != nil {
		t.Fatal(err)
	}

	relay := &domainoutbox.Relay{UoW: repo.OutboxUoW{DB: env.App}, Bus: nc, Log: log, Interval: 100 * time.Millisecond}
	rctx, rcancel := context.WithCancel(ctx)
	go RunRelay(rctx, relay)
	defer rcancel()

	// submitted -> applicant ack + platform admins ; approved -> applicant  => 3 mails
	deadline := time.Now().Add(30 * time.Second)
	for mailer.n() < 3 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if mailer.n() != 3 {
		t.Fatalf("expected 3 e-mails, got %d", mailer.n())
	}
	var sawOps, sawApproval bool
	for _, m := range mailer.sent {
		if len(m.to) == 1 && m.to[0] == "ops@hrms.io" && strings.Contains(m.subject, "awaiting approval") && strings.Contains(m.body, "Acme Pvt Ltd") {
			sawOps = true
		}
		if strings.Contains(m.subject, "approved") && strings.Contains(m.body, "ACME001") {
			sawApproval = true
		}
	}
	if !sawOps || !sawApproval {
		t.Fatalf("mail content wrong: %+v", mailer.sent)
	}

	var pending int
	_ = env.Owner.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE published_at IS NULL`).Scan(&pending)
	if pending != 0 {
		t.Fatalf("%d events left unpublished", pending)
	}
	// de-duplication: re-publishing the same event id is dropped by JetStream
	var id uuid.UUID
	_ = env.Owner.QueryRow(ctx, `SELECT id FROM outbox_events LIMIT 1`).Scan(&id)
	var subj, payload = events.SubjectCompanyApproved, []byte(`{}`)
	_ = env.Owner.QueryRow(ctx, `SELECT subject, payload::text::bytea FROM outbox_events WHERE id=$1`, id).Scan(&subj, &payload)
	if err := nc.Publish(ctx, subj, id.String(), payload); err != nil {
		t.Fatal(err)
	}
	stream, _ := nc.JS.Stream(ctx, "HRMS")
	info, _ := stream.Info(ctx)
	if info.State.Msgs != 2 {
		t.Fatalf("duplicate publish must be dropped; stream has %d msgs", info.State.Msgs)
	}
	_ = jetstream.ErrStreamNotFound
}

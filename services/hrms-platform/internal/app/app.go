// Package app assembles hrms-platform: it wires the Postgres repositories, the SMTP mailer and the
// notification handlers into the relay, consumer and housekeeping workers, and serves health probes.
package app

import (
	"context"
	"log/slog"
	"net/http"
	"sync"

	"github.com/SandeepHemba/HRMS/services/hrms-platform/internal/config"
	"github.com/SandeepHemba/HRMS/services/hrms-platform/internal/domain/housekeeping"
	"github.com/SandeepHemba/HRMS/services/hrms-platform/internal/domain/notification"
	"github.com/SandeepHemba/HRMS/services/hrms-platform/internal/domain/outbox"
	"github.com/SandeepHemba/HRMS/services/hrms-platform/internal/mail"
	repo "github.com/SandeepHemba/HRMS/services/hrms-platform/internal/repository/postgres"
	"github.com/SandeepHemba/HRMS/services/hrms-platform/internal/worker"
	"github.com/SandeepHemba/HRMS/shared/platform/nats"
	"github.com/SandeepHemba/HRMS/shared/platform/postgres"
	"github.com/SandeepHemba/HRMS/shared/server"
)

// Deps are the infrastructure clients the service runs on.
type Deps struct {
	Cfg  *config.Config
	Log  *slog.Logger
	PG   *postgres.DB
	NATS *nats.Client
}

// Handler serves /healthz and /readyz.
func Handler(d Deps) (http.Handler, error) {
	return server.NewEngine(server.Deps{Cfg: d.Cfg.Shared, Log: d.Log, PG: d.PG,
		Probes: map[string]func(context.Context) bool{"nats": func(context.Context) bool { return d.NATS.Healthy() }}})
}

// Run starts the relay, the consumers and housekeeping, and blocks until ctx ends and
// every worker has stopped.
func Run(ctx context.Context, d Deps) error {
	sc := d.Cfg.Shared
	mailer := mail.NewMailer(sc.SMTP, d.Log)

	var wg sync.WaitGroup
	spawn := func(f func()) { wg.Add(1); go func() { defer wg.Done(); f() }() }

	relay := &outbox.Relay{UoW: repo.OutboxUoW{DB: d.PG}, Bus: d.NATS, Log: d.Log,
		Batch: d.Cfg.Relay.Batch, MaxAttempts: d.Cfg.Relay.MaxAttempts, Interval: d.Cfg.Relay.Interval}
	spawn(func() { worker.RunRelay(ctx, relay) })

	handlers := worker.Handlers{
		Company:    &notification.CompanyNotifier{Admins: repo.Admins{DB: d.PG}, Mailer: mailer, Log: d.Log, PublicURL: sc.PublicURL, OpsEmail: sc.PlatformOps},
		Attendance: &notification.AttendanceNotifier{Mailer: mailer, Log: d.Log, PublicURL: sc.PublicURL, Deliveries: repo.AttendanceLog{DB: d.PG}},
		Leave:      &notification.LeaveNotifier{Mailer: mailer, Log: d.Log, PublicURL: sc.PublicURL},
		Payroll:    &notification.PayrollNotifier{Mailer: mailer, Log: d.Log, PublicURL: sc.PublicURL},
		Auth:       &notification.AuthNotifier{Mailer: mailer, Log: d.Log},
	}
	stop, err := worker.StartConsumers(ctx, d.NATS, worker.Consumers(handlers))
	if err != nil {
		return err
	}

	hk := &housekeeping.Service{Repo: repo.Housekeeping{DB: d.PG}, Log: d.Log, OutboxRetention: d.Cfg.Housekeeping.OutboxRetention}
	spawn(func() { worker.RunHousekeeping(ctx, hk, d.Cfg.Housekeeping.Interval) })

	d.Log.Info("platform workers started")
	<-ctx.Done()
	stop()
	wg.Wait()
	return nil
}

// Package app assembles hrms-platform: the outbox relay, the notification consumers
// and housekeeping. It serves only health probes over HTTP.
package app

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/SandeepHemba/HRMS/services/hrms-platform/internal/notify"
	"github.com/SandeepHemba/HRMS/services/hrms-platform/internal/relay"
	"github.com/SandeepHemba/HRMS/shared/config"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/events"
	"github.com/SandeepHemba/HRMS/shared/outbox"
	"github.com/SandeepHemba/HRMS/shared/platform/nats"
	"github.com/SandeepHemba/HRMS/shared/platform/postgres"
	"github.com/SandeepHemba/HRMS/shared/server"
)

type Deps struct {
	Cfg  *config.Config
	Log  *slog.Logger
	PG   *postgres.DB
	NATS *nats.Client
}

// Handler serves /healthz and /readyz.
func Handler(d Deps) (http.Handler, error) {
	return server.NewEngine(server.Deps{Cfg: d.Cfg, Log: d.Log, PG: d.PG,
		Probes: map[string]func(context.Context) bool{"nats": func(context.Context) bool { return d.NATS.Healthy() }}})
}

// Run starts the relay, the consumers and housekeeping, and blocks until ctx ends.
func Run(ctx context.Context, d Deps) error {
	var wg sync.WaitGroup
	spawn := func(f func()) { wg.Add(1); go func() { defer wg.Done(); f() }() }
	mailer := notify.NewMailer(d.Cfg.SMTP, d.Log)

	rl := &relay.Relay{DB: d.PG, NATS: d.NATS, Log: d.Log}
	spawn(func() { rl.Run(ctx) })

	var stops []jetstream.ConsumeContext
	consume := func(name, filter string, h func(context.Context, jetstream.Msg) error) error {
		cc, err := d.NATS.Consume(ctx, name, []string{filter}, 8, h)
		if err != nil {
			return err
		}
		stops = append(stops, cc)
		return nil
	}
	company := &notify.CompanyNotifier{DB: d.PG, Mailer: mailer, Log: d.Log, PublicURL: d.Cfg.PublicURL, OpsEmail: d.Cfg.PlatformOps}
	att := &notify.AttendanceNotifier{Mailer: mailer, Log: d.Log, PublicURL: d.Cfg.PublicURL}
	lv := &notify.LeaveNotifier{Mailer: mailer, Log: d.Log, PublicURL: d.Cfg.PublicURL}
	authN := &notify.AuthNotifier{Mailer: mailer, Log: d.Log}
	pay := &notify.PayrollNotifier{Mailer: mailer, Log: d.Log, PublicURL: d.Cfg.PublicURL}
	for _, c := range []struct {
		name, filter string
		h            func(context.Context, jetstream.Msg) error
	}{
		{"notify-company", events.ConsumerFilter, company.Handle},
		{"notify-attendance", events.AttendanceFilter, att.Handle},
		{"notify-leave", events.LeaveFilter, lv.Handle},
		{"notify-payroll", events.PayrollFilter, pay.Handle},
		{"notify-auth", events.AuthFilter, authN.Handle},
	} {
		if err := consume(c.name, c.filter, c.h); err != nil {
			return err
		}
	}
	spawn(func() { housekeeping(ctx, d.Log, d.PG) })

	d.Log.Info("platform workers started")
	<-ctx.Done()
	for _, s := range stops {
		s.Stop()
	}
	wg.Wait()
	return nil
}

func housekeeping(ctx context.Context, log *slog.Logger, pg *postgres.DB) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		err := pg.WithSystemTx(ctx, func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
			n, err := q.DeleteExpiredSessions(ctx)
			if err == nil && n > 0 {
				log.Info("expired sessions purged", "count", n)
			}
			return err
		})
		if err != nil {
			log.Error("session purge", "error", err)
		}
		if n, err := outbox.Purge(ctx, pg, 7*24*time.Hour); err != nil {
			log.Error("outbox purge", "error", err)
		} else if n > 0 {
			log.Info("outbox purged", "count", n)
		}
	}
}

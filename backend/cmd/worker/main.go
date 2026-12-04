// Command worker runs the outbox relay, NATS consumers and housekeeping jobs.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/backend/internal/attendance"
	"github.com/SandeepHemba/HRMS/backend/internal/config"
	"github.com/SandeepHemba/HRMS/backend/internal/db"
	"github.com/SandeepHemba/HRMS/backend/internal/events"
	"github.com/SandeepHemba/HRMS/backend/internal/leave"
	"github.com/SandeepHemba/HRMS/backend/internal/notify"
	"github.com/SandeepHemba/HRMS/backend/internal/outbox"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/logger"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/nats"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/postgres"
)

func main() {
	if err := run(); err != nil {
		slog.Error("worker terminated", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := logger.New(os.Stdout, cfg.LogLevel)
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	initCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	pg, err := postgres.New(initCtx, cfg.Postgres)
	if err != nil {
		return err
	}
	defer pg.Close()
	nc, err := nats.New(initCtx, cfg.NATS, "hrms-worker")
	if err != nil {
		return err
	}

	var wg sync.WaitGroup
	spawn := func(f func()) {
		wg.Add(1)
		go func() { defer wg.Done(); f() }()
	}

	relay := &outbox.Relay{DB: pg, NATS: nc, Log: log}
	spawn(func() { relay.Run(ctx) })

	notifier := &notify.CompanyNotifier{DB: pg, Mailer: notify.NewMailer(cfg.SMTP, log), Log: log, PublicURL: cfg.PublicURL, OpsEmail: cfg.PlatformOps}
	cc, err := nc.Consume(ctx, "notify-company", []string{events.ConsumerFilter}, 8, notifier.Handle)
	if err != nil {
		return err
	}

	attNotifier := &notify.AttendanceNotifier{Mailer: notify.NewMailer(cfg.SMTP, log), Log: log, PublicURL: cfg.PublicURL}
	ac, err := nc.Consume(ctx, "notify-attendance", []string{events.AttendanceFilter}, 8, attNotifier.Handle)
	if err != nil {
		return err
	}
	leaveNotifier := &notify.LeaveNotifier{Mailer: notify.NewMailer(cfg.SMTP, log), Log: log, PublicURL: cfg.PublicURL}
	lc, err := nc.Consume(ctx, "notify-leave", []string{events.LeaveFilter}, 8, leaveNotifier.Handle)
	if err != nil {
		return err
	}
	accrual := &leave.Accrual{DB: pg, Log: log, Interval: cfg.Leave.AccrualInterval}
	spawn(func() { accrual.Run(ctx) })
	monitor := &attendance.Monitor{DB: pg, Log: log, Interval: cfg.Attendance.MonitorInterval}
	spawn(func() { monitor.Run(ctx) })

	spawn(func() { housekeeping(ctx, log, pg) })

	log.Info("worker started")
	<-ctx.Done()
	log.Info("shutdown signal received, draining")
	cc.Stop()
	ac.Stop()
	lc.Stop()
	wg.Wait()
	if err := nc.Drain(); err != nil {
		log.Error("nats drain", "error", err)
	}
	log.Info("shutdown complete")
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

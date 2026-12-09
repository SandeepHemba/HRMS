// Command server runs hrms-time (API plus attendance monitor, leave accrual and defaults jobs).
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/SandeepHemba/HRMS/services/hrms-time/app"
	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/config"
	"github.com/SandeepHemba/HRMS/shared/boot"
	"github.com/SandeepHemba/HRMS/shared/server"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(server.Healthcheck())
	}
	if err := run(); err != nil {
		slog.Error("hrms-time terminated", "error", err)
		os.Exit(1)
	}
}

func run() error {
	in, release, err := boot.Start("time", boot.Needs{Postgres: true, Redis: true, NATS: true})
	if err != nil {
		return err
	}
	defer release()
	if _, err := config.Load(in.Cfg); err != nil {
		return err
	}
	a, err := app.New(app.Deps{Cfg: in.Cfg, Log: in.Log, PG: in.PG, Redis: in.Redis,
		Probes: map[string]func(context.Context) bool{"nats": func(context.Context) bool { return in.NATS.Healthy() }}})
	if err != nil {
		return err
	}
	stopJobs, err := a.StartJobs(in.Ctx, in.NATS)
	if err != nil {
		return err
	}
	defer stopJobs()
	return server.Serve(in.Ctx, "hrms-time", in.Cfg, a.Handler, in.Log)
}

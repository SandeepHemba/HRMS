// Command server runs hrms-platform (outbox relay, notification consumers, housekeeping).
package main

import (
	"log/slog"
	"os"

	"github.com/SandeepHemba/HRMS/services/hrms-platform/internal/app"
	"github.com/SandeepHemba/HRMS/services/hrms-platform/internal/config"
	"github.com/SandeepHemba/HRMS/shared/boot"
	"github.com/SandeepHemba/HRMS/shared/server"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(server.Healthcheck())
	}
	if err := run(); err != nil {
		slog.Error("hrms-platform terminated", "error", err)
		os.Exit(1)
	}
}

func run() error {
	in, release, err := boot.Start("platform", boot.Needs{Postgres: true, NATS: true})
	if err != nil {
		return err
	}
	defer release()
	cfg, err := config.Load(in.Cfg)
	if err != nil {
		return err
	}
	d := app.Deps{Cfg: cfg, Log: in.Log, PG: in.PG, NATS: in.NATS}
	h, err := app.Handler(d)
	if err != nil {
		return err
	}
	errc := make(chan error, 1)
	go func() { errc <- app.Run(in.Ctx, d) }()
	if err := server.Serve(in.Ctx, "hrms-platform", cfg.Shared, h, in.Log); err != nil {
		return err
	}
	return <-errc
}

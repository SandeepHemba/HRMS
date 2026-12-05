// Command server runs hrms-operations.
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/SandeepHemba/HRMS/services/hrms-operations/app"
	"github.com/SandeepHemba/HRMS/shared/boot"
	"github.com/SandeepHemba/HRMS/shared/server"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(server.Healthcheck())
	}
	if err := run(); err != nil {
		slog.Error("hrms-operations terminated", "error", err)
		os.Exit(1)
	}
}

func run() error {
	in, release, err := boot.Start("operations", boot.Needs{Postgres: true, Redis: true})
	if err != nil {
		return err
	}
	defer release()
	a, err := app.New(app.Deps{Cfg: in.Cfg, Log: in.Log, PG: in.PG, Redis: in.Redis, Probes: map[string]func(context.Context) bool{}})
	if err != nil {
		return err
	}
	return server.Serve(in.Ctx, "hrms-operations", in.Cfg, a.Handler, in.Log)
}

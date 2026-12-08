// Command server runs hrms-workforce.
package main

import (
	"log/slog"
	"os"

	"github.com/SandeepHemba/HRMS/services/hrms-workforce/app"
	"github.com/SandeepHemba/HRMS/services/hrms-workforce/internal/config"
	"github.com/SandeepHemba/HRMS/shared/boot"
	"github.com/SandeepHemba/HRMS/shared/server"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(server.Healthcheck())
	}
	if err := run(); err != nil {
		slog.Error("hrms-workforce terminated", "error", err)
		os.Exit(1)
	}
}

func run() error {
	in, release, err := boot.Start("workforce", boot.Needs{Postgres: true, Redis: true})
	if err != nil {
		return err
	}
	defer release()
	if _, err := config.Load(in.Cfg); err != nil {
		return err
	}
	h, err := app.New(app.Deps{Cfg: in.Cfg, Log: in.Log, PG: in.PG, Redis: in.Redis})
	if err != nil {
		return err
	}
	return server.Serve(in.Ctx, "hrms-workforce", in.Cfg, h, in.Log)
}

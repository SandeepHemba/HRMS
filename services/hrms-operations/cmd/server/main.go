// Command server runs hrms-operations (uniform and inventory plus the people modules).
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/SandeepHemba/HRMS/services/hrms-operations/app"
	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/config"
	"github.com/SandeepHemba/HRMS/shared/boot"
	"github.com/SandeepHemba/HRMS/shared/platform/minio"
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
	if _, err := config.Load(in.Cfg); err != nil {
		return err
	}
	store, err := minio.New(in.Init, in.Cfg.MinIO)
	if err != nil {
		return err
	}
	a, err := app.New(app.Deps{Cfg: in.Cfg, Log: in.Log, PG: in.PG, Redis: in.Redis, Store: store,
		Probes: map[string]func(context.Context) bool{"minio": store.Healthy}})
	if err != nil {
		return err
	}
	return server.Serve(in.Ctx, "hrms-operations", in.Cfg, a.Handler, in.Log)
}

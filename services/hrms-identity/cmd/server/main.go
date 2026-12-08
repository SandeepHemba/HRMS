// Command server runs hrms-identity.
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/SandeepHemba/HRMS/services/hrms-identity/app"
	"github.com/SandeepHemba/HRMS/services/hrms-identity/internal/config"
	"github.com/SandeepHemba/HRMS/shared/boot"
	"github.com/SandeepHemba/HRMS/shared/platform/minio"
	"github.com/SandeepHemba/HRMS/shared/server"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(server.Healthcheck())
	}
	if err := run(); err != nil {
		slog.Error("hrms-identity terminated", "error", err)
		os.Exit(1)
	}
}

func run() error {
	in, release, err := boot.Start("identity", boot.Needs{Postgres: true, Redis: true, NATS: true})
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
	a, err := app.New(in.Init, app.Deps{Cfg: in.Cfg, Log: in.Log, PG: in.PG, Redis: in.Redis, Store: store,
		Probes: map[string]func(context.Context) bool{"nats": func(context.Context) bool { return in.NATS.Healthy() }, "minio": store.Healthy}})
	if err != nil {
		return err
	}
	return server.Serve(in.Ctx, "hrms-identity", in.Cfg, a.Handler, in.Log)
}

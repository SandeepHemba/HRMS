// Command server runs hrms-gateway.
package main

import (
	"log/slog"
	"os"

	"github.com/SandeepHemba/HRMS/services/hrms-gateway/internal/app"
	"github.com/SandeepHemba/HRMS/services/hrms-gateway/internal/config"
	"github.com/SandeepHemba/HRMS/shared/boot"
	"github.com/SandeepHemba/HRMS/shared/server"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(server.Healthcheck())
	}
	if err := run(); err != nil {
		slog.Error("hrms-gateway terminated", "error", err)
		os.Exit(1)
	}
}

func run() error {
	in, release, err := boot.Start("gateway", boot.Needs{Edge: true})
	if err != nil {
		return err
	}
	defer release()
	cfg, err := config.Load(in.Cfg, os.Getenv)
	if err != nil {
		return err
	}
	h, err := app.New(cfg.Shared, in.Log, app.RoutesFor(cfg.Upstreams))
	if err != nil {
		return err
	}
	return server.Serve(in.Ctx, "hrms-gateway", cfg.Shared, h, in.Log)
}

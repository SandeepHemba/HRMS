// Command server runs hrms-gateway.
package main

import (
	"log/slog"
	"os"

	"github.com/SandeepHemba/HRMS/services/hrms-gateway/gateway"
	"github.com/SandeepHemba/HRMS/shared/boot"
	"github.com/SandeepHemba/HRMS/shared/server"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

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
	h, err := gateway.New(in.Cfg, in.Log, gateway.DefaultRoutes(
		env("IDENTITY_URL", "http://hrms-identity:8081"),
		env("WORKFORCE_URL", "http://hrms-workforce:8082"),
		env("TIME_URL", "http://hrms-time:8083"),
		env("PAYROLL_URL", "http://hrms-payroll:8085"),
		env("OPERATIONS_URL", "http://hrms-operations:8086")))
	if err != nil {
		return err
	}
	return server.Serve(in.Ctx, "hrms-gateway", in.Cfg, h, in.Log)
}

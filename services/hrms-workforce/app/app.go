// Package app assembles hrms-workforce: organisation masters and the employee record.
package app

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/SandeepHemba/HRMS/services/hrms-workforce/internal/employee"
	"github.com/SandeepHemba/HRMS/services/hrms-workforce/internal/org"
	"github.com/SandeepHemba/HRMS/shared/config"
	"github.com/SandeepHemba/HRMS/shared/middleware"
	"github.com/SandeepHemba/HRMS/shared/platform/postgres"
	"github.com/SandeepHemba/HRMS/shared/platform/redis"
	"github.com/SandeepHemba/HRMS/shared/server"
	"github.com/SandeepHemba/HRMS/shared/token"
)

type Deps struct {
	Cfg    *config.Config
	Log    *slog.Logger
	PG     *postgres.DB
	Redis  *redis.Client
	Probes map[string]func(context.Context) bool
}

func New(d Deps) (http.Handler, error) {
	tokens := token.NewManager(d.Cfg.Auth.JWTSecret, d.Cfg.Auth.JWTIssuer, d.Cfg.Auth.AccessTTL)
	r, err := server.NewEngine(server.Deps{Cfg: d.Cfg, Log: d.Log, PG: d.PG, Redis: d.Redis, Probes: d.Probes})
	if err != nil {
		return nil, err
	}
	mw := &middleware.Auth{Tokens: tokens, Redis: d.Redis, DB: d.PG}
	v1 := r.Group("/api/v1")
	(&org.Handler{Svc: &org.Service{DB: d.PG}}).Routes(v1, mw)
	(&employee.Handler{Svc: &employee.Service{DB: d.PG, Redis: d.Redis}}).Routes(v1, mw)
	return r, nil
}

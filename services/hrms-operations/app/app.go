// Package app assembles hrms-operations: uniform and inventory, plus the people modules
// (performance, insurance, announcements, HR tickets, employee documents).
package app

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/inventory"
	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/people"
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
	Store  people.ObjectStore
	Now    func() time.Time
	Probes map[string]func(context.Context) bool
}

type App struct {
	Handler   http.Handler
	Inventory *inventory.Service
	People    *people.Service
}

func New(d Deps) (*App, error) {
	tokens := token.NewManager(d.Cfg.Auth.JWTSecret, d.Cfg.Auth.JWTIssuer, d.Cfg.Auth.AccessTTL)
	r, err := server.NewEngine(server.Deps{Cfg: d.Cfg, Log: d.Log, PG: d.PG, Redis: d.Redis, Probes: d.Probes})
	if err != nil {
		return nil, err
	}
	svc := &inventory.Service{DB: d.PG, Now: d.Now}
	mw := &middleware.Auth{Tokens: tokens, Redis: d.Redis, DB: d.PG}
	(&inventory.Handler{Svc: svc}).Routes(r.Group("/api/v1"), mw)
	psvc := &people.Service{DB: d.PG, Now: d.Now, Store: d.Store}
	(&people.Handler{Svc: psvc}).Routes(r.Group("/api/v1"), mw)
	return &App{Handler: r, Inventory: svc, People: psvc}, nil
}

// Package app wires hrms-operations: repositories, domain services and HTTP handlers for
// uniform and inventory management and the people modules (performance, insurance,
// announcements, HR tickets, employee documents).
package app

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/domain/inventory"
	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/domain/people"
	repo "github.com/SandeepHemba/HRMS/services/hrms-operations/internal/repository/postgres"
	httptransport "github.com/SandeepHemba/HRMS/services/hrms-operations/internal/transport/http"
	"github.com/SandeepHemba/HRMS/shared/config"
	"github.com/SandeepHemba/HRMS/shared/middleware"
	"github.com/SandeepHemba/HRMS/shared/platform/postgres"
	"github.com/SandeepHemba/HRMS/shared/platform/redis"
	"github.com/SandeepHemba/HRMS/shared/server"
	"github.com/SandeepHemba/HRMS/shared/token"
)

// Deps are the process-level dependencies of the service.
type Deps struct {
	Cfg    *config.Config
	Log    *slog.Logger
	PG     *postgres.DB
	Redis  *redis.Client
	Store  people.ObjectStore // object storage adapter (MinIO); nil disables uploads
	Now    func() time.Time   // injectable clock; nil = wall clock
	Probes map[string]func(context.Context) bool
}

// App is the assembled service: the HTTP handler and its domain services.
type App struct {
	Handler   http.Handler
	Inventory *inventory.Service
	People    *people.Service
}

// New assembles the layers.
func New(d Deps) (*App, error) {
	tokens := token.NewManager(d.Cfg.Auth.JWTSecret, d.Cfg.Auth.JWTIssuer, d.Cfg.Auth.AccessTTL)
	r, err := server.NewEngine(server.Deps{Cfg: d.Cfg, Log: d.Log, PG: d.PG, Redis: d.Redis, Probes: d.Probes})
	if err != nil {
		return nil, err
	}
	mw := &middleware.Auth{Tokens: tokens, Redis: d.Redis, DB: d.PG}

	store := &repo.Store{DB: d.PG}
	inv := &inventory.Service{UoW: &repo.InventoryUnitOfWork{Store: store}, Clock: d.Now}
	ppl := &people.Service{UoW: &repo.PeopleUnitOfWork{Store: store}, Store: d.Store, Clock: d.Now}

	(&httptransport.Handlers{Inventory: inv, People: ppl}).Register(r.Group("/api/v1"), mw)
	return &App{Handler: r, Inventory: inv, People: ppl}, nil
}

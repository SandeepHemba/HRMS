// Package app wires hrms-workforce: repositories, domain services and HTTP handlers.
package app

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/SandeepHemba/HRMS/services/hrms-workforce/internal/domain/employee"
	"github.com/SandeepHemba/HRMS/services/hrms-workforce/internal/domain/org"
	repo "github.com/SandeepHemba/HRMS/services/hrms-workforce/internal/repository/postgres"
	httptransport "github.com/SandeepHemba/HRMS/services/hrms-workforce/internal/transport/http"
	shared "github.com/SandeepHemba/HRMS/shared/config"
	"github.com/SandeepHemba/HRMS/shared/middleware"
	"github.com/SandeepHemba/HRMS/shared/platform/postgres"
	"github.com/SandeepHemba/HRMS/shared/platform/redis"
	"github.com/SandeepHemba/HRMS/shared/server"
	"github.com/SandeepHemba/HRMS/shared/token"
)

// Deps are the process-level dependencies of the service.
type Deps struct {
	Cfg    *shared.Config
	Log    *slog.Logger
	PG     *postgres.DB
	Redis  *redis.Client
	Probes map[string]func(context.Context) bool
}

// New assembles the layers and returns the HTTP handler.
func New(d Deps) (http.Handler, error) {
	tokens := token.NewManager(d.Cfg.Auth.JWTSecret, d.Cfg.Auth.JWTIssuer, d.Cfg.Auth.AccessTTL)
	r, err := server.NewEngine(server.Deps{Cfg: d.Cfg, Log: d.Log, PG: d.PG, Redis: d.Redis, Probes: d.Probes})
	if err != nil {
		return nil, err
	}
	mw := &middleware.Auth{Tokens: tokens, Redis: d.Redis, DB: d.PG}

	store := &repo.Store{DB: d.PG}
	h := &httptransport.Handlers{
		Org:      &org.Service{UoW: &repo.OrgUnitOfWork{Store: store}},
		Employee: &employee.Service{UoW: &repo.EmployeeUnitOfWork{Store: store}, Sessions: d.Redis},
	}
	h.Register(r.Group("/api/v1"), mw)
	return r, nil
}

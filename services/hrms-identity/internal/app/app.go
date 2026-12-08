// Package app wires hrms-identity: repositories, the Redis cache, domain services and
// HTTP handlers. cmd/server and the cross-service tests both build the service through New.
package app

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/SandeepHemba/HRMS/services/hrms-identity/internal/domain/admin"
	"github.com/SandeepHemba/HRMS/services/hrms-identity/internal/domain/auth"
	"github.com/SandeepHemba/HRMS/services/hrms-identity/internal/domain/company"
	repo "github.com/SandeepHemba/HRMS/services/hrms-identity/internal/repository/postgres"
	cache "github.com/SandeepHemba/HRMS/services/hrms-identity/internal/repository/redis"
	httptransport "github.com/SandeepHemba/HRMS/services/hrms-identity/internal/transport/http"
	"github.com/SandeepHemba/HRMS/shared/config"
	"github.com/SandeepHemba/HRMS/shared/middleware"
	"github.com/SandeepHemba/HRMS/shared/platform/crypto"
	"github.com/SandeepHemba/HRMS/shared/platform/postgres"
	"github.com/SandeepHemba/HRMS/shared/platform/redis"
	"github.com/SandeepHemba/HRMS/shared/server"
	"github.com/SandeepHemba/HRMS/shared/token"
)

// ObjectStore is the object storage the onboarding flow needs (MinIO in production).
type ObjectStore = company.ObjectStore

// Deps are the process-level dependencies of the service.
type Deps struct {
	Cfg    *config.Config
	Log    *slog.Logger
	PG     *postgres.DB
	Redis  *redis.Client
	Store  ObjectStore
	Probes map[string]func(context.Context) bool
}

// App is the assembled service.
type App struct {
	Handler http.Handler
	Auth    *auth.Service
}

// New assembles the layers, bootstraps the platform administrator when configured and
// returns the service.
func New(ctx context.Context, d Deps) (*App, error) {
	cipher, err := crypto.NewFieldCipher(d.Cfg.Crypto.FieldKey)
	if err != nil {
		return nil, err
	}
	tokens := token.NewManager(d.Cfg.Auth.JWTSecret, d.Cfg.Auth.JWTIssuer, d.Cfg.Auth.AccessTTL)
	store := &repo.Store{DB: d.PG}
	rc := &cache.Cache{C: d.Redis}

	authSvc, err := auth.NewService(&repo.AuthUnitOfWork{Store: store}, rc, tokens, cipher, d.Cfg.Auth, d.Log)
	if err != nil {
		return nil, err
	}
	if b := d.Cfg.Bootstrap; b.PlatformAdminEmail != "" {
		created, err := authSvc.EnsurePlatformAdmin(ctx, b.PlatformAdminEmail, b.PlatformAdminPassword, b.PlatformAdminName)
		if err != nil {
			return nil, err
		}
		if created {
			d.Log.Info("bootstrap platform administrator created; change its password on first sign-in")
		}
	}
	h := &httptransport.Handlers{
		Auth:    authSvc,
		Admin:   &admin.Service{UoW: &repo.AdminUnitOfWork{Store: store}, Sessions: rc},
		Company: &company.Service{UoW: &repo.CompanyUnitOfWork{Store: store}, Store: d.Store, Cfg: d.Cfg.Onboarding, Log: d.Log},
	}

	r, err := server.NewEngine(server.Deps{Cfg: d.Cfg, Log: d.Log, PG: d.PG, Redis: d.Redis, Probes: d.Probes})
	if err != nil {
		return nil, err
	}
	mw := &middleware.Auth{Tokens: tokens, Redis: d.Redis, DB: d.PG}
	h.Register(r.Group("/api/v1"), mw, httptransport.Limits{
		Auth:       middleware.RateLimit(d.Redis, "auth", d.Cfg.Auth.AuthRatePerMinute, time.Minute),
		Login:      middleware.RateLimit(d.Redis, "login", d.Cfg.Auth.LoginRatePerMinute, time.Minute),
		Onboarding: middleware.RateLimit(d.Redis, "onboarding", 10, time.Hour),
	})
	return &App{Handler: r, Auth: authSvc}, nil
}

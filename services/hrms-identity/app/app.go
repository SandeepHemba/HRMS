// Package app assembles hrms-identity: authentication, sessions, TOTP, company
// onboarding and platform review. cmd/server and the cross-service tests both build
// the service through New.
package app

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/SandeepHemba/HRMS/services/hrms-identity/internal/admin"
	"github.com/SandeepHemba/HRMS/services/hrms-identity/internal/auth"
	"github.com/SandeepHemba/HRMS/services/hrms-identity/internal/company"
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

type Deps struct {
	Cfg    *config.Config
	Log    *slog.Logger
	PG     *postgres.DB
	Redis  *redis.Client
	Store  ObjectStore
	Probes map[string]func(context.Context) bool
}

type App struct {
	Handler http.Handler
	Auth    *auth.Service
}

func New(ctx context.Context, d Deps) (*App, error) {
	cipher, err := crypto.NewFieldCipher(d.Cfg.Crypto.FieldKey)
	if err != nil {
		return nil, err
	}
	tokens := token.NewManager(d.Cfg.Auth.JWTSecret, d.Cfg.Auth.JWTIssuer, d.Cfg.Auth.AccessTTL)
	authSvc, err := auth.NewService(d.PG, d.Redis, tokens, cipher, d.Cfg.Auth, d.Log)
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
	companySvc := &company.Service{DB: d.PG, Store: d.Store, Cfg: d.Cfg.Onboarding, Log: d.Log}

	r, err := server.NewEngine(server.Deps{Cfg: d.Cfg, Log: d.Log, PG: d.PG, Redis: d.Redis, Probes: d.Probes})
	if err != nil {
		return nil, err
	}
	mw := &middleware.Auth{Tokens: tokens, Redis: d.Redis, DB: d.PG}
	v1 := r.Group("/api/v1")
	authLimit := middleware.RateLimit(d.Redis, "auth", d.Cfg.Auth.AuthRatePerMinute, time.Minute)
	loginLimit := middleware.RateLimit(d.Redis, "login", d.Cfg.Auth.LoginRatePerMinute, time.Minute)
	onboardLimit := middleware.RateLimit(d.Redis, "onboarding", 10, time.Hour)
	(&auth.Handler{Svc: authSvc}).Routes(v1, gin.HandlersChain{authLimit}, loginLimit, mw)
	(&company.Handler{Svc: companySvc}).Routes(v1, gin.HandlersChain{onboardLimit}, mw)
	(&admin.Handler{Svc: &admin.Service{DB: d.PG, Redis: d.Redis}}).Routes(v1, mw)
	return &App{Handler: r, Auth: authSvc}, nil
}

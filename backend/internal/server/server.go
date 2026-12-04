// Package server assembles the Gin engine: global middleware, health probes and
// module routes. It is separate from cmd/api so it can be exercised with httptest.
package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/SandeepHemba/HRMS/backend/internal/attendance"
	"github.com/SandeepHemba/HRMS/backend/internal/auth"
	"github.com/SandeepHemba/HRMS/backend/internal/company"
	"github.com/SandeepHemba/HRMS/backend/internal/config"
	"github.com/SandeepHemba/HRMS/backend/internal/employee"
	"github.com/SandeepHemba/HRMS/backend/internal/leave"
	"github.com/SandeepHemba/HRMS/backend/internal/middleware"
	"github.com/SandeepHemba/HRMS/backend/internal/org"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/postgres"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/redis"
	"github.com/SandeepHemba/HRMS/backend/internal/token"
)

type Deps struct {
	Cfg        *config.Config
	Log        *slog.Logger
	PG         *postgres.DB
	Redis      *redis.Client
	Tokens     *token.Manager
	Auth       *auth.Service
	Company    *company.Service
	Org        *org.Service
	Employee   *employee.Service
	Attendance *attendance.Service
	Leave      *leave.Service
	// Readiness probes beyond Postgres/Redis (NATS, MinIO). Optional.
	Probes map[string]func(context.Context) bool
}

func New(d Deps) (*gin.Engine, error) {
	if d.Cfg.IsProduction() {
		gin.SetMode(gin.ReleaseMode)
	}
	r := gin.New()
	r.HandleMethodNotAllowed = true
	if err := r.SetTrustedProxies(d.Cfg.HTTP.TrustedProxies); err != nil {
		return nil, err
	}
	r.Use(
		middleware.RequestID(),
		middleware.Recovery(d.Log),
		middleware.AccessLog(d.Log),
		middleware.SecureHeaders(d.Cfg.IsProduction()),
		middleware.CORS(d.Cfg.HTTP.CORSOrigins),
		middleware.BodyLimit(d.Cfg.HTTP.MaxBodyBytes),
		middleware.Meta(),
	)

	r.GET("/healthz", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) })
	r.GET("/readyz", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
		defer cancel()
		checks := map[string]bool{
			"postgres": d.PG.Ping(ctx) == nil,
			"redis":    d.Redis.Ping(ctx).Err() == nil,
		}
		for name, p := range d.Probes {
			checks[name] = p(ctx)
		}
		status := http.StatusOK
		for _, ok := range checks {
			if !ok {
				status = http.StatusServiceUnavailable
			}
		}
		c.JSON(status, checks)
	})

	mw := &middleware.Auth{Tokens: d.Tokens, Redis: d.Redis, DB: d.PG}
	v1 := r.Group("/api/v1")
	authLimit := middleware.RateLimit(d.Redis, "auth", d.Cfg.Auth.AuthRatePerMinute, time.Minute)
	loginLimit := middleware.RateLimit(d.Redis, "login", d.Cfg.Auth.LoginRatePerMinute, time.Minute)
	onboardLimit := middleware.RateLimit(d.Redis, "onboarding", 10, time.Hour)

	(&auth.Handler{Svc: d.Auth}).Routes(v1, gin.HandlersChain{authLimit}, loginLimit, mw)
	(&company.Handler{Svc: d.Company}).Routes(v1, gin.HandlersChain{onboardLimit}, mw)
	(&org.Handler{Svc: d.Org}).Routes(v1, mw)
	(&employee.Handler{Svc: d.Employee}).Routes(v1, mw)
	(&attendance.Handler{Svc: d.Attendance}).Routes(v1, mw)
	(&leave.Handler{Svc: d.Leave}).Routes(v1, mw)
	return r, nil
}

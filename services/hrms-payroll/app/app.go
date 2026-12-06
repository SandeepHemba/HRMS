// Package app assembles hrms-payroll: payroll masters, salary structures, TDS, runs,
// payslips and statutory exports.
package app

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/insight"
	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/payroll"
	"github.com/SandeepHemba/HRMS/shared/config"
	"github.com/SandeepHemba/HRMS/shared/middleware"
	"github.com/SandeepHemba/HRMS/shared/platform/crypto"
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
	Store  payroll.ObjectStore
	Now    func() time.Time
	Probes map[string]func(context.Context) bool
}

type App struct {
	Handler http.Handler
	Service *payroll.Service
}

func New(d Deps) (*App, error) {
	tokens := token.NewManager(d.Cfg.Auth.JWTSecret, d.Cfg.Auth.JWTIssuer, d.Cfg.Auth.AccessTTL)
	r, err := server.NewEngine(server.Deps{Cfg: d.Cfg, Log: d.Log, PG: d.PG, Redis: d.Redis, Probes: d.Probes})
	if err != nil {
		return nil, err
	}
	var cipher *crypto.FieldCipher
	if len(d.Cfg.Crypto.FieldKey) == 32 {
		if cipher, err = crypto.NewFieldCipher(d.Cfg.Crypto.FieldKey); err != nil {
			return nil, err
		}
	}
	svc := &payroll.Service{DB: d.PG, Now: d.Now, Store: d.Store, Cipher: cipher, Redis: d.Redis}
	mw := &middleware.Auth{Tokens: tokens, Redis: d.Redis, DB: d.PG}
	(&payroll.Handler{Svc: svc}).Routes(r.Group("/api/v1"), mw)
	(&insight.Handler{Svc: &insight.Service{DB: d.PG, Now: d.Now}}).Routes(r.Group("/api/v1"), mw)
	return &App{Handler: r, Service: svc}, nil
}

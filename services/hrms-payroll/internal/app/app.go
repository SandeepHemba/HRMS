// Package app wires hrms-payroll: repositories, PDF generators, domain services and HTTP
// handlers for payroll (masters, salary fixation, TDS, runs, payslips, statutory exports),
// finance (loans, advances, expenses, full-and-final settlement) and the role-scoped
// dashboards and search.
package app

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/finance"
	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/insight"
	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/render"
	repo "github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/repository/postgres"
	httptransport "github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/transport/http"
	"github.com/SandeepHemba/HRMS/shared/config"
	"github.com/SandeepHemba/HRMS/shared/middleware"
	"github.com/SandeepHemba/HRMS/shared/platform/crypto"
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
	Store  payroll.ObjectStore // object storage adapter (MinIO); nil disables payslip and F&F files
	Now    func() time.Time    // injectable clock; nil = wall clock
	Probes map[string]func(context.Context) bool
}

// App is the assembled service: the HTTP handler and its domain services.
type App struct {
	Handler http.Handler
	Payroll *payroll.Service
	Finance *finance.Service
	Insight *insight.Service
}

// New assembles the layers.
func New(d Deps) (*App, error) {
	tokens := token.NewManager(d.Cfg.Auth.JWTSecret, d.Cfg.Auth.JWTIssuer, d.Cfg.Auth.AccessTTL)
	r, err := server.NewEngine(server.Deps{Cfg: d.Cfg, Log: d.Log, PG: d.PG, Redis: d.Redis, Probes: d.Probes})
	if err != nil {
		return nil, err
	}
	var cipher payroll.FieldCipher
	if len(d.Cfg.Crypto.FieldKey) == 32 {
		c, err := crypto.NewFieldCipher(d.Cfg.Crypto.FieldKey)
		if err != nil {
			return nil, err
		}
		cipher = c
	}
	mw := &middleware.Auth{Tokens: tokens, Redis: d.Redis, DB: d.PG}

	store := &repo.Store{DB: d.PG}
	pdf := render.Renderer{}

	pay := &payroll.Service{UoW: &repo.PayrollUnitOfWork{Store: store}, Cipher: cipher, Render: pdf, Clock: d.Now}
	fin := &finance.Service{UoW: &repo.FinanceUnitOfWork{Store: store}, Render: pdf, Payroll: finalSalary{pay}, Clock: d.Now}
	pay.PublicURL = d.Cfg.PublicURL
	if d.Cfg.SMTP.Host != "" {
		pay.Mail = payslipMailer{d.Cfg.SMTP}
	}
	if d.Store != nil { // an interface holding nil must not reach the services
		pay.Store, fin.Store = d.Store, d.Store
	}
	if d.Redis != nil {
		fin.Sessions = d.Redis
	}
	ins := &insight.Service{UoW: &repo.InsightUnitOfWork{Store: store}, Clock: d.Now}

	(&httptransport.Handlers{Payroll: pay, Finance: fin, Insight: ins}).Register(r.Group("/api/v1"), mw)
	return &App{Handler: r, Payroll: pay, Finance: fin, Insight: ins}, nil
}

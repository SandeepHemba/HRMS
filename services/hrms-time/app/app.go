// Package app assembles hrms-time: attendance and leave, plus the background jobs that
// belong to them (24h monitor, leave accrual, default leave types for new companies).
package app

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/attendance"
	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/defaults"
	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/leave"
	"github.com/SandeepHemba/HRMS/shared/config"
	"github.com/SandeepHemba/HRMS/shared/events"
	"github.com/SandeepHemba/HRMS/shared/middleware"
	"github.com/SandeepHemba/HRMS/shared/platform/nats"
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
	Now    func() time.Time // injectable clock; nil = wall clock
	Probes map[string]func(context.Context) bool
}

type App struct {
	Handler  http.Handler
	Monitor  *attendance.Monitor
	Accrual  *leave.Accrual
	Defaults *defaults.Seeder
	d        Deps
}

func New(d Deps) (*App, error) {
	tokens := token.NewManager(d.Cfg.Auth.JWTSecret, d.Cfg.Auth.JWTIssuer, d.Cfg.Auth.AccessTTL)
	r, err := server.NewEngine(server.Deps{Cfg: d.Cfg, Log: d.Log, PG: d.PG, Redis: d.Redis, Probes: d.Probes})
	if err != nil {
		return nil, err
	}
	mw := &middleware.Auth{Tokens: tokens, Redis: d.Redis, DB: d.PG}
	v1 := r.Group("/api/v1")
	(&attendance.Handler{Svc: &attendance.Service{DB: d.PG, Now: d.Now}}).Routes(v1, mw)
	(&leave.Handler{Svc: &leave.Service{DB: d.PG, Now: d.Now}}).Routes(v1, mw)
	return &App{
		Handler:  r,
		Monitor:  &attendance.Monitor{DB: d.PG, Log: d.Log, Interval: d.Cfg.Attendance.MonitorInterval, Now: d.Now},
		Accrual:  &leave.Accrual{DB: d.PG, Log: d.Log, Interval: d.Cfg.Leave.AccrualInterval, Now: d.Now},
		Defaults: &defaults.Seeder{DB: d.PG, Log: d.Log, Interval: d.Cfg.Leave.AccrualInterval},
		d:        d,
	}, nil
}

// StartJobs launches the background jobs and, when nc is set, the company-approved
// consumer. It returns a stop function that waits for them to finish.
func (a *App) StartJobs(ctx context.Context, nc *nats.Client) (stop func(), err error) {
	var wg sync.WaitGroup
	spawn := func(f func()) { wg.Add(1); go func() { defer wg.Done(); f() }() }
	spawn(func() { a.Monitor.Run(ctx) })
	spawn(func() { a.Accrual.Run(ctx) })
	spawn(func() { a.Defaults.Run(ctx) })
	var cc jetstream.ConsumeContext
	if nc != nil {
		cc, err = nc.Consume(ctx, "time-company-defaults", []string{events.SubjectCompanyApproved}, 8, a.Defaults.Handle)
		if err != nil {
			return nil, err
		}
	}
	return func() {
		if cc != nil {
			cc.Stop()
		}
		wg.Wait()
	}, nil
}

// Package app wires hrms-time: repositories, domain services, HTTP handlers and the
// background workers (24h attendance monitor, leave accrual, default leave types).
package app

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/domain/attendance"
	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/domain/attnotify"
	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/domain/defaults"
	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/domain/inbox"
	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/domain/leave"
	repo "github.com/SandeepHemba/HRMS/services/hrms-time/internal/repository/postgres"
	httptransport "github.com/SandeepHemba/HRMS/services/hrms-time/internal/transport/http"
	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/worker"
	"github.com/SandeepHemba/HRMS/shared/config"
	"github.com/SandeepHemba/HRMS/shared/events"
	"github.com/SandeepHemba/HRMS/shared/middleware"
	"github.com/SandeepHemba/HRMS/shared/platform/nats"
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
	Now    func() time.Time // injectable clock; nil = wall clock
	Probes map[string]func(context.Context) bool
}

// App is the assembled service: the HTTP handler and its background workers.
type App struct {
	Handler  http.Handler
	Monitor  *worker.Monitor
	Accrual  *worker.Accrual
	Defaults *worker.Defaults
	Notifier *worker.Notifier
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
	attUoW := &repo.AttendanceUnitOfWork{Store: store}
	leaveUoW := &repo.LeaveUnitOfWork{Store: store}
	attSvc := &attendance.Service{UoW: attUoW, Clock: d.Now}
	leaveSvc := &leave.Service{UoW: leaveUoW, Clock: d.Now}

	notifySvc := &attnotify.Service{Repo: &repo.AttNotify{Store: store}, Clock: d.Now}
	h := &httptransport.Handlers{Attendance: attSvc, Leave: leaveSvc, AttNotify: notifySvc, Inbox: &inbox.Service{Repo: &repo.Inbox{Store: store}}}
	h.Register(r.Group("/api/v1"), mw)

	return &App{
		Handler:  r,
		Monitor:  &worker.Monitor{Svc: attSvc, Log: d.Log, Interval: d.Cfg.Attendance.MonitorInterval, Batch: attendance.DefaultBatch, Now: d.Now},
		Notifier: &worker.Notifier{Svc: notifySvc, Log: d.Log},
		Accrual:  &worker.Accrual{Svc: &leave.Accrual{UoW: leaveUoW, Clock: d.Now}, Log: d.Log, Interval: d.Cfg.Leave.AccrualInterval},
		Defaults: &worker.Defaults{Svc: &defaults.Seeder{Repo: &repo.DefaultsRepository{Store: store}}, Log: d.Log, Interval: d.Cfg.Leave.AccrualInterval},
	}, nil
}

// StartJobs launches the background jobs and, when nc is set, the company-approved
// consumer. It returns a stop function that waits for them to finish.
func (a *App) StartJobs(ctx context.Context, nc *nats.Client) (stop func(), err error) {
	var wg sync.WaitGroup
	spawn := func(f func()) { wg.Add(1); go func() { defer wg.Done(); f() }() }
	spawn(func() { a.Monitor.Run(ctx) })
	spawn(func() { a.Notifier.Run(ctx) })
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

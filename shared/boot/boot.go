// Package boot starts the infrastructure clients a service process needs, so each
// cmd/server/main.go stays a few lines.
package boot

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/SandeepHemba/HRMS/shared/config"
	"github.com/SandeepHemba/HRMS/shared/platform/logger"
	"github.com/SandeepHemba/HRMS/shared/platform/nats"
	"github.com/SandeepHemba/HRMS/shared/platform/postgres"
	"github.com/SandeepHemba/HRMS/shared/platform/redis"
)

// Needs selects the clients to connect. Edge services (the gateway) load only the
// HTTP/CORS settings and are never given secrets or datastore credentials.
type Needs struct{ Postgres, Redis, NATS, Edge bool }

type Infra struct {
	Cfg   *config.Config
	Log   *slog.Logger
	PG    *postgres.DB
	Redis *redis.Client
	NATS  *nats.Client
	Ctx   context.Context // cancelled on SIGINT/SIGTERM
	// Init is a context for start-up work (bounded to 30s).
	Init context.Context
}

// Start loads config, builds the logger and connects what the service asked for.
// The returned func releases everything.
func Start(service string, n Needs) (*Infra, func(), error) {
	load := config.Load
	if n.Edge {
		load = config.LoadEdge
	}
	cfg, err := load()
	if err != nil {
		return nil, nil, err
	}
	log := logger.New(os.Stdout, cfg.LogLevel).With("service", service)
	slog.SetDefault(log)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	initCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	in := &Infra{Cfg: cfg, Log: log, Ctx: ctx, Init: initCtx}
	closers := []func(){stop, cancel}
	release := func() {
		for i := len(closers) - 1; i >= 0; i-- {
			closers[i]()
		}
	}
	fail := func(what string, err error) (*Infra, func(), error) {
		release()
		return nil, nil, fmt.Errorf("%s: %w", what, err)
	}
	if n.Postgres {
		if in.PG, err = postgres.New(initCtx, cfg.Postgres); err != nil {
			return fail("postgres", err)
		}
		closers = append(closers, in.PG.Close)
	}
	if n.Redis {
		if in.Redis, err = redis.New(initCtx, cfg.Redis); err != nil {
			return fail("redis", err)
		}
		closers = append(closers, func() { _ = in.Redis.Close() })
	}
	if n.NATS {
		if in.NATS, err = nats.New(initCtx, cfg.NATS, "hrms-"+service); err != nil {
			return fail("nats", err)
		}
		closers = append(closers, func() {
			if err := in.NATS.Drain(); err != nil {
				log.Error("nats drain", "error", err)
			}
		})
	}
	return in, release, nil
}

// Command api is the HRMS REST API server.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/SandeepHemba/HRMS/backend/internal/attendance"
	"github.com/SandeepHemba/HRMS/backend/internal/auth"
	"github.com/SandeepHemba/HRMS/backend/internal/company"
	"github.com/SandeepHemba/HRMS/backend/internal/config"
	"github.com/SandeepHemba/HRMS/backend/internal/employee"
	"github.com/SandeepHemba/HRMS/backend/internal/leave"
	"github.com/SandeepHemba/HRMS/backend/internal/org"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/crypto"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/logger"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/minio"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/nats"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/postgres"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/redis"
	"github.com/SandeepHemba/HRMS/backend/internal/server"
	"github.com/SandeepHemba/HRMS/backend/internal/token"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck())
	}
	if err := run(); err != nil {
		slog.Error("api terminated", "error", err)
		os.Exit(1)
	}
}

// healthcheck is the container probe (distroless images have no curl/wget).
func healthcheck() int {
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	if addr[0] == ':' {
		addr = "127.0.0.1" + addr
	}
	cli := http.Client{Timeout: 2 * time.Second}
	resp, err := cli.Get("http://" + addr + "/healthz")
	if err != nil {
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := logger.New(os.Stdout, cfg.LogLevel)
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	initCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	pg, err := postgres.New(initCtx, cfg.Postgres)
	if err != nil {
		return err
	}
	defer pg.Close()
	rc, err := redis.New(initCtx, cfg.Redis)
	if err != nil {
		return err
	}
	defer rc.Close()
	nc, err := nats.New(initCtx, cfg.NATS, "hrms-api")
	if err != nil {
		return err
	}
	store, err := minio.New(initCtx, cfg.MinIO)
	if err != nil {
		return err
	}
	cipher, err := crypto.NewFieldCipher(cfg.Crypto.FieldKey)
	if err != nil {
		return err
	}

	tokens := token.NewManager(cfg.Auth.JWTSecret, cfg.Auth.JWTIssuer, cfg.Auth.AccessTTL)
	authSvc, err := auth.NewService(pg, rc, tokens, cipher, cfg.Auth, log)
	if err != nil {
		return err
	}
	if cfg.Bootstrap.PlatformAdminEmail != "" {
		created, err := authSvc.EnsurePlatformAdmin(initCtx, cfg.Bootstrap.PlatformAdminEmail, cfg.Bootstrap.PlatformAdminPassword, cfg.Bootstrap.PlatformAdminName)
		if err != nil {
			return err
		}
		if created {
			log.Info("bootstrap platform administrator created; change its password on first sign-in")
		}
	}

	orgSvc := &org.Service{DB: pg}
	empSvc := &employee.Service{DB: pg, Auth: authSvc, Redis: rc}
	attSvc := &attendance.Service{DB: pg}
	leaveSvc := &leave.Service{DB: pg}
	companySvc := &company.Service{DB: pg, Store: store, Auth: authSvc, Cfg: cfg.Onboarding, Log: log}
	r, err := server.New(server.Deps{
		Cfg: cfg, Log: log, PG: pg, Redis: rc, Tokens: tokens, Auth: authSvc, Company: companySvc, Org: orgSvc, Employee: empSvc, Attendance: attSvc, Leave: leaveSvc,
		Probes: map[string]func(context.Context) bool{
			"nats":  func(context.Context) bool { return nc.Healthy() },
			"minio": store.Healthy,
		},
	})
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr:              cfg.HTTP.Addr,
		Handler:           r,
		ReadHeaderTimeout: cfg.HTTP.ReadHeaderTimeout,
		ReadTimeout:       cfg.HTTP.ReadTimeout,
		WriteTimeout:      cfg.HTTP.WriteTimeout,
		IdleTimeout:       cfg.HTTP.IdleTimeout,
		MaxHeaderBytes:    64 << 10,
	}
	errc := make(chan error, 1)
	go func() {
		log.Info("api listening", "addr", cfg.HTTP.Addr, "env", cfg.Env)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errc <- err
		}
	}()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutdown signal received, draining")
	sctx, scancel := context.WithTimeout(context.Background(), cfg.HTTP.ShutdownTimeout)
	defer scancel()
	if err := srv.Shutdown(sctx); err != nil {
		log.Error("http shutdown", "error", err)
	}
	if err := nc.Drain(); err != nil {
		log.Error("nats drain", "error", err)
	}
	log.Info("shutdown complete")
	return nil
}

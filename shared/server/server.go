// Package server holds the HTTP scaffolding every HRMS service shares: the Gin
// engine with its middleware stack, liveness/readiness probes, a graceful serve
// loop and the container healthcheck.
package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/SandeepHemba/HRMS/shared/config"
	"github.com/SandeepHemba/HRMS/shared/middleware"
	"github.com/SandeepHemba/HRMS/shared/platform/postgres"
	"github.com/SandeepHemba/HRMS/shared/platform/redis"
)

type Deps struct {
	Cfg   *config.Config
	Log   *slog.Logger
	PG    *postgres.DB  // optional (gateway has none)
	Redis *redis.Client // optional
	// Edge adds the browser-facing middleware (secure headers, CORS). Only the gateway sets it.
	Edge bool
	// Probes are extra readiness checks (NATS, MinIO, upstream services).
	Probes map[string]func(context.Context) bool
}

// NewEngine builds the engine with the common middleware and the /healthz and /readyz probes.
func NewEngine(d Deps) (*gin.Engine, error) {
	if d.Cfg.IsProduction() {
		gin.SetMode(gin.ReleaseMode)
	}
	r := gin.New()
	r.HandleMethodNotAllowed = true
	if err := r.SetTrustedProxies(d.Cfg.HTTP.TrustedProxies); err != nil {
		return nil, err
	}
	r.Use(middleware.RequestID(), middleware.Recovery(d.Log), middleware.AccessLog(d.Log))
	if d.Edge {
		r.Use(middleware.SecureHeaders(d.Cfg.IsProduction()), middleware.CORS(d.Cfg.HTTP.CORSOrigins))
	}
	r.Use(middleware.BodyLimit(d.Cfg.HTTP.MaxBodyBytes, d.Cfg.HTTP.MaxUploadBytes), middleware.RejectNUL(), middleware.Meta())

	r.GET("/healthz", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) })
	r.GET("/readyz", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
		defer cancel()
		checks := map[string]bool{}
		if d.PG != nil {
			checks["postgres"] = d.PG.Ping(ctx) == nil
		}
		if d.Redis != nil {
			checks["redis"] = d.Redis.Ping(ctx).Err() == nil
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
	return r, nil
}

// Serve runs h until ctx is cancelled, then drains in-flight requests.
func Serve(ctx context.Context, name string, cfg *config.Config, h http.Handler, log *slog.Logger) error {
	srv := &http.Server{
		Addr:              cfg.HTTP.Addr,
		Handler:           h,
		ReadHeaderTimeout: cfg.HTTP.ReadHeaderTimeout,
		ReadTimeout:       cfg.HTTP.ReadTimeout,
		WriteTimeout:      cfg.HTTP.WriteTimeout,
		IdleTimeout:       cfg.HTTP.IdleTimeout,
		MaxHeaderBytes:    64 << 10,
	}
	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "service", name, "addr", cfg.HTTP.Addr, "env", cfg.Env)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errc <- err
		}
	}()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutdown signal received, draining", "service", name)
	sctx, cancel := context.WithTimeout(context.Background(), cfg.HTTP.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil {
		log.Error("http shutdown", "error", err)
	}
	return nil
}

// Healthcheck is the container probe (distroless images have no curl/wget). Call it
// from main when os.Args[1] == "healthcheck".
func Healthcheck() int {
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

// Package gateway is the stable public entry point of hrms-gateway. The implementation lives
// under internal/; this facade keeps the import path used by the cross-service tests.
package gateway

import (
	"log/slog"
	"net/http"

	"github.com/SandeepHemba/HRMS/services/hrms-gateway/internal/app"
	"github.com/SandeepHemba/HRMS/shared/config"
)

// Routes maps a path prefix (e.g. "/api/v1/auth") to an upstream base URL.
type Routes = app.Routes

// DefaultRoutes is the area-to-service map. Upstream hosts are the compose service names.
func DefaultRoutes(identity, workforce, timeSvc string, extra ...string) Routes {
	return app.DefaultRoutes(identity, workforce, timeSvc, extra...)
}

// New builds the gateway handler.
func New(cfg *config.Config, log *slog.Logger, routes Routes) (http.Handler, error) {
	return app.New(cfg, log, routes)
}

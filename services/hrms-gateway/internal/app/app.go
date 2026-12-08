// Package app assembles hrms-gateway: it turns the validated upstream configuration into the
// route table and the HTTP handler. The gateway has no database, repositories or domain
// services; it only proxies.
package app

import (
	"log/slog"
	"net/http"

	"github.com/SandeepHemba/HRMS/services/hrms-gateway/internal/config"
	httptransport "github.com/SandeepHemba/HRMS/services/hrms-gateway/internal/transport/http"
	shared "github.com/SandeepHemba/HRMS/shared/config"
)

// Routes maps a path prefix to an upstream base URL.
type Routes = httptransport.Routes

// DefaultRoutes is the area-to-service map for the given upstream URLs.
func DefaultRoutes(identity, workforce, timeSvc string, extra ...string) Routes {
	return httptransport.DefaultRoutes(identity, workforce, timeSvc, extra...)
}

// RoutesFor derives the route table from validated configuration.
func RoutesFor(u config.Upstreams) Routes {
	return DefaultRoutes(u.Identity, u.Workforce, u.Time, u.Payroll, u.Operations)
}

// New builds the gateway handler.
func New(cfg *shared.Config, log *slog.Logger, routes Routes) (http.Handler, error) {
	return httptransport.New(cfg, log, routes)
}

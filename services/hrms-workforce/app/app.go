// Package app is the public entry point of hrms-workforce. It is a thin facade over the
// internal packages so end-to-end tests (a separate module) can build the service.
package app

import (
	"net/http"

	"github.com/SandeepHemba/HRMS/services/hrms-workforce/internal/app"
)

// Deps are the process-level dependencies of the service.
type Deps = app.Deps

// New assembles the service and returns its HTTP handler.
func New(d Deps) (http.Handler, error) { return app.New(d) }

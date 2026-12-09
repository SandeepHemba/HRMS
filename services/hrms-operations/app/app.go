// Package app is the public face of hrms-operations: a thin facade over the internal
// assembly, kept so the end-to-end tests and the server entrypoint depend on a small,
// stable surface while the layers behind it evolve.
package app

import (
	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/app"
)

// Deps are the process-level dependencies of the service.
type Deps = app.Deps

// App is the assembled service (HTTP handler plus its domain services).
type App = app.App

// New assembles hrms-operations.
func New(d Deps) (*App, error) { return app.New(d) }

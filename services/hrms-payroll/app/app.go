// Package app is the public face of hrms-payroll: a thin facade over the internal assembly,
// kept so the end-to-end tests and the server entrypoint depend on a small, stable surface
// while the layers behind it evolve.
package app

import (
	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/app"
	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
)

// Deps are the process-level dependencies of the service.
type Deps = app.Deps

// App is the assembled service (HTTP handler plus its domain services).
type App = app.App

// ObjectStore is the object-storage adapter the service needs.
type ObjectStore = payroll.ObjectStore

// New assembles hrms-payroll.
func New(d Deps) (*App, error) { return app.New(d) }

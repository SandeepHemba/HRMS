// Package app is the public entry point of hrms-identity. It is a thin facade over the
// internal packages so end-to-end tests (a separate module) can build the service.
package app

import (
	"context"

	"github.com/SandeepHemba/HRMS/services/hrms-identity/internal/app"
)

// ObjectStore is the object storage the onboarding flow needs.
type ObjectStore = app.ObjectStore

// Deps are the process-level dependencies of the service.
type Deps = app.Deps

// App is the assembled service.
type App = app.App

// New assembles the service.
func New(ctx context.Context, d Deps) (*App, error) { return app.New(ctx, d) }

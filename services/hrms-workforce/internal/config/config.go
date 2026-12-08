// Package config holds hrms-workforce's typed startup configuration: the shared settings
// plus the employee bulk-import limits, validated once before the server starts.
package config

import (
	"errors"
	"fmt"

	shared "github.com/SandeepHemba/HRMS/shared/config"
)

// Config is everything the workforce service needs at startup.
type Config struct {
	Shared *shared.Config
}

// Load wraps the shared configuration and validates the result.
func Load(sc *shared.Config) (*Config, error) {
	c := &Config{Shared: sc}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return c, nil
}

// Validate reports every problem at once so a bad deployment fails fast with a full list.
func (c *Config) Validate() error {
	if c.Shared == nil {
		return errors.New("shared configuration is missing")
	}
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	if c.Shared.Postgres.URL == "" {
		add("DATABASE_URL is required")
	}
	if c.Shared.Redis.Addr == "" {
		add("REDIS_ADDR is required")
	}
	if len(c.Shared.Auth.JWTSecret) < 32 {
		add("JWT_SECRET must be at least 32 characters")
	}
	if c.Shared.Auth.JWTIssuer == "" {
		add("JWT issuer must not be empty")
	}
	if c.Shared.Auth.AccessTTL <= 0 {
		add("access token TTL must be > 0")
	}
	return errors.Join(errs...)
}

// Package config holds hrms-identity's typed startup configuration: the shared settings
// checked once, at start-up, for everything the identity service depends on (token
// signing, field encryption, lockout and reset-code policy, bootstrap administrator and
// onboarding limits), reporting every problem at once.
package config

import (
	"errors"
	"fmt"

	shared "github.com/SandeepHemba/HRMS/shared/config"
	"github.com/SandeepHemba/HRMS/shared/identity"
)

// Minimum secret sizes.
const (
	MinJWTSecretBytes = 32
	FieldKeyBytes     = 32
)

// Config is everything the identity service needs at startup.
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
	s := c.Shared

	if s.Postgres.URL == "" {
		add("DATABASE_URL is required")
	}
	if s.Redis.Addr == "" {
		add("REDIS_ADDR is required")
	}

	// Token signing.
	a := s.Auth
	if len(a.JWTSecret) < MinJWTSecretBytes {
		add("JWT_SECRET must be at least %d characters", MinJWTSecretBytes)
	}
	if a.JWTIssuer == "" {
		add("JWT issuer must not be empty")
	}
	if a.AccessTTL <= 0 {
		add("access token TTL must be > 0")
	}
	if a.RefreshTTL <= a.AccessTTL {
		add("refresh token TTL must be longer than the access token TTL")
	}

	// Field encryption (TOTP secrets).
	if len(s.Crypto.FieldKey) != FieldKeyBytes {
		add("FIELD_ENCRYPTION_KEY must decode to %d bytes, got %d", FieldKeyBytes, len(s.Crypto.FieldKey))
	}

	// Lockout and throttling.
	if a.MaxFailedAttempts < 1 {
		add("max failed login attempts must be >= 1")
	}
	if a.LockDuration <= 0 {
		add("account lock duration must be > 0")
	}
	if a.LoginRatePerMinute < 1 {
		add("login rate limit must be >= 1 per minute")
	}
	if a.AuthRatePerMinute < 1 {
		add("auth rate limit must be >= 1 per minute")
	}
	if a.ExposeResetOTP && s.Env == "production" {
		add("AUTH_EXPOSE_RESET_OTP must not be enabled in production")
	}

	// Bootstrap platform administrator: both fields or neither, and a policy-compliant secret.
	b := s.Bootstrap
	switch {
	case b.PlatformAdminEmail == "" && b.PlatformAdminPassword == "":
	case b.PlatformAdminEmail == "" || b.PlatformAdminPassword == "":
		add("bootstrap platform admin needs both an e-mail and a password")
	default:
		if _, ok := identity.NormalizeEmail(b.PlatformAdminEmail); !ok {
			add("bootstrap platform admin e-mail is not valid")
		}
		if msg := identity.ValidatePassword(b.PlatformAdminPassword); msg != "" {
			add("bootstrap platform admin password %s", msg)
		}
	}

	// Onboarding.
	o := s.Onboarding
	if o.TokenTTL <= 0 {
		add("onboarding token TTL must be > 0")
	}
	if o.MaxCertBytes <= 0 {
		add("onboarding certificate size limit must be > 0")
	}
	if len(o.AllowedCertMIME) == 0 {
		add("onboarding must allow at least one certificate type")
	}
	return errors.Join(errs...)
}

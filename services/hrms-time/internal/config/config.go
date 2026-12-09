// Package config holds hrms-time's typed startup configuration: the shared settings plus
// the attendance-monitor, leave-accrual and defaults-sweep tunables, validated once
// before the server and its background jobs start. (GPS capture is a per-location policy
// stored with the location, not a startup setting.)
package config

import (
	"errors"
	"fmt"
	"net/url"
	"time"

	shared "github.com/SandeepHemba/HRMS/shared/config"
)

// MaxInterval bounds every job interval; a larger value is almost certainly a typo
// (for example hours entered as seconds) and would silently disable the rule.
const MaxInterval = 24 * time.Hour

// Monitor tunes the 24-hour attendance monitor (reminders and auto-absent).
type Monitor struct {
	Interval time.Duration
	Batch    int
}

// Accrual tunes the leave-accrual job.
type Accrual struct {
	Interval time.Duration
}

// Defaults tunes the default-leave-types sweep.
type Defaults struct {
	Interval time.Duration
}

// Config is everything the time service needs at startup.
type Config struct {
	Shared   *shared.Config
	Monitor  Monitor
	Accrual  Accrual
	Defaults Defaults
}

// Load wraps the shared configuration with the job tunables and validates the result.
func Load(sc *shared.Config) (*Config, error) {
	c := &Config{Shared: sc}
	if sc != nil {
		c.Monitor = Monitor{Interval: sc.Attendance.MonitorInterval, Batch: 100}
		c.Accrual = Accrual{Interval: sc.Leave.AccrualInterval}
		c.Defaults = Defaults{Interval: sc.Leave.AccrualInterval}
	}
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
	if len(s.Auth.JWTSecret) < 32 {
		add("JWT_SECRET must be at least 32 characters")
	}
	if s.Auth.JWTIssuer == "" {
		add("JWT issuer must not be empty")
	}
	if s.Auth.AccessTTL <= 0 {
		add("access token TTL must be > 0")
	}

	// The company-approved consumer needs NATS.
	n := s.NATS
	if u, err := url.Parse(n.URL); err != nil || u.Host == "" {
		add("NATS_URL must be a nats://host:port URL, got %q", n.URL)
	}
	if n.StreamName == "" {
		add("NATS stream name must not be empty")
	}

	interval := func(name string, d time.Duration) {
		if d <= 0 || d > MaxInterval {
			add("%s must be > 0 and at most %s, got %s", name, MaxInterval, d)
		}
	}
	interval("ATTENDANCE_MONITOR_INTERVAL", c.Monitor.Interval)
	interval("LEAVE_ACCRUAL_INTERVAL", c.Accrual.Interval)
	interval("default leave types sweep interval", c.Defaults.Interval)
	if c.Monitor.Batch < 1 {
		add("attendance monitor batch must be >= 1")
	}
	return errors.Join(errs...)
}

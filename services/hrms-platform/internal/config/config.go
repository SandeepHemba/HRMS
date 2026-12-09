// Package config holds hrms-platform's typed startup configuration: the shared settings plus
// the relay and housekeeping tunables, validated once before any worker starts.
package config

import (
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"time"

	shared "github.com/SandeepHemba/HRMS/shared/config"
)

// Relay tunes the transactional-outbox relay.
type Relay struct {
	Batch       int32
	MaxAttempts int32
	Interval    time.Duration
}

// Housekeeping tunes the periodic clean-up.
type Housekeeping struct {
	Interval        time.Duration
	OutboxRetention time.Duration
}

// Config is everything the platform service needs at startup.
type Config struct {
	Shared       *shared.Config
	Relay        Relay
	Housekeeping Housekeeping
}

// Load wraps the shared configuration with the platform defaults and validates the result.
func Load(sc *shared.Config) (*Config, error) {
	c := &Config{
		Shared:       sc,
		Relay:        Relay{Batch: 50, MaxAttempts: 10, Interval: time.Second},
		Housekeeping: Housekeeping{Interval: time.Hour, OutboxRetention: 7 * 24 * time.Hour},
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return c, nil
}

// Validate reports every problem at once so a bad deployment fails fast with a full list.
func (c *Config) Validate() error {
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	if c.Shared == nil {
		return errors.New("shared configuration is missing")
	}
	n := c.Shared.NATS
	if u, err := url.Parse(n.URL); err != nil || u.Host == "" {
		add("NATS_URL must be a nats://host:port URL, got %q", n.URL)
	}
	if n.StreamName == "" {
		add("NATS stream name must not be empty")
	}
	if len(n.Subjects) == 0 {
		add("NATS_SUBJECTS must list at least one subject")
	}
	if s := c.Shared.SMTP; s.Host != "" {
		if s.Port < 1 || s.Port > 65535 {
			add("SMTP_PORT must be 1-65535, got %d", s.Port)
		}
		if _, err := mail.ParseAddress(s.From); err != nil {
			add("SMTP_FROM must be a valid address, got %q", s.From)
		}
	}
	if c.Relay.Batch < 1 {
		add("relay batch must be >= 1")
	}
	if c.Relay.MaxAttempts < 1 {
		add("relay max attempts must be >= 1")
	}
	if c.Relay.Interval <= 0 {
		add("relay interval must be > 0")
	}
	if c.Housekeeping.Interval <= 0 {
		add("housekeeping interval must be > 0")
	}
	if c.Housekeeping.OutboxRetention <= 0 {
		add("outbox retention must be > 0")
	}
	return errors.Join(errs...)
}

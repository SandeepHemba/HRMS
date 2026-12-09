// Package config holds the gateway's typed startup configuration: the shared platform
// settings plus the upstream service URLs, validated once before the server starts.
package config

import (
	"fmt"
	"net/url"

	shared "github.com/SandeepHemba/HRMS/shared/config"
)

// Upstreams are the base URLs of the services the gateway proxies to.
type Upstreams struct {
	Identity   string
	Workforce  string
	Time       string
	Payroll    string
	Operations string
}

// Config is everything the gateway needs at startup.
type Config struct {
	Shared    *shared.Config
	Upstreams Upstreams
}

// Load reads the upstream URLs through getenv (os.Getenv in production) and validates them.
func Load(sc *shared.Config, getenv func(string) string) (*Config, error) {
	val := func(key, def string) string {
		if v := getenv(key); v != "" {
			return v
		}
		return def
	}
	c := &Config{Shared: sc, Upstreams: Upstreams{
		Identity:   val("IDENTITY_URL", "http://hrms-identity:8081"),
		Workforce:  val("WORKFORCE_URL", "http://hrms-workforce:8082"),
		Time:       val("TIME_URL", "http://hrms-time:8083"),
		Payroll:    val("PAYROLL_URL", "http://hrms-payroll:8085"),
		Operations: val("OPERATIONS_URL", "http://hrms-operations:8086"),
	}}
	if err := c.Upstreams.Validate(); err != nil {
		return nil, err
	}
	return c, nil
}

// Validate rejects upstream URLs that are not absolute http(s) URLs with a host.
func (u Upstreams) Validate() error {
	for name, raw := range map[string]string{"IDENTITY_URL": u.Identity, "WORKFORCE_URL": u.Workforce, "TIME_URL": u.Time,
		"PAYROLL_URL": u.Payroll, "OPERATIONS_URL": u.Operations} {
		p, err := url.Parse(raw)
		if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" {
			return fmt.Errorf("%s must be an absolute http(s) URL, got %q", name, raw)
		}
	}
	return nil
}

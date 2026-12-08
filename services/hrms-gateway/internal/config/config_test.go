package config

import (
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoadDefaultsMatchComposeHosts(t *testing.T) {
	c, err := Load(nil, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	want := Upstreams{"http://hrms-identity:8081", "http://hrms-workforce:8082", "http://hrms-time:8083", "http://hrms-payroll:8085", "http://hrms-operations:8086"}
	if c.Upstreams != want {
		t.Fatalf("defaults changed: %+v", c.Upstreams)
	}
}

func TestLoadOverridesAndRejectsBadURLs(t *testing.T) {
	c, err := Load(nil, env(map[string]string{"PAYROLL_URL": "http://payroll.internal:9000"}))
	if err != nil || c.Upstreams.Payroll != "http://payroll.internal:9000" {
		t.Fatalf("override: %v %+v", err, c)
	}
	for _, bad := range []string{"hrms-time:8083", "ftp://x:1", "http://", "::::"} {
		if _, err := Load(nil, env(map[string]string{"TIME_URL": bad})); err == nil || !strings.Contains(err.Error(), "TIME_URL") {
			t.Errorf("TIME_URL=%q must be rejected, got %v", bad, err)
		}
	}
}

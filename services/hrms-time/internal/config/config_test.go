package config

import (
	"strings"
	"testing"
	"time"

	shared "github.com/SandeepHemba/HRMS/shared/config"
)

func valid() *shared.Config {
	return &shared.Config{
		Postgres:   shared.Postgres{URL: "postgres://u:p@localhost/db"},
		Redis:      shared.Redis{Addr: "localhost:6379"},
		NATS:       shared.NATS{URL: "nats://localhost:4222", StreamName: "HRMS"},
		Auth:       shared.Auth{JWTSecret: []byte(strings.Repeat("j", 40)), JWTIssuer: "hrms", AccessTTL: 15 * time.Minute},
		Attendance: shared.Attendance{MonitorInterval: 30 * time.Second},
		Leave:      shared.Leave{AccrualInterval: time.Hour},
	}
}

func TestLoadAcceptsValid(t *testing.T) {
	c, err := Load(valid())
	if err != nil {
		t.Fatal(err)
	}
	if c.Monitor.Interval != 30*time.Second || c.Monitor.Batch != 100 || c.Accrual.Interval != time.Hour || c.Defaults.Interval != time.Hour {
		t.Fatalf("job tunables not derived from shared config: %+v", c)
	}
}

func TestLoadRejectsNilShared(t *testing.T) {
	if _, err := Load(nil); err == nil {
		t.Fatal("expected error")
	}
}

func TestIntervalsAreValidated(t *testing.T) {
	for name, tc := range map[string]struct {
		mutate func(*shared.Config)
		want   string
	}{
		"monitor zero":     {func(c *shared.Config) { c.Attendance.MonitorInterval = 0 }, "ATTENDANCE_MONITOR_INTERVAL"},
		"monitor too big":  {func(c *shared.Config) { c.Attendance.MonitorInterval = 48 * time.Hour }, "ATTENDANCE_MONITOR_INTERVAL"},
		"accrual negative": {func(c *shared.Config) { c.Leave.AccrualInterval = -time.Second }, "LEAVE_ACCRUAL_INTERVAL"},
		"accrual too big":  {func(c *shared.Config) { c.Leave.AccrualInterval = 30 * 24 * time.Hour }, "LEAVE_ACCRUAL_INTERVAL"},
	} {
		t.Run(name, func(t *testing.T) {
			sc := valid()
			tc.mutate(sc)
			_, err := Load(sc)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want error mentioning %q, got %v", tc.want, err)
			}
		})
	}
}

func TestBatchMustBePositive(t *testing.T) {
	c, _ := Load(valid())
	c.Monitor.Batch = 0
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "batch") {
		t.Fatalf("got %v", err)
	}
}

func TestLoadReportsEveryProblem(t *testing.T) {
	sc := valid()
	sc.Postgres.URL, sc.Redis.Addr = "", ""
	sc.Auth.JWTSecret, sc.Auth.JWTIssuer, sc.Auth.AccessTTL = []byte("short"), "", 0
	sc.NATS = shared.NATS{}
	sc.Attendance.MonitorInterval, sc.Leave.AccrualInterval = 0, 0
	_, err := Load(sc)
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{"DATABASE_URL", "REDIS_ADDR", "JWT_SECRET", "issuer", "TTL", "NATS_URL", "stream", "ATTENDANCE_MONITOR_INTERVAL", "LEAVE_ACCRUAL_INTERVAL"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in %v", want, err)
		}
	}
}

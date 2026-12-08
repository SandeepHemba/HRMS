package config

import (
	"strings"
	"testing"
	"time"

	shared "github.com/SandeepHemba/HRMS/shared/config"
)

func valid() *shared.Config {
	return &shared.Config{
		Env:      "development",
		Postgres: shared.Postgres{URL: "postgres://u:p@localhost/db"},
		Redis:    shared.Redis{Addr: "localhost:6379"},
		Auth: shared.Auth{
			JWTSecret:          []byte(strings.Repeat("j", 40)),
			JWTIssuer:          "hrms",
			AccessTTL:          15 * time.Minute,
			RefreshTTL:         24 * time.Hour,
			MaxFailedAttempts:  5,
			LockDuration:       15 * time.Minute,
			LoginRatePerMinute: 10,
			AuthRatePerMinute:  30,
		},
		Crypto: shared.Crypto{FieldKey: make([]byte, 32)},
		Onboarding: shared.Onboarding{
			TokenTTL:        time.Hour,
			MaxCertBytes:    5 << 20,
			AllowedCertMIME: []string{"application/pdf"},
		},
	}
}

func problems(t *testing.T, mutate func(*shared.Config)) string {
	t.Helper()
	sc := valid()
	mutate(sc)
	_, err := Load(sc)
	if err == nil {
		t.Fatal("expected a validation error")
	}
	return err.Error()
}

func TestLoadAcceptsValid(t *testing.T) {
	if _, err := Load(valid()); err != nil {
		t.Fatal(err)
	}
}

func TestLoadRejectsNilShared(t *testing.T) {
	if _, err := Load(nil); err == nil {
		t.Fatal("expected error")
	}
}

func TestJWTSettings(t *testing.T) {
	for name, tc := range map[string]struct {
		mutate func(*shared.Config)
		want   string
	}{
		"short secret":       {func(c *shared.Config) { c.Auth.JWTSecret = []byte("short") }, "JWT_SECRET"},
		"no issuer":          {func(c *shared.Config) { c.Auth.JWTIssuer = "" }, "issuer"},
		"no access ttl":      {func(c *shared.Config) { c.Auth.AccessTTL = 0 }, "access token TTL"},
		"refresh <= access":  {func(c *shared.Config) { c.Auth.RefreshTTL = c.Auth.AccessTTL }, "refresh token TTL"},
		"missing connection": {func(c *shared.Config) { c.Postgres.URL, c.Redis.Addr = "", "" }, "DATABASE_URL"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := problems(t, tc.mutate); !strings.Contains(got, tc.want) {
				t.Fatalf("missing %q in %v", tc.want, got)
			}
		})
	}
}

func TestFieldEncryptionKeySize(t *testing.T) {
	for _, n := range []int{0, 16, 31, 33} {
		got := problems(t, func(c *shared.Config) { c.Crypto.FieldKey = make([]byte, n) })
		if !strings.Contains(got, "FIELD_ENCRYPTION_KEY") {
			t.Errorf("key of %d bytes accepted: %v", n, got)
		}
	}
}

func TestLockoutAndOTPPolicy(t *testing.T) {
	for name, tc := range map[string]struct {
		mutate func(*shared.Config)
		want   string
	}{
		"no attempts": {func(c *shared.Config) { c.Auth.MaxFailedAttempts = 0 }, "failed login attempts"},
		"no lock":     {func(c *shared.Config) { c.Auth.LockDuration = 0 }, "lock duration"},
		"login rate":  {func(c *shared.Config) { c.Auth.LoginRatePerMinute = 0 }, "login rate"},
		"auth rate":   {func(c *shared.Config) { c.Auth.AuthRatePerMinute = 0 }, "auth rate"},
		"otp in prod": {func(c *shared.Config) { c.Env, c.Auth.ExposeResetOTP = "production", true }, "AUTH_EXPOSE_RESET_OTP"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := problems(t, tc.mutate); !strings.Contains(got, tc.want) {
				t.Fatalf("missing %q in %v", tc.want, got)
			}
		})
	}
	sc := valid()
	sc.Auth.ExposeResetOTP = true // allowed outside production
	if _, err := Load(sc); err != nil {
		t.Fatalf("expose OTP in development must be allowed: %v", err)
	}
}

func TestBootstrapAdmin(t *testing.T) {
	both := func(email, pw string) func(*shared.Config) {
		return func(c *shared.Config) { c.Bootstrap.PlatformAdminEmail, c.Bootstrap.PlatformAdminPassword = email, pw }
	}
	if _, err := Load(func() *shared.Config { c := valid(); both("admin@example.com", "Str0ng!Passw0rd#42")(c); return c }()); err != nil {
		t.Fatalf("valid bootstrap admin rejected: %v", err)
	}
	if got := problems(t, both("admin@example.com", "")); !strings.Contains(got, "both") {
		t.Errorf("email without password: %v", got)
	}
	if got := problems(t, both("", "Str0ng!Passw0rd#42")); !strings.Contains(got, "both") {
		t.Errorf("password without email: %v", got)
	}
	if got := problems(t, both("not-an-email", "Str0ng!Passw0rd#42")); !strings.Contains(got, "e-mail") {
		t.Errorf("bad email: %v", got)
	}
	if got := problems(t, both("admin@example.com", "weak")); !strings.Contains(got, "password") {
		t.Errorf("weak password: %v", got)
	}
}

func TestOnboardingLimits(t *testing.T) {
	for name, mutate := range map[string]func(*shared.Config){
		"ttl":  func(c *shared.Config) { c.Onboarding.TokenTTL = 0 },
		"size": func(c *shared.Config) { c.Onboarding.MaxCertBytes = 0 },
		"mime": func(c *shared.Config) { c.Onboarding.AllowedCertMIME = nil },
	} {
		t.Run(name, func(t *testing.T) { problems(t, mutate) })
	}
}

func TestLoadReportsEveryProblem(t *testing.T) {
	_, err := Load(&shared.Config{})
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{"DATABASE_URL", "REDIS_ADDR", "JWT_SECRET", "FIELD_ENCRYPTION_KEY", "onboarding"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in %v", want, err)
		}
	}
}

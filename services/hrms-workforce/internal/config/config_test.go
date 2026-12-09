package config

import (
	"strings"
	"testing"
	"time"

	shared "github.com/SandeepHemba/HRMS/shared/config"
)

func valid() *shared.Config {
	return &shared.Config{
		Postgres: shared.Postgres{URL: "postgres://u:p@localhost/db"},
		Redis:    shared.Redis{Addr: "localhost:6379"},
		Auth:     shared.Auth{JWTSecret: []byte(strings.Repeat("j", 40)), JWTIssuer: "hrms", AccessTTL: 15 * time.Minute},
	}
}

func TestLoadAcceptsValid(t *testing.T) {
	if _, err := Load(valid()); err != nil {
		t.Fatal(err)
	}
}

func TestLoadReportsEveryProblem(t *testing.T) {
	sc := valid()
	sc.Postgres.URL, sc.Redis.Addr = "", ""
	sc.Auth.JWTSecret, sc.Auth.JWTIssuer, sc.Auth.AccessTTL = []byte("short"), "", 0
	_, err := Load(sc)
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{"DATABASE_URL", "REDIS_ADDR", "JWT_SECRET", "issuer", "TTL"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in %v", want, err)
		}
	}
}

func TestLoadRejectsNilShared(t *testing.T) {
	if _, err := Load(nil); err == nil {
		t.Fatal("expected error")
	}
}

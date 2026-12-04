package config

import (
	"encoding/base64"
	"strings"
	"testing"
)

func env(over map[string]string) func(string) string {
	base := map[string]string{
		"DATABASE_URL": "postgres://u:p@localhost:5432/hrms", "REDIS_ADDR": "localhost:6379", "NATS_URL": "nats://localhost:4222",
		"MINIO_ENDPOINT": "localhost:9000", "MINIO_ACCESS_KEY": "k", "MINIO_SECRET_KEY": "s",
		"JWT_SECRET":           strings.Repeat("j", 40),
		"FIELD_ENCRYPTION_KEY": base64.StdEncoding.EncodeToString(make([]byte, 32)),
	}
	for k, v := range over {
		base[k] = v
	}
	return func(k string) string { return base[k] }
}

func TestLoadDefaults(t *testing.T) {
	c, err := load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTP.Addr != ":8080" || c.Auth.AccessTTL.Minutes() != 15 || !c.Auth.TOTPEnforcedRoles["COMPANY_ADMIN"] || len(c.Crypto.FieldKey) != 32 {
		t.Fatalf("unexpected defaults: %+v", c.Auth)
	}
}

func TestLoadRejects(t *testing.T) {
	cases := map[string]map[string]string{
		"missing db":         {"DATABASE_URL": ""},
		"short jwt":          {"JWT_SECRET": "short"},
		"bad key length":     {"FIELD_ENCRYPTION_KEY": base64.StdEncoding.EncodeToString(make([]byte, 16))},
		"bad key base64":     {"FIELD_ENCRYPTION_KEY": "%%%"},
		"bad env":            {"APP_ENV": "prod"},
		"bad db scheme":      {"DATABASE_URL": "mysql://x"},
		"refresh<=access":    {"REFRESH_TOKEN_TTL": "10m"},
		"bootstrap partial":  {"BOOTSTRAP_PLATFORM_ADMIN_EMAIL": "a@b.co"},
		"bootstrap weak":     {"BOOTSTRAP_PLATFORM_ADMIN_EMAIL": "a@b.co", "BOOTSTRAP_PLATFORM_ADMIN_PASSWORD": "short"},
		"prod no cors":       {"APP_ENV": "production", "SMTP_HOST": "smtp"},
		"prod wildcard":      {"APP_ENV": "production", "SMTP_HOST": "smtp", "CORS_ALLOWED_ORIGINS": "*"},
		"prod default minio": {"APP_ENV": "production", "SMTP_HOST": "smtp", "CORS_ALLOWED_ORIGINS": "https://a.example", "MINIO_ACCESS_KEY": "minioadmin"},
		"bad duration":       {"ACCESS_TOKEN_TTL": "soon"},
	}
	for name, over := range cases {
		if _, err := load(env(over)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	if _, err := load(env(map[string]string{"APP_ENV": "production", "SMTP_HOST": "smtp", "CORS_ALLOWED_ORIGINS": "https://hr.example.com"})); err != nil {
		t.Errorf("valid production config rejected: %v", err)
	}
}

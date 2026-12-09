package config

import (
	"bytes"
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
		NATS:     shared.NATS{URL: "nats://localhost:4222", StreamName: "HRMS"},
		Auth:     shared.Auth{JWTSecret: []byte(strings.Repeat("j", 40)), JWTIssuer: "hrms", AccessTTL: 15 * time.Minute},
		Crypto:   shared.Crypto{FieldKey: bytes.Repeat([]byte{7}, 32)},
		MinIO:    shared.MinIO{Endpoint: "minio:9000", AccessKey: "key", SecretKey: "secret", Bucket: "hrms", PresignTTL: 10 * time.Minute, PublicEndpoint: "localhost:9000"},
	}
}

func fails(t *testing.T, mutate func(*shared.Config), want string) {
	t.Helper()
	sc := valid()
	mutate(sc)
	if _, err := Load(sc); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("want error mentioning %q, got %v", want, err)
	}
}

func TestLoadAcceptsValid(t *testing.T) {
	c, err := Load(valid())
	if err != nil {
		t.Fatal(err)
	}
	if c.Storage.Endpoint != "minio:9000" || c.Storage.Bucket != "hrms" || c.Storage.PresignTTL != 10*time.Minute || !c.EncryptsBankAccounts {
		t.Fatalf("typed settings not derived: %+v", c)
	}
}

func TestLoadRejectsNilShared(t *testing.T) {
	if _, err := Load(nil); err == nil {
		t.Fatal("expected error")
	}
}

func TestStorageIsValidated(t *testing.T) {
	for name, tc := range map[string]struct {
		mutate func(*shared.Config)
		want   string
	}{
		"no endpoint":          {func(c *shared.Config) { c.MinIO.Endpoint = "" }, "MINIO_ENDPOINT is required"},
		"endpoint scheme":      {func(c *shared.Config) { c.MinIO.Endpoint = "http://minio:9000" }, "MINIO_ENDPOINT"},
		"public endpoint path": {func(c *shared.Config) { c.MinIO.PublicEndpoint = "files.example.com/x" }, "MINIO_PUBLIC_ENDPOINT"},
		"no access key":        {func(c *shared.Config) { c.MinIO.AccessKey = "" }, "MINIO_ACCESS_KEY"},
		"no secret key":        {func(c *shared.Config) { c.MinIO.SecretKey = "" }, "MINIO_SECRET_KEY"},
		"empty bucket":         {func(c *shared.Config) { c.MinIO.Bucket = "" }, "MINIO_BUCKET"},
		"uppercase bucket":     {func(c *shared.Config) { c.MinIO.Bucket = "HRMS" }, "MINIO_BUCKET"},
		"presign zero":         {func(c *shared.Config) { c.MinIO.PresignTTL = 0 }, "MINIO_PRESIGN_TTL"},
		"presign over a week":  {func(c *shared.Config) { c.MinIO.PresignTTL = 8 * 24 * time.Hour }, "MINIO_PRESIGN_TTL"},
	} {
		t.Run(name, func(t *testing.T) { fails(t, tc.mutate, tc.want) })
	}
	sc := valid()
	sc.MinIO.PresignTTL = MaxPresignTTL
	sc.MinIO.PublicEndpoint = ""
	if _, err := Load(sc); err != nil {
		t.Fatalf("boundary values should be valid: %v", err)
	}
}

func TestNATSIsRequiredAndWellFormed(t *testing.T) {
	for _, bad := range []string{"", "localhost:4222", "http://localhost:4222", "nats://"} {
		bad := bad
		fails(t, func(c *shared.Config) { c.NATS.URL = bad }, "NATS_URL")
	}
	fails(t, func(c *shared.Config) { c.NATS.StreamName = "" }, "NATS_STREAM")
	sc := valid()
	sc.NATS.URL = "tls://nats.internal:4222"
	if _, err := Load(sc); err != nil {
		t.Fatalf("tls:// is valid: %v", err)
	}
}

func TestFieldKeyRules(t *testing.T) {
	fails(t, func(c *shared.Config) { c.Crypto.FieldKey = []byte("short") }, "FIELD_ENCRYPTION_KEY")
	fails(t, func(c *shared.Config) { c.Env = "production"; c.Crypto.FieldKey = nil }, "required in production")

	sc := valid() // development without a key is allowed; bank accounts then cannot be saved
	sc.Crypto.FieldKey = nil
	c, err := Load(sc)
	if err != nil {
		t.Fatal(err)
	}
	if c.EncryptsBankAccounts {
		t.Fatal("no key must mean no bank-account encryption")
	}
}

func TestServiceSettingsAreValidated(t *testing.T) {
	fails(t, func(c *shared.Config) { c.Postgres.URL = "" }, "DATABASE_URL")
	fails(t, func(c *shared.Config) { c.Redis.Addr = "" }, "REDIS_ADDR")
	fails(t, func(c *shared.Config) { c.Auth.JWTSecret = []byte("short") }, "JWT_SECRET")
	fails(t, func(c *shared.Config) { c.Auth.JWTIssuer = "" }, "issuer")
	fails(t, func(c *shared.Config) { c.Auth.AccessTTL = 0 }, "TTL")
}

func TestLoadReportsEveryProblem(t *testing.T) {
	sc := valid()
	sc.Postgres.URL, sc.Redis.Addr, sc.NATS = "", "", shared.NATS{}
	sc.Auth = shared.Auth{}
	sc.Crypto.FieldKey = []byte("x")
	sc.MinIO = shared.MinIO{}
	_, err := Load(sc)
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{"DATABASE_URL", "REDIS_ADDR", "JWT_SECRET", "issuer", "TTL", "NATS_URL", "NATS_STREAM", "FIELD_ENCRYPTION_KEY", "MINIO_ENDPOINT", "MINIO_ACCESS_KEY", "MINIO_SECRET_KEY", "MINIO_BUCKET", "MINIO_PRESIGN_TTL"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in %v", want, err)
		}
	}
}

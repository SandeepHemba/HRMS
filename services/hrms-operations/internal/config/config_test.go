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
		NATS:     shared.NATS{URL: "nats://localhost:4222", StreamName: "HRMS"},
		Auth:     shared.Auth{JWTSecret: []byte(strings.Repeat("j", 40)), JWTIssuer: "hrms", AccessTTL: 15 * time.Minute},
		MinIO: shared.MinIO{Endpoint: "minio:9000", AccessKey: "key", SecretKey: "secret", Bucket: "hrms", PresignTTL: 10 * time.Minute,
			PublicEndpoint: "localhost:9000"},
	}
}

func TestLoadAcceptsValid(t *testing.T) {
	c, err := Load(valid())
	if err != nil {
		t.Fatal(err)
	}
	if c.Storage.Endpoint != "minio:9000" || c.Storage.Bucket != "hrms" || c.Storage.PresignTTL != 10*time.Minute || c.Storage.PublicEndpoint != "localhost:9000" {
		t.Fatalf("storage not derived from shared config: %+v", c.Storage)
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
		"no endpoint":            {func(c *shared.Config) { c.MinIO.Endpoint = "" }, "MINIO_ENDPOINT is required"},
		"endpoint with scheme":   {func(c *shared.Config) { c.MinIO.Endpoint = "http://minio:9000" }, "MINIO_ENDPOINT"},
		"endpoint with path":     {func(c *shared.Config) { c.MinIO.Endpoint = "minio:9000/x" }, "MINIO_ENDPOINT"},
		"public endpoint scheme": {func(c *shared.Config) { c.MinIO.PublicEndpoint = "https://files.example.com" }, "MINIO_PUBLIC_ENDPOINT"},
		"no access key":          {func(c *shared.Config) { c.MinIO.AccessKey = "" }, "MINIO_ACCESS_KEY"},
		"no secret key":          {func(c *shared.Config) { c.MinIO.SecretKey = "" }, "MINIO_SECRET_KEY"},
		"empty bucket":           {func(c *shared.Config) { c.MinIO.Bucket = "" }, "MINIO_BUCKET"},
		"uppercase bucket":       {func(c *shared.Config) { c.MinIO.Bucket = "HRMS" }, "MINIO_BUCKET"},
		"short bucket":           {func(c *shared.Config) { c.MinIO.Bucket = "ab" }, "MINIO_BUCKET"},
		"bucket ends in hyphen":  {func(c *shared.Config) { c.MinIO.Bucket = "hrms-" }, "MINIO_BUCKET"},
		"presign zero":           {func(c *shared.Config) { c.MinIO.PresignTTL = 0 }, "MINIO_PRESIGN_TTL"},
		"presign negative":       {func(c *shared.Config) { c.MinIO.PresignTTL = -time.Minute }, "MINIO_PRESIGN_TTL"},
		"presign over a week":    {func(c *shared.Config) { c.MinIO.PresignTTL = 8 * 24 * time.Hour }, "MINIO_PRESIGN_TTL"},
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

func TestStorageBoundariesAreAccepted(t *testing.T) {
	for name, mutate := range map[string]func(*shared.Config){
		"endpoint without port":  func(c *shared.Config) { c.MinIO.Endpoint = "s3.amazonaws.com" },
		"no public endpoint":     func(c *shared.Config) { c.MinIO.PublicEndpoint = "" },
		"presign exactly a week": func(c *shared.Config) { c.MinIO.PresignTTL = MaxPresignTTL },
		"dotted bucket":          func(c *shared.Config) { c.MinIO.Bucket = "hrms.files-01" },
	} {
		t.Run(name, func(t *testing.T) {
			sc := valid()
			mutate(sc)
			if _, err := Load(sc); err != nil {
				t.Fatalf("should be valid: %v", err)
			}
		})
	}
}

func TestNATSIsOptionalButMustBeWellFormed(t *testing.T) {
	sc := valid()
	sc.NATS = shared.NATS{}
	if _, err := Load(sc); err != nil {
		t.Fatalf("operations publishes no events, so NATS may be unset: %v", err)
	}
	for _, bad := range []string{"localhost:4222", "http://localhost:4222", "nats://"} {
		sc := valid()
		sc.NATS.URL = bad
		if _, err := Load(sc); err == nil || !strings.Contains(err.Error(), "NATS_URL") {
			t.Errorf("%q: want NATS_URL error, got %v", bad, err)
		}
	}
	sc = valid()
	sc.NATS.URL = "tls://nats.internal:4222"
	if _, err := Load(sc); err != nil {
		t.Fatalf("tls:// is a valid NATS scheme: %v", err)
	}
}

func TestServiceSettingsAreValidated(t *testing.T) {
	for name, tc := range map[string]struct {
		mutate func(*shared.Config)
		want   string
	}{
		"no database":   {func(c *shared.Config) { c.Postgres.URL = "" }, "DATABASE_URL"},
		"no redis":      {func(c *shared.Config) { c.Redis.Addr = "" }, "REDIS_ADDR"},
		"short secret":  {func(c *shared.Config) { c.Auth.JWTSecret = []byte("short") }, "JWT_SECRET"},
		"no issuer":     {func(c *shared.Config) { c.Auth.JWTIssuer = "" }, "issuer"},
		"no access ttl": {func(c *shared.Config) { c.Auth.AccessTTL = 0 }, "TTL"},
	} {
		t.Run(name, func(t *testing.T) {
			sc := valid()
			tc.mutate(sc)
			if _, err := Load(sc); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want error mentioning %q, got %v", tc.want, err)
			}
		})
	}
}

func TestLoadReportsEveryProblem(t *testing.T) {
	sc := valid()
	sc.Postgres.URL, sc.Redis.Addr = "", ""
	sc.Auth.JWTSecret, sc.Auth.JWTIssuer, sc.Auth.AccessTTL = []byte("short"), "", 0
	sc.NATS.URL = "bogus"
	sc.MinIO = shared.MinIO{}
	_, err := Load(sc)
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{"DATABASE_URL", "REDIS_ADDR", "JWT_SECRET", "issuer", "TTL", "NATS_URL", "MINIO_ENDPOINT", "MINIO_ACCESS_KEY", "MINIO_SECRET_KEY", "MINIO_BUCKET", "MINIO_PRESIGN_TTL"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in %v", want, err)
		}
	}
}

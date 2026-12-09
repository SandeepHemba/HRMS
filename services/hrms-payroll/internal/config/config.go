// Package config holds hrms-payroll's typed startup configuration: the shared settings plus
// the object-storage (MinIO) settings used for payslip PDFs, statutory exports and annual
// statements, the NATS connection and the field-encryption key, validated once before the
// server starts.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	shared "github.com/SandeepHemba/HRMS/shared/config"
)

// MaxPresignTTL is the longest lifetime S3-compatible stores allow for a signed URL. It also
// bounds how long a generated PDF or export stays downloadable.
const MaxPresignTTL = 7 * 24 * time.Hour

// FieldKeyBytes is the AES-256-GCM key length used to encrypt bank account numbers at rest.
const FieldKeyBytes = 32

var bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)

// Storage is the object-storage configuration used for generated PDFs and exports.
type Storage struct {
	Endpoint       string
	PublicEndpoint string
	Bucket         string
	UseSSL         bool
	PublicUseSSL   bool
	PresignTTL     time.Duration // lifetime of a generated PDF / export download link
}

// Config is everything the payroll service needs at startup.
type Config struct {
	Shared  *shared.Config
	Storage Storage
	// EncryptsBankAccounts reports whether a field key is configured; without one, saving a
	// bank account number is refused rather than stored in clear.
	EncryptsBankAccounts bool
}

// Load wraps the shared configuration with typed settings and validates the result.
func Load(sc *shared.Config) (*Config, error) {
	c := &Config{Shared: sc}
	if sc != nil {
		m := sc.MinIO
		c.Storage = Storage{Endpoint: m.Endpoint, PublicEndpoint: m.PublicEndpoint, Bucket: m.Bucket, UseSSL: m.UseSSL, PublicUseSSL: m.PublicUseSSL, PresignTTL: m.PresignTTL}
		c.EncryptsBankAccounts = len(sc.Crypto.FieldKey) == FieldKeyBytes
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

	// Payroll publishes domain events, so NATS is required.
	if u, err := url.Parse(s.NATS.URL); s.NATS.URL == "" || err != nil || u.Host == "" || (u.Scheme != "nats" && u.Scheme != "tls") {
		add("NATS_URL must be a nats://host:port URL, got %q", s.NATS.URL)
	}
	if s.NATS.StreamName == "" {
		add("NATS_STREAM must not be empty")
	}

	if n := len(s.Crypto.FieldKey); n != 0 && n != FieldKeyBytes {
		add("FIELD_ENCRYPTION_KEY must decode to exactly %d bytes, got %d", FieldKeyBytes, n)
	}
	if s.IsProduction() && len(s.Crypto.FieldKey) == 0 {
		add("FIELD_ENCRYPTION_KEY is required in production so bank account numbers are encrypted at rest")
	}

	st := c.Storage
	hostOnly := func(name, v string) {
		if strings.ContainsAny(v, "/ \t") || strings.Contains(v, "://") {
			add("%s must be host or host:port without a scheme or path, got %q", name, v)
		}
	}
	if st.Endpoint == "" {
		add("MINIO_ENDPOINT is required")
	} else {
		hostOnly("MINIO_ENDPOINT", st.Endpoint)
	}
	if st.PublicEndpoint != "" {
		hostOnly("MINIO_PUBLIC_ENDPOINT", st.PublicEndpoint)
	}
	if s.MinIO.AccessKey == "" {
		add("MINIO_ACCESS_KEY is required")
	}
	if s.MinIO.SecretKey == "" {
		add("MINIO_SECRET_KEY is required")
	}
	if !bucketName.MatchString(st.Bucket) {
		add("MINIO_BUCKET must be a valid bucket name (3-63 lowercase letters, digits, dots or hyphens), got %q", st.Bucket)
	}
	if st.PresignTTL <= 0 || st.PresignTTL > MaxPresignTTL {
		add("MINIO_PRESIGN_TTL must be > 0 and at most %s, got %s", MaxPresignTTL, st.PresignTTL)
	}
	return errors.Join(errs...)
}

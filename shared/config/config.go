// Package config loads and validates runtime configuration from the environment.
// Validation is strict and fails fast: the process must not start with a weak or
// inconsistent configuration.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Env         string // development | staging | production
	LogLevel    string
	HTTP        HTTP
	Postgres    Postgres
	Redis       Redis
	NATS        NATS
	MinIO       MinIO
	Auth        Auth
	Crypto      Crypto
	SMTP        SMTP
	Bootstrap   Bootstrap
	Onboarding  Onboarding
	Attendance  Attendance
	Leave       Leave
	PublicURL   string // used in e-mail links
	PlatformOps string // address that receives "new company awaiting approval" notices (optional)
}

// Attendance configures the worker's 24 h monitor.
type Attendance struct {
	MonitorInterval time.Duration
}

// Leave configures the worker's accrual job.
type Leave struct {
	AccrualInterval time.Duration
}

type HTTP struct {
	Addr              string
	ReadHeaderTimeout time.Duration
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	ShutdownTimeout   time.Duration
	MaxBodyBytes      int64
	// MaxUploadBytes bounds multipart bodies (file plus framing); JSON bodies use MaxBodyBytes.
	MaxUploadBytes    int64
	CORSOrigins       []string
	TrustedProxies    []string
}

type Postgres struct {
	URL             string
	MaxConns        int32
	MinConns        int32
	MaxConnLifetime time.Duration
	MaxConnIdleTime time.Duration
}

type Redis struct {
	Addr     string
	Password string
	DB       int
}

type NATS struct {
	URL        string
	StreamName string
	Subjects   []string
}

type MinIO struct {
	Endpoint   string
	AccessKey  string
	SecretKey  string
	UseSSL     bool
	Bucket     string
	PresignTTL time.Duration
	// PublicEndpoint is the browser-reachable host:port used to sign download URLs
	// (the API reaches MinIO on an internal name). Empty => Endpoint.
	PublicEndpoint string
	PublicUseSSL   bool
}

type Auth struct {
	JWTSecret          []byte
	JWTIssuer          string
	AccessTTL          time.Duration
	RefreshTTL         time.Duration
	MaxFailedAttempts  int
	LockDuration       time.Duration
	LoginRatePerMinute int
	AuthRatePerMinute  int
	TOTPIssuer         string
	// ExposeResetOTP returns the forgot-password code in the API response. Development/test only;
	// validation refuses it in production.
	ExposeResetOTP bool
	// TOTPEnforcedRoles: roles that must enrol TOTP. A session of such a user without TOTP
	// is restricted to the TOTP enrolment endpoints until enrolment completes.
	TOTPEnforcedRoles map[string]bool
}

type Crypto struct {
	// FieldKey is the 32-byte AES-256-GCM key for PII at rest.
	FieldKey []byte
}

type SMTP struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
	StartTLS bool
}

type Bootstrap struct {
	PlatformAdminEmail    string
	PlatformAdminPassword string
	PlatformAdminName     string
}

type Onboarding struct {
	TokenTTL        time.Duration
	MaxCertBytes    int64
	AllowedCertMIME []string
}

// Load reads configuration from the process environment and validates it.
func Load() (*Config, error) {
	return load(os.Getenv)
}

// LoadEdge reads only what the gateway needs (HTTP, CORS, logging). Secrets and
// datastore settings are not required, so the edge never has to be given them.
func LoadEdge() (*Config, error) {
	return loadWith(os.Getenv, true)
}

func load(get func(string) string) (*Config, error) { return loadWith(get, false) }

func loadWith(get func(string) string, edge bool) (*Config, error) {
	var errs []error
	str := func(key, def string) string {
		if v := strings.TrimSpace(get(key)); v != "" {
			return v
		}
		return def
	}
	req := func(key string) string {
		v := strings.TrimSpace(get(key))
		if v == "" && !edge {
			errs = append(errs, fmt.Errorf("%s is required", key))
		}
		return v
	}
	integer := func(key string, def int) int {
		v := strings.TrimSpace(get(key))
		if v == "" {
			return def
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %q is not an integer", key, v))
			return def
		}
		return n
	}
	dur := func(key string, def time.Duration) time.Duration {
		v := strings.TrimSpace(get(key))
		if v == "" {
			return def
		}
		d, err := time.ParseDuration(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %q is not a duration", key, v))
			return def
		}
		return d
	}
	boolean := func(key string, def bool) bool {
		v := strings.TrimSpace(get(key))
		if v == "" {
			return def
		}
		b, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %q is not a boolean", key, v))
			return def
		}
		return b
	}
	list := func(key string, def []string) []string {
		v := strings.TrimSpace(get(key))
		if v == "" {
			return def
		}
		var out []string
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		return out
	}

	c := &Config{
		Env:         str("APP_ENV", "development"),
		LogLevel:    str("LOG_LEVEL", "info"),
		PublicURL:   strings.TrimRight(str("PUBLIC_URL", "http://localhost:8080"), "/"),
		PlatformOps: str("PLATFORM_OPS_EMAIL", ""),
	}

	c.HTTP = HTTP{
		Addr:              str("HTTP_ADDR", ":8080"),
		ReadHeaderTimeout: dur("HTTP_READ_HEADER_TIMEOUT", 5*time.Second),
		ReadTimeout:       dur("HTTP_READ_TIMEOUT", 30*time.Second),
		WriteTimeout:      dur("HTTP_WRITE_TIMEOUT", 60*time.Second),
		IdleTimeout:       dur("HTTP_IDLE_TIMEOUT", 120*time.Second),
		ShutdownTimeout:   dur("HTTP_SHUTDOWN_TIMEOUT", 20*time.Second),
		MaxBodyBytes:      int64(integer("HTTP_MAX_BODY_BYTES", 1<<20)),
		MaxUploadBytes:    int64(integer("HTTP_MAX_UPLOAD_BYTES", 5<<20+512<<10)),
		CORSOrigins:       list("CORS_ALLOWED_ORIGINS", nil),
		TrustedProxies:    list("TRUSTED_PROXIES", nil),
	}

	c.Postgres = Postgres{
		URL:             req("DATABASE_URL"),
		MaxConns:        int32(integer("DB_MAX_CONNS", 20)),
		MinConns:        int32(integer("DB_MIN_CONNS", 2)),
		MaxConnLifetime: dur("DB_MAX_CONN_LIFETIME", time.Hour),
		MaxConnIdleTime: dur("DB_MAX_CONN_IDLE_TIME", 15*time.Minute),
	}

	c.Redis = Redis{
		Addr:     req("REDIS_ADDR"),
		Password: get("REDIS_PASSWORD"),
		DB:       integer("REDIS_DB", 0),
	}

	c.NATS = NATS{
		URL:        req("NATS_URL"),
		StreamName: str("NATS_STREAM", "HRMS"),
		Subjects:   list("NATS_SUBJECTS", []string{"hrms.>"}),
	}

	c.MinIO = MinIO{
		Endpoint:       req("MINIO_ENDPOINT"),
		AccessKey:      req("MINIO_ACCESS_KEY"),
		SecretKey:      req("MINIO_SECRET_KEY"),
		UseSSL:         boolean("MINIO_USE_SSL", false),
		Bucket:         str("MINIO_BUCKET", "hrms"),
		PresignTTL:     dur("MINIO_PRESIGN_TTL", 10*time.Minute),
		PublicEndpoint: str("MINIO_PUBLIC_ENDPOINT", ""),
		PublicUseSSL:   boolean("MINIO_PUBLIC_USE_SSL", false),
	}

	c.Attendance = Attendance{MonitorInterval: dur("ATTENDANCE_MONITOR_INTERVAL", 30*time.Second)}

	c.Leave = Leave{AccrualInterval: dur("LEAVE_ACCRUAL_INTERVAL", time.Hour)}

	enforced := map[string]bool{}
	for _, r := range list("TOTP_ENFORCED_ROLES", []string{"PLATFORM_ADMIN", "COMPANY_ADMIN"}) {
		enforced[strings.ToUpper(r)] = true
	}
	c.Auth = Auth{
		JWTSecret:          []byte(req("JWT_SECRET")),
		JWTIssuer:          str("JWT_ISSUER", "hrms"),
		AccessTTL:          dur("ACCESS_TOKEN_TTL", 15*time.Minute),
		RefreshTTL:         dur("REFRESH_TOKEN_TTL", 14*24*time.Hour),
		MaxFailedAttempts:  integer("LOGIN_MAX_FAILED_ATTEMPTS", 5),
		LockDuration:       dur("LOGIN_LOCK_DURATION", 15*time.Minute),
		LoginRatePerMinute: integer("LOGIN_RATE_PER_MINUTE", 10),
		AuthRatePerMinute:  integer("AUTH_RATE_PER_MINUTE", 30),
		TOTPIssuer:         str("TOTP_ISSUER", "HRMS"),
		ExposeResetOTP:     boolean("AUTH_EXPOSE_RESET_OTP", false),
		TOTPEnforcedRoles:  enforced,
	}

	if k := strings.TrimSpace(get("FIELD_ENCRYPTION_KEY")); k == "" {
		if !edge {
			errs = append(errs, errors.New("FIELD_ENCRYPTION_KEY is required (base64, 32 bytes)"))
		}
	} else if key, err := base64.StdEncoding.DecodeString(k); err != nil {
		errs = append(errs, fmt.Errorf("FIELD_ENCRYPTION_KEY: invalid base64: %w", err))
	} else {
		c.Crypto.FieldKey = key
	}

	c.SMTP = SMTP{
		Host:     str("SMTP_HOST", ""),
		Port:     integer("SMTP_PORT", 587),
		Username: str("SMTP_USERNAME", ""),
		Password: get("SMTP_PASSWORD"),
		From:     str("SMTP_FROM", "HRMS <no-reply@localhost>"),
		StartTLS: boolean("SMTP_STARTTLS", true),
	}

	c.Bootstrap = Bootstrap{
		PlatformAdminEmail:    str("BOOTSTRAP_PLATFORM_ADMIN_EMAIL", ""),
		PlatformAdminPassword: get("BOOTSTRAP_PLATFORM_ADMIN_PASSWORD"),
		PlatformAdminName:     str("BOOTSTRAP_PLATFORM_ADMIN_NAME", "Platform Administrator"),
	}

	c.Onboarding = Onboarding{
		TokenTTL:        dur("ONBOARDING_TOKEN_TTL", 24*time.Hour),
		MaxCertBytes:    int64(integer("GST_CERT_MAX_BYTES", 5<<20)),
		AllowedCertMIME: []string{"application/pdf", "image/jpeg", "image/png"},
	}

	c.validate(&errs)
	if len(errs) > 0 {
		return nil, fmt.Errorf("invalid configuration: %w", errors.Join(errs...))
	}
	return c, nil
}

func (c *Config) validate(errs *[]error) {
	add := func(format string, a ...any) { *errs = append(*errs, fmt.Errorf(format, a...)) }

	switch c.Env {
	case "development", "staging", "production":
	default:
		add("APP_ENV must be development|staging|production, got %q", c.Env)
	}
	if len(c.Auth.JWTSecret) > 0 && len(c.Auth.JWTSecret) < 32 {
		add("JWT_SECRET must be at least 32 bytes")
	}
	if c.Crypto.FieldKey != nil && len(c.Crypto.FieldKey) != 32 {
		add("FIELD_ENCRYPTION_KEY must decode to exactly 32 bytes, got %d", len(c.Crypto.FieldKey))
	}
	if c.Auth.AccessTTL <= 0 || c.Auth.AccessTTL > time.Hour {
		add("ACCESS_TOKEN_TTL must be in (0, 1h]")
	}
	if c.Auth.RefreshTTL <= c.Auth.AccessTTL {
		add("REFRESH_TOKEN_TTL must exceed ACCESS_TOKEN_TTL")
	}
	if c.Env == "production" && c.Auth.ExposeResetOTP {
		add("AUTH_EXPOSE_RESET_OTP must not be enabled in production")
	}
	if c.Auth.MaxFailedAttempts < 3 {
		add("LOGIN_MAX_FAILED_ATTEMPTS must be >= 3")
	}
	if c.Postgres.URL != "" {
		if u, err := url.Parse(c.Postgres.URL); err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
			add("DATABASE_URL must be a postgres:// URL")
		}
	}
	if c.Postgres.MinConns > c.Postgres.MaxConns || c.Postgres.MaxConns < 1 {
		add("DB_MIN_CONNS must be <= DB_MAX_CONNS and DB_MAX_CONNS >= 1")
	}
	if c.HTTP.MaxBodyBytes < 1<<10 {
		add("HTTP_MAX_BODY_BYTES too small")
	}
	if c.Onboarding.MaxCertBytes > c.HTTP.MaxUploadBytes {
		add("GST_CERT_MAX_BYTES must not exceed HTTP_MAX_UPLOAD_BYTES")
	}
	if (c.Bootstrap.PlatformAdminEmail == "") != (c.Bootstrap.PlatformAdminPassword == "") {
		add("BOOTSTRAP_PLATFORM_ADMIN_EMAIL and BOOTSTRAP_PLATFORM_ADMIN_PASSWORD must be set together")
	}
	if c.Bootstrap.PlatformAdminPassword != "" && len(c.Bootstrap.PlatformAdminPassword) < 12 {
		add("BOOTSTRAP_PLATFORM_ADMIN_PASSWORD must be at least 12 characters")
	}
	if c.IsProduction() {
		if len(c.HTTP.CORSOrigins) == 0 {
			add("CORS_ALLOWED_ORIGINS must be set in production")
		}
		for _, o := range c.HTTP.CORSOrigins {
			if o == "*" {
				add("CORS_ALLOWED_ORIGINS must not contain * in production")
			}
		}
		if c.MinIO.AccessKey == "minioadmin" || c.MinIO.SecretKey == "minioadmin" {
			add("default MinIO credentials are not allowed in production")
		}
		if c.SMTP.Host == "" {
			add("SMTP_HOST must be set in production")
		}
	}
}

func (c *Config) IsProduction() bool { return c.Env == "production" }

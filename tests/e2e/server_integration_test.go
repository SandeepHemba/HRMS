//go:build integration

package e2e

import (
	"bytes"
	"context"
	"fmt"
	"encoding/json"
	gatewaypkg "github.com/SandeepHemba/HRMS/services/hrms-gateway/gateway"
	identityapp "github.com/SandeepHemba/HRMS/services/hrms-identity/app"
	opsapp "github.com/SandeepHemba/HRMS/services/hrms-operations/app"
	payrollapp "github.com/SandeepHemba/HRMS/services/hrms-payroll/app"
	timeapp "github.com/SandeepHemba/HRMS/services/hrms-time/app"
	workforceapp "github.com/SandeepHemba/HRMS/services/hrms-workforce/app"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/config"
	"github.com/SandeepHemba/HRMS/shared/platform/crypto"
	"github.com/SandeepHemba/HRMS/shared/platform/redis"
	"github.com/SandeepHemba/HRMS/shared/testutil"
)

type fakeStore struct{}

// stored keeps the latest bytes written under each key, so a test can open the PDFs the services store.
var stored sync.Map

func (fakeStore) Put(_ context.Context, key string, r io.Reader, _ int64, _ string) error {
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	stored.Store(key, b)
	return nil
}
func (fakeStore) Remove(context.Context, string) error { return nil }
func (fakeStore) Get(_ context.Context, key string) (io.ReadCloser, error) {
	v, ok := stored.Load(key)
	if !ok {
		return nil, fmt.Errorf("no object %s", key)
	}
	return io.NopCloser(bytes.NewReader(v.([]byte))), nil
}
func (fakeStore) PresignGet(context.Context, string, string) (string, time.Time, error) {
	return "https://minio.test/x", time.Now().Add(time.Minute), nil
}

type api struct {
	t   *testing.T
	h   http.Handler
	env *testutil.Env
	rc  *redis.Client
	clk *clock
	log *slog.Logger
	tm  *timeapp.App
}

// clock is a settable time source for the attendance service.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time  { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) set(t time.Time) { c.mu.Lock(); c.t = t; c.mu.Unlock() }

func newAPI(t *testing.T) *api { return newAPIOpts(t, nil) }

// newAPIOpts builds the full router over an embedded Postgres; tweak edits the config
// (and may return nothing) before the services are created.
func newAPIOpts(t *testing.T, tweak func(*config.Config)) *api {
	env := testutil.Start(t)
	mr := miniredis.RunT(t)
	rc, _ := redis.New(context.Background(), config.Redis{Addr: mr.Addr()})
	cfg := &config.Config{Env: "development", Crypto: config.Crypto{FieldKey: make([]byte, 32)},
		HTTP: config.HTTP{MaxBodyBytes: 1 << 20, CORSOrigins: []string{"https://hr.example.com"}},
		Auth: config.Auth{JWTSecret: []byte("0123456789abcdef0123456789abcdef"), JWTIssuer: "hrms", AccessTTL: 15 * time.Minute, RefreshTTL: time.Hour,
			MaxFailedAttempts: 5, LockDuration: time.Minute, LoginRatePerMinute: 8, AuthRatePerMinute: 100,
			TOTPEnforcedRoles: map[string]bool{"COMPANY_ADMIN": true}},
		Onboarding: config.Onboarding{TokenTTL: time.Hour, MaxCertBytes: 1 << 19, AllowedCertMIME: []string{"application/pdf"}}}
	if tweak != nil {
		tweak(cfg)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg.HTTP.TrustedProxies = []string{"127.0.0.1"} // services trust the in-process gateway
	clk := &clock{t: time.Now()}
	ctx := context.Background()
	id, err := identityapp.New(ctx, identityapp.Deps{Cfg: cfg, Log: log, PG: env.App, Redis: rc, Store: fakeStore{}})
	if err != nil {
		t.Fatal(err)
	}
	wf, err := workforceapp.New(workforceapp.Deps{Cfg: cfg, Log: log, PG: env.App, Redis: rc})
	if err != nil {
		t.Fatal(err)
	}
	tm, err := timeapp.New(timeapp.Deps{Cfg: cfg, Log: log, PG: env.App, Redis: rc, Now: clk.now})
	if err != nil {
		t.Fatal(err)
	}
	pr, err := payrollapp.New(payrollapp.Deps{Cfg: cfg, Log: log, PG: env.App, Redis: rc, Store: fakeStore{}, Now: clk.now})
	if err != nil {
		t.Fatal(err)
	}
	ops, err := opsapp.New(opsapp.Deps{Cfg: cfg, Log: log, PG: env.App, Redis: rc, Store: fakeStore{}, Now: clk.now})
	if err != nil {
		t.Fatal(err)
	}
	up := func(h http.Handler) string {
		s := httptest.NewServer(h)
		t.Cleanup(s.Close)
		return s.URL
	}
	h, err := gatewaypkg.New(cfg, log, gatewaypkg.DefaultRoutes(up(id.Handler), up(wf), up(tm.Handler), up(pr.Handler), up(ops.Handler)))
	if err != nil {
		t.Fatal(err)
	}
	return &api{t: t, h: h, env: env, rc: rc, clk: clk, log: log, tm: tm}
}

func (a *api) do(method, path, bearer string, body any) (int, map[string]any) {
	var rd io.Reader
	ct := ""
	switch b := body.(type) {
	case nil:
	case *bytes.Buffer:
		rd = b
	default:
		j, _ := json.Marshal(b)
		rd, ct = bytes.NewReader(j), "application/json"
	}
	req := httptest.NewRequest(method, path, rd)
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	req.RemoteAddr = "203.0.113.9:4444"
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, req)
	out := map[string]any{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	out["_headers"] = w.Header()
	return w.Code, out
}

func (a *api) seed(role, email string, companyActive bool) (co uuid.UUID, pw string) {
	pw = "Correct-Horse-9"
	hash, _ := crypto.HashPassword(pw, crypto.PasswordParams{Memory: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLen: 16, KeyLen: 32})
	ctx := context.Background()
	if role == "PLATFORM_ADMIN" {
		_, err := a.env.Owner.Exec(ctx, `INSERT INTO users (role, full_name, email, password_hash) VALUES ('PLATFORM_ADMIN','P',$1,$2)`, email, hash)
		if err != nil {
			a.t.Fatal(err)
		}
		return uuid.Nil, pw
	}
	co = uuid.New()
	st := "ACTIVE"
	_, err := a.env.Owner.Exec(ctx, `INSERT INTO companies (id, code, legal_name, trade_name, gstin, pan, gst_state_code, registered_address, contact_email, contact_mobile, status)
		VALUES ($1,'ACME001','Acme','Acme','07AAGFF2194N1Z1','AAGFF2194N','07','1 Main Road, Delhi','a@acme.co','+919876543210',$2)`, co, st)
	if err != nil {
		a.t.Fatal(err)
	}
	if _, err := a.env.Owner.Exec(ctx, `INSERT INTO users (company_id, role, full_name, email, password_hash) VALUES ($1,$2,'U',$3,$4)`, co, role, email, hash); err != nil {
		a.t.Fatal(err)
	}
	return co, pw
}

func (a *api) login(body map[string]any) string {
	code, out := a.do("POST", "/api/v1/auth/login", "", body)
	if code != 200 {
		a.t.Fatalf("login %v -> %d %v", body, code, out)
	}
	return out["access_token"].(string)
}

func TestHTTPSecurityMatrix(t *testing.T) {
	a := newAPI(t)
	a.seed("PLATFORM_ADMIN", "plat@hrms.io", true)
	_, pw := a.seed("EMPLOYEE", "emp@acme.co", true)
	if _, err := a.env.Owner.Exec(context.Background(), `INSERT INTO users (company_id, role, full_name, email, password_hash)
		SELECT company_id, 'COMPANY_ADMIN', 'Adm', 'adm@acme.co', password_hash FROM users WHERE email='emp@acme.co'`); err != nil {
		t.Fatal(err)
	}
	// (the platform admin's password hash is the same fixture hash)
	plat := a.login(map[string]any{"identifier": "plat@hrms.io", "password": pw})
	emp := a.login(map[string]any{"company_code": "ACME001", "identifier": "emp@acme.co", "password": pw})
	adm := a.login(map[string]any{"company_code": "ACME001", "identifier": "adm@acme.co", "password": pw})

	t.Run("unauthenticated and malformed tokens are rejected", func(t *testing.T) {
		for name, tok := range map[string]string{"none": "", "garbage": "abc.def.ghi", "tampered": plat + "x"} {
			if code, _ := a.do("GET", "/api/v1/platform/companies", tok, nil); code != 401 {
				t.Errorf("%s -> %d", name, code)
			}
		}
	})
	t.Run("RBAC: tier gates platform endpoints", func(t *testing.T) {
		if code, _ := a.do("GET", "/api/v1/platform/companies", emp, nil); code != 403 {
			t.Errorf("employee -> %d", code)
		}
		if code, _ := a.do("GET", "/api/v1/platform/companies?status=ACTIVE", plat, nil); code != 200 {
			t.Errorf("platform admin -> %d", code)
		}
		if code, _ := a.do("POST", "/api/v1/platform/companies/"+uuid.NewString()+"/approve", emp, nil); code != 403 {
			t.Errorf("employee approve -> %d", code)
		}
		if code, _ := a.do("GET", "/api/v1/platform/companies/not-a-uuid", plat, nil); code != 400 {
			t.Errorf("bad id -> %d", code)
		}
	})
	t.Run("TOTP-setup-restricted token only reaches enrolment", func(t *testing.T) {
		if code, out := a.do("GET", "/api/v1/auth/me", adm, nil); code != 403 || out["error"].(map[string]any)["code"] != "TOTP_SETUP_REQUIRED" {
			t.Errorf("restricted /me -> %d %v", code, out)
		}
		if code, _ := a.do("POST", "/api/v1/auth/totp/setup", adm, nil); code != 200 {
			t.Errorf("restricted totp setup -> %d", code)
		}
		if code, _ := a.do("GET", "/api/v1/auth/me", emp, nil); code != 200 {
			t.Errorf("employee /me -> %d", code)
		}
	})
	t.Run("logout revokes the access token at once", func(t *testing.T) {
		tok := a.login(map[string]any{"company_code": "ACME001", "identifier": "emp@acme.co", "password": pw})
		if code, _ := a.do("GET", "/api/v1/auth/me", tok, nil); code != 200 {
			t.Fatal("precondition")
		}
		if code, _ := a.do("POST", "/api/v1/auth/logout", tok, nil); code != 204 {
			t.Fatalf("logout %d", code)
		}
		if code, _ := a.do("GET", "/api/v1/auth/me", tok, nil); code != 401 {
			t.Fatalf("revoked token still valid: %d", code)
		}
	})
	t.Run("security headers, request id, error envelope", func(t *testing.T) {
		code, out := a.do("GET", "/api/v1/auth/me", "", nil)
		h := out["_headers"].(http.Header)
		if code != 401 || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Frame-Options") != "DENY" || h.Get("Cache-Control") != "no-store" {
			t.Errorf("headers: %v", h)
		}
		e := out["error"].(map[string]any)
		if e["code"] != "UNAUTHORIZED" || e["request_id"] == "" || e["request_id"] != h.Get("X-Request-ID") {
			t.Errorf("envelope: %v", out)
		}
	})
	t.Run("validation errors never leak internals", func(t *testing.T) {
		code, out := a.do("POST", "/api/v1/auth/login", "", map[string]any{"identifier": "", "password": ""})
		if code != 422 || out["error"].(map[string]any)["code"] != "VALIDATION_FAILED" {
			t.Errorf("%d %v", code, out)
		}
		if code, _ := a.do("POST", "/api/v1/auth/login", "", bytes.NewBufferString("{not json")); code != 400 && code != 422 {
			t.Errorf("bad json -> %d", code)
		}
	})
	t.Run("CORS allow-list", func(t *testing.T) {
		for origin, want := range map[string]string{"https://hr.example.com": "https://hr.example.com", "https://evil.example": ""} {
			req := httptest.NewRequest("GET", "/healthz", nil)
			req.Header.Set("Origin", origin)
			w := httptest.NewRecorder()
			a.h.ServeHTTP(w, req)
			if got := w.Header().Get("Access-Control-Allow-Origin"); got != want {
				t.Errorf("origin %s -> %q", origin, got)
			}
		}
		req := httptest.NewRequest("OPTIONS", "/api/v1/auth/login", nil)
		req.Header.Set("Origin", "https://evil.example")
		w := httptest.NewRecorder()
		a.h.ServeHTTP(w, req)
		if w.Code != 403 {
			t.Errorf("preflight from unknown origin -> %d", w.Code)
		}
	})
	t.Run("body limit", func(t *testing.T) {
		big := bytes.NewBufferString(`{"identifier":"` + strings.Repeat("a", 2<<20) + `"}`)
		if code, _ := a.do("POST", "/api/v1/auth/refresh", "", big); code != 413 {
			t.Errorf("oversize body -> %d", code)
		}
	})
	t.Run("multipart onboarding over HTTP", func(t *testing.T) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		for k, v := range map[string]string{"legal_name": "Zed Corp Pvt Ltd", "trade_name": "Zed Corp", "gstin": "27AAPFU0939F1ZV",
			"registered_address": "5 FC Road, Pune", "contact_email": "hr@zed.co", "contact_mobile": "9876500000"} {
			_ = w.WriteField(k, v)
		}
		fw, _ := w.CreateFormFile("gst_certificate", "gst.pdf")
		_, _ = fw.Write(append([]byte("%PDF-1.4\n"), bytes.Repeat([]byte("z"), 100)...))
		_ = w.Close()
		req := httptest.NewRequest("POST", "/api/v1/onboarding/company", &buf)
		req.Header.Set("Content-Type", w.FormDataContentType())
		rec := httptest.NewRecorder()
		a.h.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if rec.Code != 201 || out["onboarding_token"] == "" || out["gst"].(map[string]any)["state_name"] != "Maharashtra" {
			t.Fatalf("step1: %d %s", rec.Code, rec.Body.String())
		}
		code, out2 := a.do("POST", "/api/v1/onboarding/admin", "", map[string]any{"onboarding_token": out["onboarding_token"], "full_name": "Zed Admin",
			"email": "zed@zed.co", "mobile": "9876500001", "password": "Correct-Horse-9"})
		if code != 201 || out2["status"] != "PENDING_APPROVAL" {
			t.Fatalf("step2: %d %v", code, out2)
		}
		// pending company cannot sign in yet
		if code, _ := a.do("POST", "/api/v1/auth/login", "", map[string]any{"company_code": out["company_code"], "identifier": "zed@zed.co", "password": "Correct-Horse-9"}); code != 403 {
			t.Errorf("pending company login -> %d", code)
		}
	})
	t.Run("login is rate limited per IP", func(t *testing.T) {
		var last int
		for i := 0; i < 6; i++ {
			last, _ = a.do("POST", "/api/v1/auth/login", "", map[string]any{"company_code": "ACME001", "identifier": "nobody@acme.co", "password": "x-wrong-password"})
		}
		if last != 429 {
			t.Errorf("expected 429 after the budget, got %d", last)
		}
	})
}

package httptransport

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SandeepHemba/HRMS/shared/config"
)

func upstream(t *testing.T, name string) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, name+" "+r.URL.Path+" rid="+r.Header.Get("X-Request-ID"))
	}))
	t.Cleanup(s.Close)
	return s
}

func TestRoutesProxyToOwningServiceLongestPrefixFirst(t *testing.T) {
	id, wf, tm, pay, ops := upstream(t, "identity"), upstream(t, "workforce"), upstream(t, "time"), upstream(t, "payroll"), upstream(t, "operations")
	h, err := New(&config.Config{Env: "development"}, slog.New(slog.NewTextHandler(io.Discard, nil)),
		DefaultRoutes(id.URL, wf.URL, tm.URL, pay.URL, ops.URL))
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"/api/v1/auth/login":         "identity",
		"/api/v1/admin/users":        "identity",
		"/api/v1/employees/123":      "workforce",
		"/api/v1/attendance/today":   "time",
		"/api/v1/admin/payroll/runs": "payroll",
		"/api/v1/admin/fnf":          "payroll",
		"/api/v1/inventory/items":    "operations",
		"/api/v1/people/tickets":     "operations",
		"/api/v1/search":             "payroll",
	}
	for path, want := range cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if !strings.HasPrefix(rec.Body.String(), want+" "+path) || !strings.Contains(rec.Body.String(), "rid=") || strings.HasSuffix(rec.Body.String(), "rid=") {
			t.Errorf("%s -> %q, want service %s with a request id", path, rec.Body.String(), want)
		}
	}
	// a prefix match must be on a path boundary
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/authx", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("/api/v1/authx must not match /api/v1/auth, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/nope", nil))
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "route not found") {
		t.Errorf("unknown path: %d %s", rec.Code, rec.Body.String())
	}
}

func TestUnreachableUpstreamIsJSON502(t *testing.T) {
	dead := httptest.NewServer(http.NotFoundHandler())
	url := dead.URL
	dead.Close()
	h, err := New(&config.Config{Env: "development"}, slog.New(slog.NewTextHandler(io.Discard, nil)), Routes{"/api/v1/auth": url})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/login", nil))
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "UPSTREAM_UNAVAILABLE") {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
}

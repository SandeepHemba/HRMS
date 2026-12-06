// Package gateway is the single public entry point. It applies the edge concerns
// (request id, secure headers, CORS, body limit, access log) and reverse-proxies
// /api/v1/<area> to the service that owns that area. Services still verify the JWT
// themselves, so a request that bypasses the gateway gains nothing.
package gateway

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/SandeepHemba/HRMS/shared/config"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/server"
)

// Routes maps a path prefix (e.g. "/api/v1/auth") to an upstream base URL.
type Routes map[string]string

// DefaultRoutes is the area-to-service map. Upstream hosts are the compose service names.
func DefaultRoutes(identity, workforce, timeSvc string, extra ...string) Routes {
	r := Routes{
		"/api/v1/auth": identity, "/api/v1/admin/users": identity, "/api/v1/admin/roles": identity, "/api/v1/admin/audit-logs": identity, "/api/v1/onboarding": identity, "/api/v1/platform": identity,
		"/api/v1/org": workforce, "/api/v1/employees": workforce,
		"/api/v1/attendance": timeSvc, "/api/v1/leave": timeSvc,
	}
	// extra: payroll URL, then operations URL.
	if len(extra) > 0 && extra[0] != "" {
		r["/api/v1/admin/payroll"], r["/api/v1/payroll"] = extra[0], extra[0]
		r["/api/v1/admin/finance"], r["/api/v1/finance"] = extra[0], extra[0]
		r["/api/v1/admin/fnf"] = extra[0]                                // loans, advances, expenses and full-and-final settlement live in payroll
		r["/api/v1/dashboard"], r["/api/v1/search"] = extra[0], extra[0] // live KPIs and global search read across services from payroll
	}
	if len(extra) > 1 && extra[1] != "" {
		r["/api/v1/admin/inventory"], r["/api/v1/inventory"] = extra[1], extra[1]
		r["/api/v1/admin/people"], r["/api/v1/people"] = extra[1], extra[1] // performance, insurance, announcements, tickets, documents
	}
	return r
}

type route struct {
	prefix string
	proxy  *httputil.ReverseProxy
}

func New(cfg *config.Config, log *slog.Logger, routes Routes) (http.Handler, error) {
	var rs []route
	probes := map[string]func(context.Context) bool{}
	seen := map[string]bool{}
	for prefix, upstream := range routes {
		u, err := url.Parse(upstream)
		if err != nil {
			return nil, err
		}
		p := httputil.NewSingleHostReverseProxy(u)
		p.FlushInterval = -1
		p.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
			log.Error("upstream error", "upstream", u.Host, "path", r.URL.Path, "error", err)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":{"code":"UPSTREAM_UNAVAILABLE","message":"service temporarily unavailable"}}`))
		}
		rs = append(rs, route{prefix: prefix, proxy: p})
		if !seen[u.Host] {
			seen[u.Host] = true
			probes[u.Host] = func(ctx context.Context) bool { return reachable(ctx, upstream+"/healthz") }
		}
	}
	// longest prefix first
	sort.Slice(rs, func(i, j int) bool { return len(rs[i].prefix) > len(rs[j].prefix) })

	r, err := server.NewEngine(server.Deps{Cfg: cfg, Log: log, Edge: true, Probes: probes})
	if err != nil {
		return nil, err
	}
	forward := func(c *gin.Context) {
		path := c.Request.URL.Path
		for _, rt := range rs {
			if path == rt.prefix || strings.HasPrefix(path, rt.prefix+"/") {
				c.Request.Header.Set("X-Request-ID", httpx.RequestID(c))
				rt.proxy.ServeHTTP(plainWriter{c.Writer}, c.Request)
				return
			}
		}
		httpx.Fail(c, httpx.NotFound("route not found"))
	}
	r.NoRoute(forward)
	return r, nil
}

func reachable(ctx context.Context, u string) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// plainWriter hides gin's CloseNotify (deprecated; panics over some wrapped writers)
// while keeping Flush/Hijack reachable through http.ResponseController.
type plainWriter struct{ http.ResponseWriter }

func (w plainWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

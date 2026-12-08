// Package httptransport is the gateway's HTTP layer: the edge middleware (request id, secure
// headers, CORS, body limit, access log) and the prefix router that reverse-proxies
// /api/v1/<area> to the service that owns that area. Services still verify the JWT
// themselves, so a request that bypasses the gateway gains nothing.
package httptransport

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/SandeepHemba/HRMS/shared/config"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/server"
)

type route struct {
	prefix string
	proxy  *httputil.ReverseProxy
}

// New builds the gateway handler for the given route table.
func New(cfg *config.Config, log *slog.Logger, routes Routes) (http.Handler, error) {
	var rs []route
	probes := map[string]func(context.Context) bool{}
	seen := map[string]bool{}
	for prefix, upstream := range routes {
		u, err := url.Parse(upstream)
		if err != nil {
			return nil, err
		}
		rs = append(rs, route{prefix: prefix, proxy: newProxy(u, log)})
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

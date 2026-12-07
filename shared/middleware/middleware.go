// Package middleware contains the Gin middleware chain: request id, structured
// access log, panic recovery, security headers, CORS, body limit, rate limiting.
package middleware

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/audit"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/platform/redis"
)

// RequestID accepts a well-formed inbound X-Request-ID or generates one.
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader("X-Request-ID")
		if _, err := uuid.Parse(id); err != nil {
			id = uuid.NewString()
		}
		httpx.SetRequestID(c, id)
		c.Header("X-Request-ID", id)
		c.Next()
	}
}

// Meta stores audit request metadata (ip, UA, request id) in the request context.
// Auth fills actor id/role in later.
func Meta() gin.HandlerFunc {
	return func(c *gin.Context) {
		m := audit.Meta{
			ActorRole: "ANONYMOUS",
			IP:        httpx.ClientIP(c),
			UserAgent: truncate(c.Request.UserAgent(), 400),
			RequestID: httpx.RequestID(c),
		}
		c.Request = c.Request.WithContext(audit.WithMeta(c.Request.Context(), m))
		c.Next()
	}
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// AccessLog logs one structured line per request (no bodies, no query strings).
func AccessLog(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		lvl := slog.LevelInfo
		if c.Writer.Status() >= 500 {
			lvl = slog.LevelError
		} else if c.Writer.Status() >= 400 {
			lvl = slog.LevelWarn
		}
		log.LogAttrs(c.Request.Context(), lvl, "http",
			slog.String("request_id", httpx.RequestID(c)),
			slog.String("method", c.Request.Method),
			slog.String("route", c.FullPath()),
			slog.Int("status", c.Writer.Status()),
			slog.Int("bytes", c.Writer.Size()),
			slog.Duration("latency", time.Since(start)),
			slog.String("ip", c.ClientIP()),
		)
	}
}

// Recovery converts panics into a 500 envelope; the stack goes to the log only.
func Recovery(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if rec := recover(); rec != nil {
				log.ErrorContext(c.Request.Context(), "panic recovered",
					"request_id", httpx.RequestID(c), "panic", fmt.Sprint(rec), "stack", string(debug.Stack()))
				httpx.Fail(c, httpx.Internal(fmt.Errorf("panic: %v", rec)))
			}
		}()
		c.Next()
	}
}

// SecureHeaders sets conservative API response headers.
func SecureHeaders(production bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Resource-Policy", "same-site")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		h.Set("Permissions-Policy", "geolocation=(), camera=(), microphone=()")
		h.Set("Cache-Control", "no-store")
		if production {
			h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
		}
		c.Next()
	}
}

// CORS enforces an explicit origin allow-list (no wildcard, credentials allowed).
func CORS(origins []string) gin.HandlerFunc {
	allowed := make(map[string]bool, len(origins))
	for _, o := range origins {
		allowed[strings.TrimRight(o, "/")] = true
	}
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin == "" {
			c.Next()
			return
		}
		if !allowed[origin] {
			if c.Request.Method == http.MethodOptions {
				c.AbortWithStatus(http.StatusForbidden)
				return
			}
			c.Next() // browsers will block the response; same-origin & non-browser callers unaffected
			return
		}
		h := c.Writer.Header()
		h.Set("Access-Control-Allow-Origin", origin)
		h.Set("Access-Control-Allow-Credentials", "true")
		h.Add("Vary", "Origin")
		if c.Request.Method == http.MethodOptions {
			h.Set("Access-Control-Allow-Methods", "GET,POST,PUT,PATCH,DELETE,OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Authorization,Content-Type,Idempotency-Key,X-Request-ID")
			h.Set("Access-Control-Max-Age", "600")
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		h.Set("Access-Control-Expose-Headers", "X-Request-ID,Retry-After")
		c.Next()
	}
}

// BodyLimit caps request bodies; oversize bodies fail with 413 when read. JSON and other
// bodies use max; multipart (file upload) bodies use the larger uploadMax.
func BodyLimit(max, uploadMax int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		max := max
		if strings.HasPrefix(strings.ToLower(c.GetHeader("Content-Type")), "multipart/form-data") && uploadMax > max {
			max = uploadMax
		}
		if c.Request.ContentLength > max {
			httpx.Fail(c, httpx.New(http.StatusRequestEntityTooLarge, httpx.CodeTooLarge, "request body too large"))
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, max)
		c.Next()
	}
}

// hasEscapedNUL reports a JSON \u0000 escape. An even run of backslashes before the u is an
// escaped backslash followed by plain text, which is legitimate.
func hasEscapedNUL(raw []byte) bool {
	low := bytes.ToLower(raw)
	needle := []byte(`\u0000`)
	for off := 0; ; {
		i := bytes.Index(low[off:], needle)
		if i < 0 {
			return false
		}
		at := off + i
		n := 0
		for j := at; j >= 0 && low[j] == '\\'; j-- {
			n++
		}
		if n%2 == 1 {
			return true
		}
		off = at + 1
	}
}

// RejectNUL answers 400 when the path, query or a JSON body carries a NUL character.
// PostgreSQL text columns cannot store U+0000, so without this guard such input surfaces as a 500.
func RejectNUL() gin.HandlerFunc {
	return func(c *gin.Context) {
		bad := strings.Contains(c.Request.URL.Path, "\x00") || strings.Contains(strings.ToLower(c.Request.URL.RawQuery), "%00") || strings.Contains(c.Request.URL.RawQuery, "\x00")
		if !bad && strings.Contains(strings.ToLower(c.GetHeader("Content-Type")), "json") && c.Request.Body != nil && c.Request.Body != http.NoBody {
			raw, err := io.ReadAll(c.Request.Body)
			if err != nil {
				httpx.Fail(c, httpx.New(http.StatusRequestEntityTooLarge, httpx.CodeTooLarge, "request body too large"))
				return
			}
			c.Request.Body = io.NopCloser(bytes.NewReader(raw))
			bad = bytes.IndexByte(raw, 0) >= 0 || hasEscapedNUL(raw)
		}
		if bad {
			httpx.Fail(c, httpx.BadRequest("input contains an unsupported NUL character"))
			return
		}
		c.Next()
	}
}

// RateLimit applies a per-IP fixed-window limit backed by Redis. Redis failure
// fails CLOSED for auth/onboarding endpoints (security > availability).
func RateLimit(rc *redis.Client, scope string, limit int, window time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		key := fmt.Sprintf("hrms:rl:%s:%s", scope, c.ClientIP())
		ok, remaining, retry, err := rc.Allow(c.Request.Context(), key, limit, window)
		if err != nil {
			httpx.Fail(c, httpx.Unavailable("rate limiter unavailable", err))
			return
		}
		c.Header("X-RateLimit-Limit", strconv.Itoa(limit))
		c.Header("X-RateLimit-Remaining", strconv.Itoa(remaining))
		if !ok {
			c.Header("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
			httpx.Fail(c, httpx.New(http.StatusTooManyRequests, httpx.CodeRateLimited, "too many requests"))
			return
		}
		c.Next()
	}
}

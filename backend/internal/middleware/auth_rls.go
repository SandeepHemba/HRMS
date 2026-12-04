package middleware

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/backend/internal/audit"
	"github.com/SandeepHemba/HRMS/backend/internal/db"
	"github.com/SandeepHemba/HRMS/backend/internal/httpx"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/postgres"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/redis"
	"github.com/SandeepHemba/HRMS/backend/internal/token"
)

const (
	principalKey = "principal"
	permCacheTTL = 30 * time.Second
)

// Principal is the authenticated caller, injected into the Gin context and used to
// derive the RLS tenant for every database transaction of the request.
type Principal struct {
	UserID    uuid.UUID
	CompanyID *uuid.UUID
	Role      string
	SessionID uuid.UUID
	TOTPSetup bool
	PwChange  bool
}

// Tenant returns the RLS context for this principal. PLATFORM_ADMIN gets the
// cross-tenant platform context; everyone else is pinned to their company.
func (p Principal) Tenant() postgres.Tenant {
	uid := p.UserID
	if p.Role == "PLATFORM_ADMIN" || p.CompanyID == nil {
		return postgres.PlatformTenant(&uid)
	}
	return postgres.TenantFor(*p.CompanyID, &uid, p.Role)
}

// PrincipalFrom returns the authenticated principal. Handlers behind Authenticate
// can rely on it being present.
func PrincipalFrom(c *gin.Context) Principal {
	v, _ := c.Get(principalKey)
	p, _ := v.(Principal)
	return p
}

// Auth bundles dependencies of the authentication/authorisation middleware.
type Auth struct {
	Tokens *token.Manager
	Redis  *redis.Client
	DB     *postgres.DB
}

// Authenticate verifies the bearer JWT, checks the Redis session (instant
// revocation, fail-closed when Redis is down), injects the Principal and the audit
// actor. Tokens flagged TOTPSetup are rejected unless allowTOTPSetup is true.
func (a *Auth) Authenticate(allowTOTPSetup bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw, ok := bearer(c.GetHeader("Authorization"))
		if !ok {
			httpx.Fail(c, httpx.Unauthorized("missing bearer token"))
			return
		}
		claims, err := a.Tokens.Parse(raw)
		if err != nil {
			httpx.Fail(c, httpx.Unauthorized("invalid or expired token"))
			return
		}
		uid, err := claims.UserID()
		if err != nil {
			httpx.Fail(c, httpx.Unauthorized("invalid token subject"))
			return
		}
		live, err := a.Redis.SessionLive(c.Request.Context(), claims.SessionID.String())
		if err != nil {
			httpx.Fail(c, httpx.Unavailable("session store unavailable", err))
			return
		}
		if !live {
			httpx.Fail(c, httpx.Unauthorized("session expired or revoked"))
			return
		}
		if claims.TOTPSetup && !allowTOTPSetup {
			httpx.Fail(c, httpx.New(403, httpx.CodeTOTPSetup, "two-factor enrolment is required before continuing"))
			return
		}
		if claims.PwChange && !pwChangeAllowed[c.FullPath()] {
			httpx.Fail(c, httpx.New(403, httpx.CodePwChange, "you must change your temporary password before continuing"))
			return
		}
		p := Principal{UserID: uid, CompanyID: claims.CompanyID, Role: claims.Role, SessionID: claims.SessionID, TOTPSetup: claims.TOTPSetup, PwChange: claims.PwChange}
		c.Set(principalKey, p)

		m := audit.MetaFrom(c.Request.Context())
		m.ActorUserID, m.ActorRole = &uid, claims.Role
		c.Request = c.Request.WithContext(audit.WithMeta(c.Request.Context(), m))
		c.Next()
	}
}

// pwChangeAllowed lists the only routes a must-change-password session may call.
var pwChangeAllowed = map[string]bool{
	"/api/v1/auth/change-password": true,
	"/api/v1/auth/logout":          true,
	"/api/v1/auth/me":              true,
}

func bearer(h string) (string, bool) {
	const p = "Bearer "
	if len(h) <= len(p) || !strings.EqualFold(h[:len(p)], p) {
		return "", false
	}
	return strings.TrimSpace(h[len(p):]), true
}

// Require enforces that the principal's tier grants every listed permission code.
// Permissions are cached in Redis for 30 s; DB is the source of truth. Deny by default.
func (a *Auth) Require(perms ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		p := PrincipalFrom(c)
		granted, err := a.permissions(c.Request.Context(), p.Role)
		if err != nil {
			httpx.Fail(c, httpx.Unavailable("authorisation unavailable", err))
			return
		}
		for _, need := range perms {
			if !granted[need] {
				httpx.Fail(c, httpx.Forbidden("you do not have permission to perform this action"))
				return
			}
		}
		c.Next()
	}
}

// RequireAny enforces that the principal's tier grants at least one listed permission.
func (a *Auth) RequireAny(perms ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		granted, err := a.permissions(c.Request.Context(), PrincipalFrom(c).Role)
		if err != nil {
			httpx.Fail(c, httpx.Unavailable("authorisation unavailable", err))
			return
		}
		for _, need := range perms {
			if granted[need] {
				c.Next()
				return
			}
		}
		httpx.Fail(c, httpx.Forbidden("you do not have permission to perform this action"))
	}
}

// RequireRole restricts a route to specific tiers (defence in depth next to Require).
func RequireRole(roles ...string) gin.HandlerFunc {
	set := make(map[string]bool, len(roles))
	for _, r := range roles {
		set[r] = true
	}
	return func(c *gin.Context) {
		if !set[PrincipalFrom(c).Role] {
			httpx.Fail(c, httpx.Forbidden("your role cannot access this resource"))
			return
		}
		c.Next()
	}
}

func (a *Auth) permissions(ctx context.Context, role string) (map[string]bool, error) {
	key := "hrms:perm:" + role
	if raw, err := a.Redis.Get(ctx, key).Bytes(); err == nil {
		var list []string
		if json.Unmarshal(raw, &list) == nil {
			return toSet(list), nil
		}
	}
	var list []string
	err := a.DB.WithSystemTx(ctx, func(ctx context.Context, _ pgxTx, q *db.Queries) error {
		var e error
		list, e = q.ListPermissionsForRole(ctx, db.UserRole(role))
		return e
	})
	if err != nil {
		return nil, err
	}
	if b, e := json.Marshal(list); e == nil {
		_ = a.Redis.Set(ctx, key, b, permCacheTTL).Err()
	}
	return toSet(list), nil
}

func toSet(l []string) map[string]bool {
	m := make(map[string]bool, len(l))
	for _, s := range l {
		m[s] = true
	}
	return m
}

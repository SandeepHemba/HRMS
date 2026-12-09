package httptransport

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-identity/internal/domain/admin"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// registerUsers mounts /admin/users, /admin/roles and /admin/audit-logs.
func (h *Handlers) registerUsers(rg *gin.RouterGroup, mw *middleware.Auth) {
	g := rg.Group("/admin", mw.Authenticate(false))
	g.GET("/users", mw.Require("user.read"), h.users)
	g.PUT("/users/:id/role", mw.Require("user.manage"), h.setRole)
	g.POST("/users/:id/unlock", mw.Require("user.manage"), h.unlock)
	g.POST("/users/:id/reset-password", mw.Require("user.manage"), h.resetUserPassword)
	g.POST("/users/:id/totp/disable", mw.Require("user.manage"), h.disableUserTOTP)
	g.GET("/roles", mw.RequireAny("user.read", "audit.read"), h.roles)
	g.GET("/audit-logs", mw.Require("audit.read"), h.audit)
	g.GET("/audit-logs/facets", mw.Require("audit.read"), h.facets)
}

func userID(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpx.Fail(c, httpx.NotFound("user not found"))
		return id, false
	}
	return id, true
}

func (h *Handlers) users(c *gin.Context) {
	pg, sz, perr := httpx.PageParams(c)
	if perr != nil {
		httpx.Fail(c, perr)
		return
	}
	out, err := h.Admin.ListUsers(c.Request.Context(), actorOf(c), admin.UserFilter{Q: c.Query("q"), Role: c.Query("role"), Status: c.Query("status"),
		Locked: c.Query("locked") == "true", Page: pg, Size: sz})
	respond(c, http.StatusOK, out, err)
}

func (h *Handlers) setRole(c *gin.Context) {
	id, ok := userID(c)
	if !ok {
		return
	}
	var in admin.RoleInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Admin.SetRole(c.Request.Context(), actorOf(c), id, in)
	respond(c, http.StatusOK, out, err)
}

func (h *Handlers) unlock(c *gin.Context) {
	id, ok := userID(c)
	if !ok {
		return
	}
	out, err := h.Admin.Unlock(c.Request.Context(), actorOf(c), id)
	respond(c, http.StatusOK, out, err)
}

func (h *Handlers) resetUserPassword(c *gin.Context) {
	id, ok := userID(c)
	if !ok {
		return
	}
	out, err := h.Admin.ResetPassword(c.Request.Context(), actorOf(c), id)
	c.Header("Cache-Control", "no-store")
	respond(c, http.StatusOK, out, err)
}

func (h *Handlers) disableUserTOTP(c *gin.Context) {
	id, ok := userID(c)
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason" binding:"required,max=300"`
	}
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Admin.DisableTOTP(c.Request.Context(), actorOf(c), id, in.Reason)
	respond(c, http.StatusOK, out, err)
}

func (h *Handlers) roles(c *gin.Context) {
	out, err := h.Admin.Roles(c.Request.Context(), actorOf(c))
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Handlers) facets(c *gin.Context) {
	out, err := h.Admin.AuditFacets(c.Request.Context(), actorOf(c))
	respond(c, http.StatusOK, out, err)
}

// parseDay reads YYYY-MM-DD in IST (the company's day); end adds a day so the bound is exclusive.
func parseDay(c *gin.Context, key string, end bool) (*time.Time, bool) {
	s := c.Query(key)
	if s == "" {
		return nil, true
	}
	ist := time.FixedZone("IST", 5*3600+1800)
	t, err := time.ParseInLocation("2006-01-02", s, ist)
	if err != nil {
		httpx.Fail(c, httpx.Validation(map[string]string{key: "use YYYY-MM-DD"}))
		return nil, false
	}
	if end {
		t = t.AddDate(0, 0, 1)
	}
	return &t, true
}

func (h *Handlers) audit(c *gin.Context) {
	from, ok := parseDay(c, "from_date", false)
	if !ok {
		return
	}
	to, ok := parseDay(c, "to_date", true)
	if !ok {
		return
	}
	if from != nil && to != nil && !to.After(*from) {
		httpx.Fail(c, httpx.Validation(map[string]string{"to_date": "must not be before from_date"}))
		return
	}
	var actor *uuid.UUID
	if s := c.Query("actor_user_id"); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			httpx.Fail(c, httpx.Validation(map[string]string{"actor_user_id": "must be a UUID"}))
			return
		}
		actor = &id
	}
	pg, sz, perr := httpx.PageParams(c)
	if perr != nil {
		httpx.Fail(c, perr)
		return
	}
	out, err := h.Admin.AuditLogs(c.Request.Context(), actorOf(c), admin.AuditFilter{From: from, To: to, ActorID: actor, EntityType: c.Query("entity_type"),
		Action: c.Query("action"), EntID: c.Query("entity_id"), Q: c.Query("q"), Page: pg, Size: sz})
	respond(c, http.StatusOK, out, err)
}

func respond(c *gin.Context, status int, v any, err error) {
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(status, v)
}

package admin

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

type Handler struct{ Svc *Service }

// Routes mounts /admin/users, /admin/roles and /admin/audit-logs.
func (h *Handler) Routes(rg *gin.RouterGroup, mw *middleware.Auth) {
	g := rg.Group("/admin", mw.Authenticate(false))
	g.GET("/users", mw.Require("user.read"), h.users)
	g.PUT("/users/:id/role", mw.Require("user.manage"), h.setRole)
	g.POST("/users/:id/unlock", mw.Require("user.manage"), h.unlock)
	g.POST("/users/:id/reset-password", mw.Require("user.manage"), h.resetPassword)
	g.POST("/users/:id/totp/disable", mw.Require("user.manage"), h.disableTOTP)
	g.GET("/roles", mw.RequireAny("user.read", "audit.read"), h.roles)
	g.GET("/audit-logs", mw.Require("audit.read"), h.audit)
	g.GET("/audit-logs/facets", mw.Require("audit.read"), h.facets)
}

func pid(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpx.Fail(c, httpx.NotFound("user not found"))
		return id, false
	}
	return id, true
}

func (h *Handler) users(c *gin.Context) {
	pg, _ := strconv.Atoi(c.Query("page"))
	sz, _ := strconv.Atoi(c.Query("page_size"))
	out, err := h.Svc.ListUsers(c.Request.Context(), middleware.PrincipalFrom(c), UserFilter{Q: c.Query("q"), Role: c.Query("role"), Status: c.Query("status"),
		Locked: c.Query("locked") == "true", Page: pg, Size: sz})
	respond(c, http.StatusOK, out, err)
}

func (h *Handler) setRole(c *gin.Context) {
	id, ok := pid(c)
	if !ok {
		return
	}
	var in RoleInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Svc.SetRole(c.Request.Context(), middleware.PrincipalFrom(c), id, in)
	respond(c, http.StatusOK, out, err)
}

func (h *Handler) unlock(c *gin.Context) {
	id, ok := pid(c)
	if !ok {
		return
	}
	out, err := h.Svc.Unlock(c.Request.Context(), middleware.PrincipalFrom(c), id)
	respond(c, http.StatusOK, out, err)
}

func (h *Handler) resetPassword(c *gin.Context) {
	id, ok := pid(c)
	if !ok {
		return
	}
	out, err := h.Svc.ResetPassword(c.Request.Context(), middleware.PrincipalFrom(c), id)
	c.Header("Cache-Control", "no-store")
	respond(c, http.StatusOK, out, err)
}

func (h *Handler) disableTOTP(c *gin.Context) {
	id, ok := pid(c)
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
	out, err := h.Svc.DisableTOTP(c.Request.Context(), middleware.PrincipalFrom(c), id, in.Reason)
	respond(c, http.StatusOK, out, err)
}

func (h *Handler) roles(c *gin.Context) {
	out, err := h.Svc.Roles(c.Request.Context(), middleware.PrincipalFrom(c))
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Handler) facets(c *gin.Context) {
	out, err := h.Svc.AuditFacets(c.Request.Context(), middleware.PrincipalFrom(c))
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

func (h *Handler) audit(c *gin.Context) {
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
	pg, _ := strconv.Atoi(c.Query("page"))
	sz, _ := strconv.Atoi(c.Query("page_size"))
	out, err := h.Svc.AuditLogs(c.Request.Context(), middleware.PrincipalFrom(c), AuditFilter{From: from, To: to, ActorID: actor, EntityType: c.Query("entity_type"),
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

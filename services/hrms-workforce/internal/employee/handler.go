package employee

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

type Handler struct {
	Svc *Service
}

func (h *Handler) Routes(rg *gin.RouterGroup, mw *middleware.Auth) {
	g := rg.Group("/employees", mw.Authenticate(false))
	g.GET("/me", mw.Require("profile.self.read"), h.me)

	g.GET("", mw.RequireAny("employee.read", "employee.read_team"), h.list)
	g.GET("/:id", mw.RequireAny("employee.read", "employee.read_team"), h.get)
	g.GET("/bulk-import/template", mw.Require("employee.manage"), h.bulkTemplate)
	g.POST("/bulk-import", mw.Require("employee.manage"), h.bulkImport)
	g.POST("", mw.Require("employee.manage"), h.create)
	g.PUT("/:id", mw.Require("employee.manage"), h.update)
	g.POST("/:id/status", mw.Require("employee.manage"), h.status)
	g.POST("/:id/reset-password", mw.Require("employee.manage"), h.resetPassword)
}

func idParam(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpx.Fail(c, httpx.NotFound("employee not found"))
		return uuid.Nil, false
	}
	return id, true
}

func optUUID(c *gin.Context, key string) (*uuid.UUID, bool) {
	s := c.Query(key)
	if s == "" {
		return nil, true
	}
	id, err := uuid.Parse(s)
	if err != nil {
		httpx.Fail(c, httpx.Validation(map[string]string{key: "must be a UUID"}))
		return nil, false
	}
	return &id, true
}

func (h *Handler) list(c *gin.Context) {
	dep, ok := optUUID(c, "department_id")
	if !ok {
		return
	}
	sup, ok := optUUID(c, "supervisor_id")
	if !ok {
		return
	}
	page, _ := strconv.Atoi(c.Query("page"))
	size, _ := strconv.Atoi(c.Query("page_size"))
	out, err := h.Svc.List(c.Request.Context(), middleware.PrincipalFrom(c), ListParams{
		Status: c.Query("status"), DepartmentID: dep, SupervisorID: sup, Q: c.Query("q"), Page: page, Size: size})
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) get(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	out, err := h.Svc.Get(c.Request.Context(), middleware.PrincipalFrom(c), id)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) me(c *gin.Context) {
	out, err := h.Svc.Me(c.Request.Context(), middleware.PrincipalFrom(c))
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) create(c *gin.Context) {
	var in Input
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Svc.Create(c.Request.Context(), middleware.PrincipalFrom(c), in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusCreated, out)
}

func (h *Handler) update(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in Input
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Svc.Update(c.Request.Context(), middleware.PrincipalFrom(c), id, in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) status(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in StatusInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Svc.SetStatus(c.Request.Context(), middleware.PrincipalFrom(c), id, in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) resetPassword(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	out, err := h.Svc.ResetPassword(c.Request.Context(), middleware.PrincipalFrom(c), id)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, out)
}

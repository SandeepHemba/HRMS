package httptransport

import (
	"encoding/csv"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-workforce/internal/domain/employee"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

func (h *Handlers) registerEmployees(rg *gin.RouterGroup, mw *middleware.Auth) {
	g := rg.Group("/employees", mw.Authenticate(false))
	g.GET("/me", mw.Require("profile.self.read"), h.me)

	g.GET("", mw.RequireAny("employee.read", "employee.read_team"), h.list)
	g.GET("/me/transfers", mw.Require("profile.self.read"), h.myMovements)
	g.GET("/:id", mw.RequireAny("employee.read", "employee.read_team"), h.get)
	g.GET("/:id/transfers", mw.RequireAny("employee.read", "employee.read_team"), h.movements)
	g.POST("/:id/transfers", mw.Require("employee.manage"), h.recordMovement)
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

func (h *Handlers) list(c *gin.Context) {
	dep, ok := optUUID(c, "department_id")
	if !ok {
		return
	}
	proj, ok := optUUID(c, "project_id")
	if !ok {
		return
	}
	sup, ok := optUUID(c, "supervisor_id")
	if !ok {
		return
	}
	page, size, perr := httpx.PageParams(c)
	if perr != nil {
		httpx.Fail(c, perr)
		return
	}
	out, err := h.Employee.List(c.Request.Context(), actorOf(c), employee.ListParams{
		Status: c.Query("status"), DepartmentID: dep, ProjectID: proj, SupervisorID: sup, Q: c.Query("q"), Page: page, Size: size})
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handlers) get(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	out, err := h.Employee.Get(c.Request.Context(), actorOf(c), id)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handlers) me(c *gin.Context) {
	out, err := h.Employee.Me(c.Request.Context(), actorOf(c))
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handlers) create(c *gin.Context) {
	var in employee.Input
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Employee.Create(c.Request.Context(), actorOf(c), in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusCreated, out)
}

func (h *Handlers) update(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in employee.Input
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Employee.Update(c.Request.Context(), actorOf(c), id, in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handlers) status(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in employee.StatusInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Employee.SetStatus(c.Request.Context(), actorOf(c), id, in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handlers) resetPassword(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	out, err := h.Employee.ResetPassword(c.Request.Context(), actorOf(c), id)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, out)
}

func (h *Handlers) bulkImport(c *gin.Context) {
	mode := c.DefaultQuery("mode", "preview")
	if mode != "preview" && mode != "commit" {
		httpx.Fail(c, httpx.Validation(map[string]string{"mode": "use preview or commit"}))
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, employee.BulkMaxBytes+4096)
	fh, err := c.FormFile("file")
	if err != nil {
		httpx.Fail(c, httpx.Validation(map[string]string{"file": "attach a CSV file in the 'file' field"}))
		return
	}
	f, err := fh.Open()
	if err != nil {
		httpx.Fail(c, httpx.Validation(map[string]string{"file": "unreadable"}))
		return
	}
	defer f.Close()
	out, err := h.Employee.BulkImport(c.Request.Context(), actorOf(c), mode, f)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	if mode == "commit" {
		c.Header("Cache-Control", "no-store")
	}
	c.JSON(http.StatusOK, out)
}

// bulkTemplate serves the downloadable CSV header with one example row.
func (h *Handlers) bulkTemplate(c *gin.Context) {
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="employee-import-template.csv"`)
	w := csv.NewWriter(c.Writer)
	_ = w.Write(employee.BulkColumns)
	_ = w.Write(employee.BulkTemplateRow)
	w.Flush()
}

func (h *Handlers) movements(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	out, err := h.Employee.History(c.Request.Context(), actorOf(c), id)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Handlers) myMovements(c *gin.Context) {
	out, err := h.Employee.MyHistory(c.Request.Context(), actorOf(c))
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Handlers) recordMovement(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var in employee.MovementInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Employee.Record(c.Request.Context(), actorOf(c), id, in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

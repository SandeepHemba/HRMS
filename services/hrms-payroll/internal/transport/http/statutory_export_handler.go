package httptransport

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// exportRoutes mounts the statutory exports, the bonus register and the annual statements.
func (h *Handlers) exportRoutes(rg *gin.RouterGroup, mw *middleware.Auth) {
	process := mw.Require("payroll.runs.process")
	a := rg.Group("/admin/payroll", mw.Authenticate(false))

	a.GET("/runs/:id/export/:type", process, h.runExport)
	a.GET("/reports/bonus", process, h.bonusReport)
	a.GET("/employees/:id/annual-statement", process, h.adminAnnual)
	rg.GET("/payroll/annual-statement", mw.Authenticate(false), mw.Require("payroll.self.view"), h.myAnnual)
}

func (h *Handlers) runExport(c *gin.Context) {
	id, ok := pid(c, "id")
	if !ok {
		return
	}
	format := c.DefaultQuery("format", "csv")
	if format != "csv" && format != "xlsx" && !(format == "txt" && c.Param("type") == "epf-ecr") {
		httpx.Fail(c, domerr.BadRequest("format must be csv or xlsx (txt for epf-ecr)"))
		return
	}
	var project *uuid.UUID
	if s := c.Query("project_id"); s != "" {
		p, err := uuid.Parse(s)
		if err != nil {
			httpx.Fail(c, domerr.Validation(map[string]string{"project_id": "must be a UUID"}))
			return
		}
		project = &p
	}
	tables, base, err := h.Payroll.BuildExportFor(c.Request.Context(), actorOf(c), id, c.Param("type"), format, project)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	if format == "txt" {
		c.Header("Content-Disposition", `attachment; filename="`+base+`.txt"`)
		c.Header("Cache-Control", "no-store")
		c.Header("Content-Type", "text/plain; charset=utf-8")
		c.Status(http.StatusOK)
		_ = payroll.WriteECRText(c.Writer, tables[0])
		return
	}
	serveTables(c, tables, base, format)
}

// fyParam is the requested financial year, defaulting to the current one.
func (h *Handlers) fyParam(c *gin.Context) string {
	if fy := c.Query("fy"); fy != "" {
		return fy
	}
	return h.Payroll.CurrentFY()
}

// serveTables streams tables as CSV or XLSX with no-store caching.
func serveTables(c *gin.Context, tables []payroll.Table, base, format string) {
	c.Header("Content-Disposition", `attachment; filename="`+base+"."+format+`"`)
	c.Header("Cache-Control", "no-store")
	if format == "xlsx" {
		c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		c.Status(http.StatusOK)
		_ = payroll.WriteXLSX(c.Writer, tables)
		return
	}
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Status(http.StatusOK)
	_ = payroll.WriteCSV(c.Writer, tables)
}

func (h *Handlers) bonusReport(c *gin.Context) {
	format := c.DefaultQuery("format", "csv")
	if format != "csv" && format != "xlsx" {
		httpx.Fail(c, domerr.BadRequest("format must be csv or xlsx"))
		return
	}
	t, base, err := h.Payroll.BonusRegister(c.Request.Context(), actorOf(c), h.fyParam(c), format)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	serveTables(c, []payroll.Table{t}, base, format)
}

func (h *Handlers) serveAnnual(c *gin.Context, a payroll.AnnualStatement, err error, format string) {
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	switch format {
	case "json":
		c.JSON(200, a)
	case "pdf":
		b, err := h.Payroll.AnnualPDF(a)
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		c.Header("Content-Disposition", `attachment; filename="annual-statement-`+a.EmpCode+`-`+a.FinancialYear+`.pdf"`)
		c.Header("Cache-Control", "no-store")
		c.Data(http.StatusOK, "application/pdf", b)
	default:
		serveTables(c, []payroll.Table{a.Table(), a.SummaryTable()}, "annual-statement-"+a.EmpCode+"-"+a.FinancialYear, format)
	}
}

func annualFormat(c *gin.Context) (string, bool) {
	f := c.DefaultQuery("format", "json")
	if f != "json" && f != "csv" && f != "pdf" {
		httpx.Fail(c, domerr.BadRequest("format must be json, csv or pdf"))
		return "", false
	}
	return f, true
}

func (h *Handlers) myAnnual(c *gin.Context) {
	f, ok := annualFormat(c)
	if !ok {
		return
	}
	a, err := h.Payroll.MyAnnualStatement(c.Request.Context(), actorOf(c), h.fyParam(c), f)
	h.serveAnnual(c, a, err, f)
}

func (h *Handlers) adminAnnual(c *gin.Context) {
	id, ok := pid(c, "id")
	if !ok {
		return
	}
	f, ok := annualFormat(c)
	if !ok {
		return
	}
	a, err := h.Payroll.EmployeeAnnualStatement(c.Request.Context(), actorOf(c), id, h.fyParam(c), f)
	h.serveAnnual(c, a, err, f)
}

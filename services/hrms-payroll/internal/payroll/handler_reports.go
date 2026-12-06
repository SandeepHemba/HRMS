package payroll

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// ReportRoutes registers the annual statements and the bonus register.
func (h *Handler) ReportRoutes(rg *gin.RouterGroup, mw *middleware.Auth) {
	process := mw.Require("payroll.runs.process")
	a := rg.Group("/admin/payroll", mw.Authenticate(false))
	a.GET("/reports/bonus", process, h.bonusReport)
	a.GET("/employees/:id/annual-statement", process, h.adminAnnual)
	rg.GET("/payroll/annual-statement", mw.Authenticate(false), mw.Require("payroll.self.view"), h.myAnnual)
}

func (h *Handler) fyParam(c *gin.Context) string {
	if fy := c.Query("fy"); fy != "" {
		return fy
	}
	now := h.Svc.now()
	fy, _ := financialYear(now.Year(), int(now.Month()))
	return fy
}

// serveTables streams tables as CSV or XLSX with no-store caching.
func serveTables(c *gin.Context, tables []Table, base, format string) {
	c.Header("Content-Disposition", `attachment; filename="`+base+"."+format+`"`)
	c.Header("Cache-Control", "no-store")
	if format == "xlsx" {
		c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		c.Status(http.StatusOK)
		_ = WriteXLSX(c.Writer, tables)
		return
	}
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Status(http.StatusOK)
	_ = WriteCSV(c.Writer, tables)
}

func (h *Handler) bonusReport(c *gin.Context) {
	format := c.DefaultQuery("format", "csv")
	if format != "csv" && format != "xlsx" {
		httpx.Fail(c, httpx.BadRequest("format must be csv or xlsx"))
		return
	}
	t, base, err := h.Svc.BonusRegister(c.Request.Context(), h.ctxP(c), h.fyParam(c), format)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	serveTables(c, []Table{t}, base, format)
}

func (h *Handler) serveAnnual(c *gin.Context, a AnnualStatement, err error, format string) {
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	switch format {
	case "json":
		c.JSON(200, a)
	case "pdf":
		b, err := RenderAnnualStatement(a)
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		c.Header("Content-Disposition", `attachment; filename="annual-statement-`+a.EmpCode+`-`+a.FinancialYear+`.pdf"`)
		c.Header("Cache-Control", "no-store")
		c.Data(http.StatusOK, "application/pdf", b)
	default:
		serveTables(c, []Table{a.Table(), a.SummaryTable()}, "annual-statement-"+a.EmpCode+"-"+a.FinancialYear, format)
	}
}

func annualFormat(c *gin.Context) (string, bool) {
	f := c.DefaultQuery("format", "json")
	if f != "json" && f != "csv" && f != "pdf" {
		httpx.Fail(c, httpx.BadRequest("format must be json, csv or pdf"))
		return "", false
	}
	return f, true
}

func (h *Handler) myAnnual(c *gin.Context) {
	f, ok := annualFormat(c)
	if !ok {
		return
	}
	a, err := h.Svc.MyAnnualStatement(c.Request.Context(), h.ctxP(c), h.fyParam(c), f)
	h.serveAnnual(c, a, err, f)
}

func (h *Handler) adminAnnual(c *gin.Context) {
	id, ok := pid(c, "id")
	if !ok {
		return
	}
	f, ok := annualFormat(c)
	if !ok {
		return
	}
	a, err := h.Svc.EmployeeAnnualStatement(c.Request.Context(), h.ctxP(c), id, h.fyParam(c), f)
	h.serveAnnual(c, a, err, f)
}

package payroll

import (
	"context"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

type Handler struct{ Svc *Service }

func (h *Handler) Routes(rg *gin.RouterGroup, mw *middleware.Auth) {
	a := rg.Group("/admin/payroll", mw.Authenticate(false))
	settings, heads, structs := mw.Require("payroll.settings.manage"), mw.Require("payroll.heads.manage"), mw.Require("payroll.structures.manage")
	process, lock, verify := mw.Require("payroll.runs.process"), mw.Require("payroll.runs.lock"), mw.Require("payroll.tds.verify")
	anyAdmin := mw.RequireAny("payroll.settings.manage", "payroll.heads.manage", "payroll.structures.manage", "payroll.runs.process")

	a.GET("/settings", anyAdmin, h.listSettings)
	a.PUT("/settings", settings, h.putSettings)

	a.GET("/heads", anyAdmin, h.listHeads)
	a.POST("/heads", heads, h.createHead)
	a.POST("/heads/validate-formula", heads, h.validateFormula)
	a.PUT("/heads/:id", heads, h.updateHead)
	a.DELETE("/heads/:id", heads, h.deleteHead)

	a.GET("/statutory", anyAdmin, h.listStatutory)
	a.POST("/statutory", settings, h.createStatutory)
	a.PUT("/statutory/:id", settings, h.updateStatutory)

	a.GET("/tax-slabs", anyAdmin, h.listTax)
	a.POST("/tax-slabs", settings, h.createSlab)
	a.PUT("/tax-slabs/:id", settings, h.updateSlab)
	a.PUT("/tax-params", settings, h.putParams)

	a.GET("/employees/:id/structure", mw.RequireAny("payroll.structures.manage", "payroll.runs.process"), h.getStructure)
	a.POST("/employees/:id/structure", structs, h.assignStructure)
	a.POST("/employees/:id/structure/preview", structs, h.previewStructure)
	a.GET("/employees/:id/profile", mw.RequireAny("payroll.structures.manage", "payroll.runs.process"), h.getProfile)
	a.PUT("/employees/:id/profile", structs, h.putProfile)

	a.GET("/tds-declarations", verify, h.listDecls)
	a.POST("/tds-declarations/:id/verify", verify, h.verifyDecl)

	a.POST("/runs/preview", process, h.previewRun)
	a.GET("/runs", process, h.listRuns)
	a.POST("/runs", process, h.createRun)
	a.GET("/runs/:id", process, h.getRun)
	a.GET("/runs/:id/items/:item", process, h.getItem)
	a.POST("/runs/:id/process", process, h.processRun)
	a.POST("/runs/:id/lock", lock, h.lockRun)
	a.POST("/runs/:id/mark-paid", lock, h.markPaid)
	a.GET("/runs/:id/export/:type", process, h.export)
	a.GET("/arrears", process, h.listArrears)

	e := rg.Group("/payroll", mw.Authenticate(false), mw.Require("payroll.self.view"))
	e.GET("/my-structure", h.myStructure)
	e.GET("/my-payslips", h.myPayslips)
	e.GET("/my-payslips/:id", h.myPayslip)
	e.GET("/my-payslips/:id/pdf", h.myPayslipPDF)
	e.GET("/my-tax-declaration", h.myDecl)
	e.POST("/my-tax-declaration", h.submitDecl)

	h.FinanceRoutes(rg, mw)
	h.FnfRoutes(rg, mw)
	h.ReportRoutes(rg, mw)
}

func pid(c *gin.Context, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param(name))
	if err != nil {
		httpx.Fail(c, httpx.NotFound("not found"))
		return uuid.Nil, false
	}
	return id, true
}

// respond writes the result of a service call.
func respond(c *gin.Context, status int, v any, err error) {
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(status, v)
}

func (h *Handler) ctxP(c *gin.Context) middleware.Principal { return middleware.PrincipalFrom(c) }

func (h *Handler) listSettings(c *gin.Context) {
	v, err := h.Svc.ListSettings(c.Request.Context(), h.ctxP(c))
	respond(c, 200, gin.H{"items": v}, err)
}
func (h *Handler) putSettings(c *gin.Context) {
	var in SettingsInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	v, err := h.Svc.PutSettings(c.Request.Context(), h.ctxP(c), in)
	respond(c, 200, v, err)
}

func (h *Handler) listHeads(c *gin.Context) {
	v, err := h.Svc.ListHeads(c.Request.Context(), h.ctxP(c))
	respond(c, 200, gin.H{"items": v}, err)
}
func (h *Handler) createHead(c *gin.Context) {
	var in HeadInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	v, err := h.Svc.CreateHead(c.Request.Context(), h.ctxP(c), in)
	respond(c, 201, v, err)
}
func (h *Handler) updateHead(c *gin.Context) {
	id, ok := pid(c, "id")
	if !ok {
		return
	}
	var in HeadInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	v, err := h.Svc.UpdateHead(c.Request.Context(), h.ctxP(c), id, in)
	respond(c, 200, v, err)
}
func (h *Handler) deleteHead(c *gin.Context) {
	id, ok := pid(c, "id")
	if !ok {
		return
	}
	deact, err := h.Svc.DeleteHead(c.Request.Context(), h.ctxP(c), id)
	respond(c, 200, gin.H{"deleted": !deact, "deactivated": deact}, err)
}
func (h *Handler) validateFormula(c *gin.Context) {
	var in FormulaCheck
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	v, err := h.Svc.ValidateFormula(c.Request.Context(), h.ctxP(c), in)
	respond(c, 200, v, err)
}

func (h *Handler) listStatutory(c *gin.Context) {
	v, err := h.Svc.ListStatutory(c.Request.Context(), h.ctxP(c), c.Query("config_type"), c.Query("state_code"))
	respond(c, 200, gin.H{"items": v}, err)
}
func (h *Handler) createStatutory(c *gin.Context) {
	var in StatInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	v, err := h.Svc.CreateStatutory(c.Request.Context(), h.ctxP(c), in)
	respond(c, 201, v, err)
}
func (h *Handler) updateStatutory(c *gin.Context) {
	id, ok := pid(c, "id")
	if !ok {
		return
	}
	var in StatInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	v, err := h.Svc.UpdateStatutory(c.Request.Context(), h.ctxP(c), id, in)
	respond(c, 200, v, err)
}

func (h *Handler) listTax(c *gin.Context) {
	v, err := h.Svc.ListTax(c.Request.Context(), h.ctxP(c), c.Query("financial_year"))
	respond(c, 200, v, err)
}
func (h *Handler) createSlab(c *gin.Context) {
	var in SlabInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	v, err := h.Svc.CreateSlab(c.Request.Context(), h.ctxP(c), in)
	respond(c, 201, v, err)
}
func (h *Handler) updateSlab(c *gin.Context) {
	id, ok := pid(c, "id")
	if !ok {
		return
	}
	var in SlabInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	v, err := h.Svc.UpdateSlab(c.Request.Context(), h.ctxP(c), id, in)
	respond(c, 200, v, err)
}
func (h *Handler) putParams(c *gin.Context) {
	var in ParamsView
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	v, err := h.Svc.PutParams(c.Request.Context(), h.ctxP(c), in)
	respond(c, 200, v, err)
}

func (h *Handler) getStructure(c *gin.Context) {
	id, ok := pid(c, "id")
	if !ok {
		return
	}
	v, err := h.Svc.GetStructure(c.Request.Context(), h.ctxP(c), id)
	respond(c, 200, v, err)
}
func (h *Handler) assignStructure(c *gin.Context) {
	id, ok := pid(c, "id")
	if !ok {
		return
	}
	var in StructureInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	v, err := h.Svc.AssignStructure(c.Request.Context(), h.ctxP(c), id, in)
	respond(c, 201, v, err)
}
func (h *Handler) previewStructure(c *gin.Context) {
	id, ok := pid(c, "id")
	if !ok {
		return
	}
	var in StructureInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	v, err := h.Svc.PreviewStructure(c.Request.Context(), h.ctxP(c), id, in)
	respond(c, 200, v, err)
}
func (h *Handler) getProfile(c *gin.Context) {
	id, ok := pid(c, "id")
	if !ok {
		return
	}
	v, err := h.Svc.GetProfile(c.Request.Context(), h.ctxP(c), id)
	respond(c, 200, v, err)
}
func (h *Handler) putProfile(c *gin.Context) {
	id, ok := pid(c, "id")
	if !ok {
		return
	}
	var in ProfileInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	v, err := h.Svc.PutProfile(c.Request.Context(), h.ctxP(c), id, in)
	respond(c, 200, v, err)
}

func (h *Handler) listDecls(c *gin.Context) {
	v, err := h.Svc.ListDeclarations(c.Request.Context(), h.ctxP(c), c.Query("status"), c.Query("financial_year"))
	respond(c, 200, gin.H{"items": v}, err)
}
func (h *Handler) verifyDecl(c *gin.Context) {
	id, ok := pid(c, "id")
	if !ok {
		return
	}
	var in VerifyInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	v, err := h.Svc.VerifyDeclaration(c.Request.Context(), h.ctxP(c), id, in)
	respond(c, 200, v, err)
}

func (h *Handler) previewRun(c *gin.Context) {
	var in RunInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	lines, _ := strconv.ParseBool(c.Query("lines"))
	v, err := h.Svc.PreviewRun(c.Request.Context(), h.ctxP(c), in, lines)
	respond(c, 200, v, err)
}
func (h *Handler) createRun(c *gin.Context) {
	var in RunInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	v, err := h.Svc.CreateRun(c.Request.Context(), h.ctxP(c), in)
	respond(c, 201, v, err)
}
func (h *Handler) listRuns(c *gin.Context) {
	v, err := h.Svc.ListRuns(c.Request.Context(), h.ctxP(c))
	respond(c, 200, gin.H{"items": v}, err)
}
func (h *Handler) getRun(c *gin.Context) {
	id, ok := pid(c, "id")
	if !ok {
		return
	}
	lines, _ := strconv.ParseBool(c.Query("lines"))
	v, err := h.Svc.GetRun(c.Request.Context(), h.ctxP(c), id, lines)
	respond(c, 200, v, err)
}
func (h *Handler) getItem(c *gin.Context) {
	rid, ok := pid(c, "id")
	if !ok {
		return
	}
	iid, ok := pid(c, "item")
	if !ok {
		return
	}
	v, err := h.Svc.GetItem(c.Request.Context(), h.ctxP(c), rid, iid)
	respond(c, 200, v, err)
}
func (h *Handler) processRun(c *gin.Context) {
	id, ok := pid(c, "id")
	if !ok {
		return
	}
	v, err := h.Svc.ProcessRun(c.Request.Context(), h.ctxP(c), id)
	respond(c, 200, v, err)
}
func (h *Handler) lockRun(c *gin.Context) {
	id, ok := pid(c, "id")
	if !ok {
		return
	}
	v, err := h.Svc.LockRun(c.Request.Context(), h.ctxP(c), id)
	respond(c, 200, v, err)
}
func (h *Handler) markPaid(c *gin.Context) {
	id, ok := pid(c, "id")
	if !ok {
		return
	}
	v, err := h.Svc.MarkPaid(c.Request.Context(), h.ctxP(c), id)
	respond(c, 200, v, err)
}

func (h *Handler) export(c *gin.Context) {
	id, ok := pid(c, "id")
	if !ok {
		return
	}
	format := c.DefaultQuery("format", "csv")
	if format != "csv" && format != "xlsx" && !(format == "txt" && c.Param("type") == "epf-ecr") {
		httpx.Fail(c, httpx.BadRequest("format must be csv or xlsx (txt for epf-ecr)"))
		return
	}
	tables, base, err := h.Svc.BuildExport(c.Request.Context(), h.ctxP(c), id, c.Param("type"), format)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	if format == "txt" {
		c.Header("Content-Disposition", `attachment; filename="`+base+`.txt"`)
		c.Header("Cache-Control", "no-store")
		c.Header("Content-Type", "text/plain; charset=utf-8")
		c.Status(http.StatusOK)
		_ = WriteECRText(c.Writer, tables[0])
		return
	}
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

func (h *Handler) listArrears(c *gin.Context) {
	v, err := h.Svc.ListArrears(c.Request.Context(), h.ctxP(c), c.Query("status"))
	respond(c, 200, gin.H{"items": v}, err)
}

func (h *Handler) myStructure(c *gin.Context) {
	v, err := h.Svc.MyStructure(c.Request.Context(), h.ctxP(c))
	respond(c, 200, v, err)
}
func (h *Handler) myPayslips(c *gin.Context) {
	v, err := h.Svc.MyPayslips(c.Request.Context(), h.ctxP(c))
	respond(c, 200, gin.H{"items": v}, err)
}
func (h *Handler) myPayslip(c *gin.Context) {
	id, ok := pid(c, "id")
	if !ok {
		return
	}
	v, err := h.Svc.MyPayslip(c.Request.Context(), h.ctxP(c), id)
	respond(c, 200, v, err)
}
func (h *Handler) myPayslipPDF(c *gin.Context) {
	id, ok := pid(c, "id")
	if !ok {
		return
	}
	v, err := h.Svc.MyPayslipPDF(c.Request.Context(), h.ctxP(c), id)
	respond(c, 200, v, err)
}
func (h *Handler) myDecl(c *gin.Context) {
	v, err := h.Svc.MyTaxDeclaration(c.Request.Context(), h.ctxP(c), c.Query("financial_year"))
	respond(c, 200, v, err)
}
func (h *Handler) submitDecl(c *gin.Context) {
	var in DeclInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	v, err := h.Svc.SubmitTaxDeclaration(c.Request.Context(), h.ctxP(c), in)
	respond(c, 200, v, err)
}

// ---------------------------------------------------------------------------

type ArrearView struct {
	ID          uuid.UUID `json:"id"`
	EmployeeID  uuid.UUID `json:"employee_id"`
	EmpCode     string    `json:"emp_code"`
	Name        string    `json:"employee_name"`
	Kind        string    `json:"kind"`
	SourceMonth int       `json:"source_month"`
	SourceYear  int       `json:"source_year"`
	Reason      string    `json:"reason"`
	LOPDelta    float64   `json:"lop_delta"`
	DeltaPaise  int64     `json:"delta_paise"`
	Status      string    `json:"status"`
}

func (s *Service) ListArrears(ctx context.Context, p middleware.Principal, status string) (out []ArrearView, err error) {
	err = s.tx(ctx, p, "arrears", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		rows, err := tx.Query(ctx, `SELECT a.id, a.employee_id, e.emp_code, trim(e.first_name || ' ' || e.last_name), a.kind, a.source_month, a.source_year, a.reason, a.lop_delta::float8, a.delta_paise, a.status
			FROM payroll_arrears a JOIN employees e ON e.id=a.employee_id WHERE a.company_id=$1 AND ($2='' OR a.status=$2) ORDER BY a.created_at DESC LIMIT 300`, cid, status)
		if err != nil {
			return err
		}
		defer rows.Close()
		out = []ArrearView{}
		for rows.Next() {
			var v ArrearView
			if err := rows.Scan(&v.ID, &v.EmployeeID, &v.EmpCode, &v.Name, &v.Kind, &v.SourceMonth, &v.SourceYear, &v.Reason, &v.LOPDelta, &v.DeltaPaise, &v.Status); err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

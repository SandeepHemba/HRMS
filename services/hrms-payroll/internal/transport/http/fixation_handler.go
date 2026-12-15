package httptransport

import (
	"github.com/gin-gonic/gin"
	"mime"

	"github.com/SandeepHemba/HRMS/shared/domerr"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// fixationRoutes mounts salary fixation (structures), payroll profiles and tax
// declarations, for administrators and for the employee's own self-service view.
func (h *Handlers) fixationRoutes(rg *gin.RouterGroup, mw *middleware.Auth) {
	a := rg.Group("/admin/payroll", mw.Authenticate(false))
	structs, verify := mw.Require("payroll.structures.manage"), mw.Require("payroll.tds.verify")
	readStruct := mw.RequireAny("payroll.structures.manage", "payroll.runs.process")

	a.GET("/employees/:id/structure", readStruct, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := h.Payroll.GetStructure(c.Request.Context(), actorOf(c), id)
			respond(c, 200, v, err)
		}
	})
	a.POST("/employees/:id/structure", structs, func(c *gin.Context) {
		id, ok := pid(c, "id")
		var in payroll.StructureInput
		if ok && bind(c, &in) {
			v, err := h.Payroll.AssignStructure(c.Request.Context(), actorOf(c), id, in)
			respond(c, 201, v, err)
		}
	})
	a.POST("/employees/:id/structure/preview", structs, func(c *gin.Context) {
		id, ok := pid(c, "id")
		var in payroll.StructureInput
		if ok && bind(c, &in) {
			v, err := h.Payroll.PreviewStructure(c.Request.Context(), actorOf(c), id, in)
			respond(c, 200, v, err)
		}
	})
	// group salary fixation: reusable templates, a dry-run preview and a bulk apply
	a.GET("/templates", readStruct, func(c *gin.Context) {
		v, err := h.Payroll.ListTemplates(c.Request.Context(), actorOf(c))
		respond(c, 200, gin.H{"items": v}, err)
	})
	a.POST("/templates", structs, func(c *gin.Context) {
		var in payroll.TemplateInput
		if bind(c, &in) {
			v, err := h.Payroll.CreateTemplate(c.Request.Context(), actorOf(c), in)
			respond(c, 201, v, err)
		}
	})
	a.GET("/templates/:id", readStruct, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := h.Payroll.GetTemplate(c.Request.Context(), actorOf(c), id)
			respond(c, 200, v, err)
		}
	})
	a.PUT("/templates/:id", structs, func(c *gin.Context) {
		id, ok := pid(c, "id")
		var in payroll.TemplateInput
		if ok && bind(c, &in) {
			v, err := h.Payroll.UpdateTemplate(c.Request.Context(), actorOf(c), id, in)
			respond(c, 200, v, err)
		}
	})
	a.POST("/templates/:id/preview", structs, func(c *gin.Context) {
		id, ok := pid(c, "id")
		var in payroll.ApplyInput
		if ok && bind(c, &in) {
			v, err := h.Payroll.PreviewTemplate(c.Request.Context(), actorOf(c), id, in)
			respond(c, 200, v, err)
		}
	})
	a.POST("/templates/:id/apply", structs, func(c *gin.Context) {
		id, ok := pid(c, "id")
		var in payroll.ApplyInput
		if ok && bind(c, &in) {
			v, err := h.Payroll.ApplyTemplate(c.Request.Context(), actorOf(c), id, in)
			respond(c, 201, v, err)
		}
	})
	a.GET("/templates/:id/applications", readStruct, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := h.Payroll.TemplateApplications(c.Request.Context(), actorOf(c), id)
			respond(c, 200, gin.H{"items": v}, err)
		}
	})

	a.GET("/employees/:id/profile", readStruct, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := h.Payroll.GetProfile(c.Request.Context(), actorOf(c), id)
			respond(c, 200, v, err)
		}
	})
	a.PUT("/employees/:id/profile", structs, func(c *gin.Context) {
		id, ok := pid(c, "id")
		var in payroll.ProfileInput
		if ok && bind(c, &in) {
			v, err := h.Payroll.PutProfile(c.Request.Context(), actorOf(c), id, in)
			respond(c, 200, v, err)
		}
	})

	a.GET("/tds-declarations", verify, func(c *gin.Context) {
		v, err := h.Payroll.ListDeclarations(c.Request.Context(), actorOf(c), c.Query("status"), c.Query("financial_year"))
		respond(c, 200, gin.H{"items": v}, err)
	})
	a.GET("/tds-declarations/:id", verify, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := h.Payroll.DeclarationDetail(c.Request.Context(), actorOf(c), id)
			respond(c, 200, v, err)
		}
	})
	a.POST("/tds-declarations/:id/lines/:section/review", verify, func(c *gin.Context) {
		id, ok := pid(c, "id")
		var in payroll.ReviewInput
		if ok && bind(c, &in) {
			v, err := h.Payroll.ReviewDeclLine(c.Request.Context(), actorOf(c), id, c.Param("section"), in)
			respond(c, 200, v, err)
		}
	})
	a.GET("/tds-proofs/:id", verify, func(c *gin.Context) { h.serveProof(c, false) })
	a.GET("/tds-proof-settings", verify, func(c *gin.Context) {
		v, err := h.Payroll.GetProofSettings(c.Request.Context(), actorOf(c), c.Query("financial_year"))
		respond(c, 200, v, err)
	})
	a.PUT("/tds-proof-settings", verify, func(c *gin.Context) {
		var in payroll.ProofSettings
		if bind(c, &in) {
			v, err := h.Payroll.PutProofSettings(c.Request.Context(), actorOf(c), in)
			respond(c, 200, v, err)
		}
	})
	a.POST("/tds-declarations/:id/verify", verify, func(c *gin.Context) {
		id, ok := pid(c, "id")
		var in payroll.VerifyInput
		if ok && bind(c, &in) {
			v, err := h.Payroll.VerifyDeclaration(c.Request.Context(), actorOf(c), id, in)
			respond(c, 200, v, err)
		}
	})
}

// selfServiceRoutes mounts the employee's own structure, payslips and tax declaration.
func (h *Handlers) selfServiceRoutes(rg *gin.RouterGroup, mw *middleware.Auth) {
	e := rg.Group("/payroll", mw.Authenticate(false), mw.Require("payroll.self.view"))
	e.GET("/my-profile", func(c *gin.Context) {
		v, err := h.Payroll.MyProfile(c.Request.Context(), actorOf(c))
		respond(c, 200, v, err)
	})
	e.GET("/my-structure", func(c *gin.Context) {
		v, err := h.Payroll.MyStructure(c.Request.Context(), actorOf(c))
		respond(c, 200, v, err)
	})
	e.GET("/my-tax-declaration", func(c *gin.Context) {
		v, err := h.Payroll.MyTaxDeclaration(c.Request.Context(), actorOf(c), c.Query("financial_year"))
		respond(c, 200, v, err)
	})
	e.POST("/my-tax-declaration", func(c *gin.Context) {
		var in payroll.DeclInput
		if bind(c, &in) {
			v, err := h.Payroll.SubmitTaxDeclaration(c.Request.Context(), actorOf(c), in)
			respond(c, 200, v, err)
		}
	})
	e.POST("/my-tax-declaration/proofs", func(c *gin.Context) {
		fh, err := c.FormFile("file")
		if err != nil {
			respond(c, 0, nil, domerr.Validation(map[string]string{"file": "choose a file under 5 MB"}))
			return
		}
		f, err := fh.Open()
		if err != nil {
			respond(c, 0, nil, err)
			return
		}
		defer f.Close()
		v, err := h.Payroll.UploadProof(c.Request.Context(), actorOf(c), c.PostForm("financial_year"), c.PostForm("section"), fh.Filename, f, fh.Size)
		respond(c, 201, v, err)
	})
	e.GET("/my-tax-declaration/proofs/:id", func(c *gin.Context) { h.serveProof(c, true) })
	e.DELETE("/my-tax-declaration/proofs/:id", func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			err := h.Payroll.RemoveProof(c.Request.Context(), actorOf(c), id)
			respond(c, 200, gin.H{"removed": true}, err)
		}
	})
	e.GET("/my-payslips", func(c *gin.Context) {
		v, err := h.Payroll.MyPayslips(c.Request.Context(), actorOf(c))
		respond(c, 200, gin.H{"items": v}, err)
	})
	e.GET("/my-payslips/:id", func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := h.Payroll.MyPayslip(c.Request.Context(), actorOf(c), id)
			respond(c, 200, v, err)
		}
	})
	// payment history, and the receipt of a missed-salary payout made off-cycle
	e.GET("/my-payments", func(c *gin.Context) {
		v, err := h.Payroll.MyPayments(c.Request.Context(), actorOf(c))
		respond(c, 200, gin.H{"items": v}, err)
	})
	e.GET("/my-retro-adjustments/:id/pdf", func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			b, name, err := h.Payroll.MyRetroReceiptPDF(c.Request.Context(), actorOf(c), id)
			servePDF(c, name, b, err)
		}
	})
	e.GET("/my-payslips/:id/pdf", func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := h.Payroll.MyPayslipPDF(c.Request.Context(), actorOf(c), id)
			respond(c, 200, v, err)
		}
	})
}

// serveProof sends the bytes of a tax proof; own restricts it to the caller's files.
func (h *Handlers) serveProof(c *gin.Context, own bool) {
	id, ok := pid(c, "id")
	if !ok {
		return
	}
	f, err := h.Payroll.ProofContent(c.Request.Context(), actorOf(c), id, own)
	if err != nil {
		respond(c, 0, nil, err)
		return
	}
	c.Header("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": f.FileName}))
	c.Header("Cache-Control", "private, no-store")
	c.Data(200, f.ContentType, f.Data)
}

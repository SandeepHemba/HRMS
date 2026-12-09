package httptransport

import (
	"github.com/gin-gonic/gin"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// setupRoutes mounts payroll settings, salary heads, statutory configuration and tax slabs.
func (h *Handlers) setupRoutes(rg *gin.RouterGroup, mw *middleware.Auth) {
	a := rg.Group("/admin/payroll", mw.Authenticate(false))
	settings, heads := mw.Require("payroll.settings.manage"), mw.Require("payroll.heads.manage")
	anyAdmin := mw.RequireAny("payroll.settings.manage", "payroll.heads.manage", "payroll.structures.manage", "payroll.runs.process")

	a.GET("/settings", anyAdmin, func(c *gin.Context) {
		v, err := h.Payroll.ListSettings(c.Request.Context(), actorOf(c))
		respond(c, 200, gin.H{"items": v}, err)
	})
	a.PUT("/settings", settings, func(c *gin.Context) {
		var in payroll.SettingsInput
		if bind(c, &in) {
			v, err := h.Payroll.PutSettings(c.Request.Context(), actorOf(c), in)
			respond(c, 200, v, err)
		}
	})

	a.GET("/heads", anyAdmin, func(c *gin.Context) {
		v, err := h.Payroll.ListHeads(c.Request.Context(), actorOf(c))
		respond(c, 200, gin.H{"items": v}, err)
	})
	a.POST("/heads", heads, func(c *gin.Context) {
		var in payroll.HeadInput
		if bind(c, &in) {
			v, err := h.Payroll.CreateHead(c.Request.Context(), actorOf(c), in)
			respond(c, 201, v, err)
		}
	})
	a.POST("/heads/validate-formula", heads, func(c *gin.Context) {
		var in payroll.FormulaCheck
		if bind(c, &in) {
			v, err := h.Payroll.ValidateFormula(c.Request.Context(), actorOf(c), in)
			respond(c, 200, v, err)
		}
	})
	a.PUT("/heads/:id", heads, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		var in payroll.HeadInput
		if bind(c, &in) {
			v, err := h.Payroll.UpdateHead(c.Request.Context(), actorOf(c), id, in)
			respond(c, 200, v, err)
		}
	})
	a.DELETE("/heads/:id", heads, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			deact, err := h.Payroll.DeleteHead(c.Request.Context(), actorOf(c), id)
			respond(c, 200, gin.H{"deleted": !deact, "deactivated": deact}, err)
		}
	})

	a.GET("/statutory", anyAdmin, func(c *gin.Context) {
		v, err := h.Payroll.ListStatutory(c.Request.Context(), actorOf(c), c.Query("config_type"), c.Query("state_code"))
		respond(c, 200, gin.H{"items": v}, err)
	})
	a.POST("/statutory", settings, func(c *gin.Context) {
		var in payroll.StatInput
		if bind(c, &in) {
			v, err := h.Payroll.CreateStatutory(c.Request.Context(), actorOf(c), in)
			respond(c, 201, v, err)
		}
	})
	a.PUT("/statutory/:id", settings, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		var in payroll.StatInput
		if bind(c, &in) {
			v, err := h.Payroll.UpdateStatutory(c.Request.Context(), actorOf(c), id, in)
			respond(c, 200, v, err)
		}
	})

	a.GET("/tax-slabs", anyAdmin, func(c *gin.Context) {
		v, err := h.Payroll.ListTax(c.Request.Context(), actorOf(c), c.Query("financial_year"))
		respond(c, 200, v, err)
	})
	a.POST("/tax-slabs", settings, func(c *gin.Context) {
		var in payroll.SlabInput
		if bind(c, &in) {
			v, err := h.Payroll.CreateSlab(c.Request.Context(), actorOf(c), in)
			respond(c, 201, v, err)
		}
	})
	a.PUT("/tax-slabs/:id", settings, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		var in payroll.SlabInput
		if bind(c, &in) {
			v, err := h.Payroll.UpdateSlab(c.Request.Context(), actorOf(c), id, in)
			respond(c, 200, v, err)
		}
	})
	a.PUT("/tax-params", settings, func(c *gin.Context) {
		var in payroll.ParamsView
		if bind(c, &in) {
			v, err := h.Payroll.PutParams(c.Request.Context(), actorOf(c), in)
			respond(c, 200, v, err)
		}
	})
}

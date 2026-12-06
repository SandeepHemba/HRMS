package payroll

import (
	"context"

	"github.com/gin-gonic/gin"

	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// FnfRoutes wires full-and-final settlement (admin only).
func (h *Handler) FnfRoutes(rg *gin.RouterGroup, mw *middleware.Auth) {
	s := h.Svc
	a := rg.Group("/admin/fnf", mw.Authenticate(false), mw.Require("fnf.manage"))
	ctx := func(c *gin.Context) context.Context { return c.Request.Context() }

	a.GET("", func(c *gin.Context) {
		page, size, err := httpx.PageParams(c)
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		v, err := s.ListFnf(ctx(c), h.ctxP(c), c.Query("status"), page, size)
		respond(c, 200, gin.H{"items": v}, err)
	})
	a.POST("", func(c *gin.Context) {
		if in, ok := bindJSON[FnfInput](c); ok {
			v, err := s.CreateFnf(ctx(c), h.ctxP(c), in)
			respond(c, 201, v, err)
		}
	})
	a.GET("/notice-policies", func(c *gin.Context) {
		v, err := s.ListNoticePolicies(ctx(c), h.ctxP(c))
		respond(c, 200, gin.H{"items": v}, err)
	})
	a.PUT("/notice-policies/:id", func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[NoticePolicyInput](c); ok {
			v, err := s.SetNoticePolicy(ctx(c), h.ctxP(c), id, in)
			respond(c, 200, v, err)
		}
	})
	a.GET("/encashment-rules", func(c *gin.Context) {
		v, err := s.ListEncashmentRules(ctx(c), h.ctxP(c))
		respond(c, 200, gin.H{"items": v}, err)
	})
	a.PUT("/encashment-rules/:id", func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[EncashmentRuleInput](c); ok {
			v, err := s.SetEncashmentRule(ctx(c), h.ctxP(c), id, in)
			respond(c, 200, v, err)
		}
	})
	a.GET("/:id", func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := s.GetFnf(ctx(c), h.ctxP(c), id)
			respond(c, 200, v, err)
		}
	})
	a.PUT("/:id", func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[FnfInput](c); ok {
			v, err := s.RecalculateFnf(ctx(c), h.ctxP(c), id, in)
			respond(c, 200, v, err)
		}
	})
	a.POST("/:id/approve", func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := s.ApproveFnf(ctx(c), h.ctxP(c), id)
			respond(c, 200, v, err)
		}
	})
	a.POST("/:id/settle", func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := s.SettleFnf(ctx(c), h.ctxP(c), id)
			respond(c, 200, v, err)
		}
	})
	a.GET("/:id/pdf", func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			u, exp, err := s.FnfPDFURL(ctx(c), h.ctxP(c), id)
			respond(c, 200, gin.H{"url": u, "expires_at": exp}, err)
		}
	})
}

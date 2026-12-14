package httptransport

import (
	"bytes"
	"encoding/csv"

	"github.com/gin-gonic/gin"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/finance"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// fnfRoutes mounts full-and-final settlement and its masters (admin only).
func (h *Handlers) fnfRoutes(rg *gin.RouterGroup, mw *middleware.Auth) {
	s := h.Finance
	a := rg.Group("/admin/fnf", mw.Authenticate(false), mw.Require("fnf.manage"))

	a.GET("", func(c *gin.Context) {
		page, size, err := httpx.PageParams(c)
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		v, err := s.ListFnf(c.Request.Context(), actorOf(c), c.Query("status"), page, size)
		respond(c, 200, gin.H{"items": v}, err)
	})
	a.POST("", func(c *gin.Context) {
		if in, ok := bindJSON[finance.FnfInput](c); ok {
			v, err := s.CreateFnf(c.Request.Context(), actorOf(c), in)
			respond(c, 201, v, err)
		}
	})
	a.GET("/candidates", func(c *gin.Context) {
		v, err := s.FnfCandidates(c.Request.Context(), actorOf(c))
		respond(c, 200, gin.H{"items": v}, err)
	})
	a.POST("/preview", func(c *gin.Context) {
		if in, ok := bindJSON[finance.FnfInput](c); ok {
			v, err := s.PreviewFnf(c.Request.Context(), actorOf(c), in)
			respond(c, 200, v, err)
		}
	})
	a.GET("/notice-policies", func(c *gin.Context) {
		v, err := s.ListNoticePolicies(c.Request.Context(), actorOf(c))
		respond(c, 200, gin.H{"items": v}, err)
	})
	a.PUT("/notice-policies/:id", func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[finance.NoticePolicyInput](c); ok {
			v, err := s.SetNoticePolicy(c.Request.Context(), actorOf(c), id, in)
			respond(c, 200, v, err)
		}
	})
	a.GET("/encashment-rules", func(c *gin.Context) {
		v, err := s.ListEncashmentRules(c.Request.Context(), actorOf(c))
		respond(c, 200, gin.H{"items": v}, err)
	})
	a.PUT("/encashment-rules/:id", func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[finance.EncashmentRuleInput](c); ok {
			v, err := s.SetEncashmentRule(c.Request.Context(), actorOf(c), id, in)
			respond(c, 200, v, err)
		}
	})
	a.GET("/:id", func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := s.GetFnf(c.Request.Context(), actorOf(c), id)
			respond(c, 200, v, err)
		}
	})
	a.PUT("/:id", func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[finance.FnfInput](c); ok {
			v, err := s.RecalculateFnf(c.Request.Context(), actorOf(c), id, in)
			respond(c, 200, v, err)
		}
	})
	a.DELETE("/:id", func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			err := s.DeleteFnf(c.Request.Context(), actorOf(c), id)
			respond(c, 200, gin.H{"deleted": true}, err)
		}
	})
	a.POST("/:id/reopen", func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := s.ReopenFnf(c.Request.Context(), actorOf(c), id)
			respond(c, 200, v, err)
		}
	})
	a.POST("/:id/process", func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := s.ProcessFnf(c.Request.Context(), actorOf(c), id)
			respond(c, 200, v, err)
		}
	})
	a.POST("/:id/lock", func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := s.LockFnf(c.Request.Context(), actorOf(c), id)
			respond(c, 200, v, err)
		}
	})
	a.POST("/:id/pay", func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[finance.FnfPayInput](c); ok {
			v, err := s.PayFnf(c.Request.Context(), actorOf(c), id, in)
			respond(c, 200, v, err)
		}
	})
	a.GET("/:id/csv", func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		name, rows, err := s.FnfCSV(c.Request.Context(), actorOf(c), id)
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		var b bytes.Buffer
		if err := csv.NewWriter(&b).WriteAll(rows); err != nil {
			httpx.Fail(c, err)
			return
		}
		c.Header("Content-Disposition", `attachment; filename="`+name+`"`)
		c.Data(200, "text/csv; charset=utf-8", b.Bytes())
	})
	a.GET("/:id/pdf", func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			u, exp, err := s.FnfPDFURL(c.Request.Context(), actorOf(c), id)
			respond(c, 200, gin.H{"url": u, "expires_at": exp}, err)
		}
	})
}

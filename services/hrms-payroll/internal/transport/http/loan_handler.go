package httptransport

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/finance"
)

// loanRoutes mounts loan and salary-advance types, applications, approvals, disbursement and
// repayment management.
func (h *Handlers) loanRoutes(g financeGroups) {
	s := h.Finance

	// ---- admin ----
	a := g.admin
	a.GET("/loan-heads", g.anyAdmin, func(c *gin.Context) { v, err := s.ListLoanHeads(c.Request.Context(), actorOf(c)); items(c, v, err) })
	a.POST("/loan-heads", g.heads, func(c *gin.Context) {
		if in, ok := bindJSON[finance.LoanHeadInput](c); ok {
			v, err := s.SaveLoanHead(c.Request.Context(), actorOf(c), nil, in)
			respond(c, 201, v, err)
		}
	})
	a.PUT("/loan-heads/:id", g.heads, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[finance.LoanHeadInput](c); ok {
			v, err := s.SaveLoanHead(c.Request.Context(), actorOf(c), &id, in)
			respond(c, 200, v, err)
		}
	})
	a.GET("/loans", g.loans, func(c *gin.Context) {
		v, err := s.ListLoans(c.Request.Context(), actorOf(c), "admin", c.Query("status"))
		items(c, v, err)
	})
	a.GET("/loans/:id", g.loans, h.getLoan)
	a.POST("/loans/:id/decide", g.loans, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[finance.AdminLoanDecision](c); ok {
			v, err := s.AdminDecideLoan(c.Request.Context(), actorOf(c), id, in)
			respond(c, 200, v, err)
		}
	})
	a.POST("/loans/:id/disburse", g.loans, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[finance.DisburseInput](c); ok {
			v, err := s.DisburseLoan(c.Request.Context(), actorOf(c), id, in)
			respond(c, 200, v, err)
		}
	})
	a.POST("/loans/:id/installments/:no/skip", g.loans, func(c *gin.Context) {
		id, ok := pid(c, "id")
		no, e := strconv.Atoi(c.Param("no"))
		if !ok || e != nil {
			notFound(c)
			return
		}
		if in, ok := bindJSON[finance.SkipInput](c); ok {
			v, err := s.SkipInstallment(c.Request.Context(), actorOf(c), id, no, in)
			respond(c, 200, v, err)
		}
	})
	a.POST("/loans/:id/prepay", g.loans, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[finance.PrepayInput](c); ok {
			v, err := s.Prepay(c.Request.Context(), actorOf(c), id, in)
			respond(c, 200, v, err)
		}
	})

	// ---- supervisor: direct reports only ----
	t := g.team
	t.GET("/loans", func(c *gin.Context) {
		v, err := s.ListLoans(c.Request.Context(), actorOf(c), "team", c.Query("status"))
		items(c, v, err)
	})
	t.GET("/loans/:id", h.getLoan)
	t.POST("/loans/:id/review", func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[finance.ReviewIn](c); ok {
			v, err := s.SupervisorReviewLoan(c.Request.Context(), actorOf(c), id, in)
			respond(c, 200, v, err)
		}
	})

	// ---- self service ----
	e := g.self
	e.GET("/loan-heads", func(c *gin.Context) { v, err := s.ListLoanHeads(c.Request.Context(), actorOf(c)); items(c, v, err) })
	e.GET("/my-loans", func(c *gin.Context) {
		v, err := s.ListLoans(c.Request.Context(), actorOf(c), "mine", c.Query("status"))
		items(c, v, err)
	})
	e.GET("/my-loans/:id", h.getLoan)
	e.POST("/my-loans", func(c *gin.Context) {
		if in, ok := bindJSON[finance.ApplyInput](c); ok {
			v, err := s.ApplyLoan(c.Request.Context(), actorOf(c), in)
			respond(c, 201, v, err)
		}
	})
}

func (h *Handlers) getLoan(c *gin.Context) {
	if id, ok := pid(c, "id"); ok {
		v, err := h.Finance.GetLoan(c.Request.Context(), actorOf(c), id)
		respond(c, 200, v, err)
	}
}

package payroll

import (
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

func bindJSON[T any](c *gin.Context) (T, bool) {
	var in T
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return in, false
	}
	return in, true
}

// FinanceRoutes wires loans, advances and expense claims. Three audiences share the same services:
// admins act on everyone, supervisors on their direct reports, employees on their own records.
func (h *Handler) FinanceRoutes(rg *gin.RouterGroup, mw *middleware.Auth) {
	s := h.Svc
	items := func(c *gin.Context, v any, err error) { respond(c, 200, gin.H{"items": v}, err) }

	// ---- admin ----
	a := rg.Group("/admin/finance", mw.Authenticate(false))
	heads := mw.Require("finance.heads.manage")
	loans := mw.Require("finance.loans.approve")
	exp := mw.Require("finance.expenses.approve")
	anyAdmin := mw.RequireAny("finance.heads.manage", "finance.loans.approve", "finance.expenses.approve")

	a.GET("/loan-heads", anyAdmin, func(c *gin.Context) { v, err := s.ListLoanHeads(c.Request.Context(), h.ctxP(c)); items(c, v, err) })
	a.POST("/loan-heads", heads, func(c *gin.Context) {
		if in, ok := bindJSON[LoanHeadInput](c); ok {
			v, err := s.SaveLoanHead(c.Request.Context(), h.ctxP(c), nil, in)
			respond(c, 201, v, err)
		}
	})
	a.PUT("/loan-heads/:id", heads, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[LoanHeadInput](c); ok {
			v, err := s.SaveLoanHead(c.Request.Context(), h.ctxP(c), &id, in)
			respond(c, 200, v, err)
		}
	})
	a.GET("/expense-heads", anyAdmin, func(c *gin.Context) { v, err := s.ListExpenseHeads(c.Request.Context(), h.ctxP(c)); items(c, v, err) })
	a.POST("/expense-heads", heads, func(c *gin.Context) {
		if in, ok := bindJSON[ExpenseHeadInput](c); ok {
			v, err := s.SaveExpenseHead(c.Request.Context(), h.ctxP(c), nil, in)
			respond(c, 201, v, err)
		}
	})
	a.PUT("/expense-heads/:id", heads, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[ExpenseHeadInput](c); ok {
			v, err := s.SaveExpenseHead(c.Request.Context(), h.ctxP(c), &id, in)
			respond(c, 200, v, err)
		}
	})

	a.GET("/loans", loans, func(c *gin.Context) {
		v, err := s.ListLoans(c.Request.Context(), h.ctxP(c), "admin", c.Query("status"))
		items(c, v, err)
	})
	a.GET("/loans/:id", loans, h.getLoan)
	a.POST("/loans/:id/decide", loans, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[AdminLoanDecision](c); ok {
			v, err := s.AdminDecideLoan(c.Request.Context(), h.ctxP(c), id, in)
			respond(c, 200, v, err)
		}
	})
	a.POST("/loans/:id/disburse", loans, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[DisburseInput](c); ok {
			v, err := s.DisburseLoan(c.Request.Context(), h.ctxP(c), id, in)
			respond(c, 200, v, err)
		}
	})
	a.POST("/loans/:id/installments/:no/skip", loans, func(c *gin.Context) {
		id, ok := pid(c, "id")
		no, e := strconv.Atoi(c.Param("no"))
		if !ok || e != nil {
			httpx.Fail(c, httpx.NotFound("not found"))
			return
		}
		if in, ok := bindJSON[SkipInput](c); ok {
			v, err := s.SkipInstallment(c.Request.Context(), h.ctxP(c), id, no, in)
			respond(c, 200, v, err)
		}
	})
	a.POST("/loans/:id/prepay", loans, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[PrepayInput](c); ok {
			v, err := s.Prepay(c.Request.Context(), h.ctxP(c), id, in)
			respond(c, 200, v, err)
		}
	})

	a.GET("/program-advances", exp, func(c *gin.Context) {
		v, err := s.ListAdvances(c.Request.Context(), h.ctxP(c), "admin", c.Query("status"))
		items(c, v, err)
	})
	a.POST("/program-advances/:id/decide", exp, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[AdvanceDecision](c); ok {
			v, err := s.AdminDecideAdvance(c.Request.Context(), h.ctxP(c), id, in)
			respond(c, 200, v, err)
		}
	})
	a.POST("/program-advances/:id/settle", exp, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[SettleInput](c); ok {
			v, err := s.SettleAdvance(c.Request.Context(), h.ctxP(c), id, in)
			respond(c, 200, v, err)
		}
	})
	a.GET("/expense-claims", exp, func(c *gin.Context) {
		v, err := s.ListClaims(c.Request.Context(), h.ctxP(c), "admin", c.Query("status"))
		items(c, v, err)
	})
	a.GET("/expense-claims/:id", exp, h.getClaim)
	a.POST("/expense-claims/:id/decide", exp, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[ClaimReview](c); ok {
			v, err := s.AdminDecideClaim(c.Request.Context(), h.ctxP(c), id, in)
			respond(c, 200, v, err)
		}
	})
	a.POST("/expense-claims/:id/reimburse", exp, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[ReimburseInput](c); ok {
			v, err := s.MarkReimbursed(c.Request.Context(), h.ctxP(c), id, in)
			respond(c, 200, v, err)
		}
	})
	a.GET("/receipts/:id", exp, h.receipt)

	// ---- supervisor: direct reports only ----
	t := rg.Group("/finance/team", mw.Authenticate(false), mw.Require("finance.team.review"))
	t.GET("/loans", func(c *gin.Context) {
		v, err := s.ListLoans(c.Request.Context(), h.ctxP(c), "team", c.Query("status"))
		items(c, v, err)
	})
	t.GET("/loans/:id", h.getLoan)
	t.POST("/loans/:id/review", func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[ReviewIn](c); ok {
			v, err := s.SupervisorReviewLoan(c.Request.Context(), h.ctxP(c), id, in)
			respond(c, 200, v, err)
		}
	})
	t.GET("/program-advances", func(c *gin.Context) {
		v, err := s.ListAdvances(c.Request.Context(), h.ctxP(c), "team", c.Query("status"))
		items(c, v, err)
	})
	t.POST("/program-advances/:id/review", func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[ReviewIn](c); ok {
			v, err := s.SupervisorReviewAdvance(c.Request.Context(), h.ctxP(c), id, in)
			respond(c, 200, v, err)
		}
	})
	t.GET("/expense-claims", func(c *gin.Context) {
		v, err := s.ListClaims(c.Request.Context(), h.ctxP(c), "team", c.Query("status"))
		items(c, v, err)
	})
	t.GET("/expense-claims/:id", h.getClaim)
	t.POST("/expense-claims/:id/review", func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[ClaimReview](c); ok {
			v, err := s.SupervisorReviewClaim(c.Request.Context(), h.ctxP(c), id, in)
			respond(c, 200, v, err)
		}
	})
	t.GET("/receipts/:id", h.receipt)

	// ---- self service ----
	e := rg.Group("/finance", mw.Authenticate(false), mw.Require("finance.self"))
	e.GET("/loan-heads", func(c *gin.Context) { v, err := s.ListLoanHeads(c.Request.Context(), h.ctxP(c)); items(c, v, err) })
	e.GET("/expense-heads", func(c *gin.Context) { v, err := s.ListExpenseHeads(c.Request.Context(), h.ctxP(c)); items(c, v, err) })
	e.GET("/my-loans", func(c *gin.Context) {
		v, err := s.ListLoans(c.Request.Context(), h.ctxP(c), "mine", c.Query("status"))
		items(c, v, err)
	})
	e.GET("/my-loans/:id", h.getLoan)
	e.POST("/my-loans", func(c *gin.Context) {
		if in, ok := bindJSON[ApplyInput](c); ok {
			v, err := s.ApplyLoan(c.Request.Context(), h.ctxP(c), in)
			respond(c, 201, v, err)
		}
	})
	e.GET("/my-advances", func(c *gin.Context) {
		v, err := s.ListAdvances(c.Request.Context(), h.ctxP(c), "mine", c.Query("status"))
		items(c, v, err)
	})
	e.POST("/my-advances", func(c *gin.Context) {
		if in, ok := bindJSON[AdvanceInput](c); ok {
			v, err := s.RequestAdvance(c.Request.Context(), h.ctxP(c), in)
			respond(c, 201, v, err)
		}
	})
	e.GET("/my-claims", func(c *gin.Context) {
		v, err := s.ListClaims(c.Request.Context(), h.ctxP(c), "mine", c.Query("status"))
		items(c, v, err)
	})
	e.GET("/my-claims/:id", h.getClaim)
	e.POST("/my-claims", func(c *gin.Context) {
		if in, ok := bindJSON[ClaimInput](c); ok {
			v, err := s.CreateClaim(c.Request.Context(), h.ctxP(c), in)
			respond(c, 201, v, err)
		}
	})
	e.POST("/my-claims/:id/submit", func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		v, err := s.SubmitClaim(c.Request.Context(), h.ctxP(c), id)
		respond(c, 200, v, err)
	})
	e.POST("/my-claims/:id/lines/:line/receipt", func(c *gin.Context) {
		id, ok := pid(c, "id")
		line, ok2 := pid(c, "line")
		if !ok || !ok2 {
			return
		}
		fh, err := c.FormFile("file")
		if err != nil {
			httpx.Fail(c, httpx.Validation(map[string]string{"file": "attach the receipt as form field \"file\""}))
			return
		}
		f, err := fh.Open()
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		defer f.Close()
		v, err := s.UploadReceipt(c.Request.Context(), h.ctxP(c), id, line, fh.Filename, f, fh.Size)
		respond(c, 201, v, err)
	})
	e.GET("/receipts/:id", h.receipt)
}

func (h *Handler) getLoan(c *gin.Context) {
	id, ok := pid(c, "id")
	if !ok {
		return
	}
	v, err := h.Svc.GetLoan(c.Request.Context(), h.ctxP(c), id)
	respond(c, 200, v, err)
}

func (h *Handler) getClaim(c *gin.Context) {
	id, ok := pid(c, "id")
	if !ok {
		return
	}
	v, err := h.Svc.GetClaim(c.Request.Context(), h.ctxP(c), id)
	respond(c, 200, v, err)
}

func (h *Handler) receipt(c *gin.Context) {
	id, ok := pid(c, "id")
	if !ok {
		return
	}
	v, err := h.Svc.ReceiptURL(c.Request.Context(), h.ctxP(c), id)
	respond(c, 200, v, err)
}

var _ = uuid.Nil

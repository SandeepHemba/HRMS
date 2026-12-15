package httptransport

import (
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/finance"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/httpx"
)

// expenseRoutes mounts expense types, program advances, expense claims and receipts.
func (h *Handlers) expenseRoutes(g financeGroups) {
	s := h.Finance

	// ---- admin ----
	a := g.admin
	a.GET("/expense-heads", g.anyAdmin, func(c *gin.Context) { v, err := s.ListExpenseHeads(c.Request.Context(), actorOf(c)); items(c, v, err) })
	a.POST("/expense-heads", g.heads, func(c *gin.Context) {
		if in, ok := bindJSON[finance.ExpenseHeadInput](c); ok {
			v, err := s.SaveExpenseHead(c.Request.Context(), actorOf(c), nil, in)
			respond(c, 201, v, err)
		}
	})
	a.PUT("/expense-heads/:id", g.heads, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[finance.ExpenseHeadInput](c); ok {
			v, err := s.SaveExpenseHead(c.Request.Context(), actorOf(c), &id, in)
			respond(c, 200, v, err)
		}
	})
	a.GET("/program-advances", g.expenses, func(c *gin.Context) {
		v, err := s.ListAdvances(c.Request.Context(), actorOf(c), "admin", c.Query("status"), queryProject(c))
		items(c, v, err)
	})
	a.POST("/program-advances/:id/decide", g.expenses, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[finance.AdvanceDecision](c); ok {
			v, err := s.AdminDecideAdvance(c.Request.Context(), actorOf(c), id, in)
			respond(c, 200, v, err)
		}
	})
	a.POST("/program-advances/:id/settle", g.expenses, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[finance.SettleInput](c); ok {
			v, err := s.SettleAdvance(c.Request.Context(), actorOf(c), id, in)
			respond(c, 200, v, err)
		}
	})
	a.GET("/expense-claims", g.expenses, func(c *gin.Context) {
		v, err := s.ListClaims(c.Request.Context(), actorOf(c), "admin", c.Query("status"), queryProject(c))
		items(c, v, err)
	})
	a.GET("/expense-claims/:id", g.expenses, h.getClaim)
	a.POST("/expense-claims/:id/decide", g.expenses, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[finance.ClaimReview](c); ok {
			v, err := s.AdminDecideClaim(c.Request.Context(), actorOf(c), id, in)
			respond(c, 200, v, err)
		}
	})
	a.POST("/expense-claims/:id/reimburse", g.expenses, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[finance.ReimburseInput](c); ok {
			v, err := s.MarkReimbursed(c.Request.Context(), actorOf(c), id, in)
			respond(c, 200, v, err)
		}
	})
	a.GET("/receipts/:id", g.expenses, h.receipt)

	// ---- supervisor: direct reports only ----
	t := g.team
	t.GET("/program-advances", func(c *gin.Context) {
		v, err := s.ListAdvances(c.Request.Context(), actorOf(c), "team", c.Query("status"), queryProject(c))
		items(c, v, err)
	})
	t.POST("/program-advances/:id/review", func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[finance.ReviewIn](c); ok {
			v, err := s.SupervisorReviewAdvance(c.Request.Context(), actorOf(c), id, in)
			respond(c, 200, v, err)
		}
	})
	t.GET("/expense-claims", func(c *gin.Context) {
		v, err := s.ListClaims(c.Request.Context(), actorOf(c), "team", c.Query("status"), queryProject(c))
		items(c, v, err)
	})
	t.GET("/expense-claims/:id", h.getClaim)
	t.POST("/expense-claims/:id/review", func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if in, ok := bindJSON[finance.ClaimReview](c); ok {
			v, err := s.SupervisorReviewClaim(c.Request.Context(), actorOf(c), id, in)
			respond(c, 200, v, err)
		}
	})
	t.GET("/receipts/:id", h.receipt)

	// ---- self service ----
	e := g.self
	e.GET("/expense-heads", func(c *gin.Context) { v, err := s.ListExpenseHeads(c.Request.Context(), actorOf(c)); items(c, v, err) })
	e.GET("/my-advances", func(c *gin.Context) {
		v, err := s.ListAdvances(c.Request.Context(), actorOf(c), "mine", c.Query("status"), nil)
		items(c, v, err)
	})
	e.POST("/my-advances", func(c *gin.Context) {
		if in, ok := bindJSON[finance.AdvanceInput](c); ok {
			v, err := s.RequestAdvance(c.Request.Context(), actorOf(c), in)
			respond(c, 201, v, err)
		}
	})
	e.GET("/my-claims", func(c *gin.Context) {
		v, err := s.ListClaims(c.Request.Context(), actorOf(c), "mine", c.Query("status"), nil)
		items(c, v, err)
	})
	e.GET("/my-claims/:id", h.getClaim)
	e.POST("/my-claims", func(c *gin.Context) {
		if in, ok := bindJSON[finance.ClaimInput](c); ok {
			v, err := s.CreateClaim(c.Request.Context(), actorOf(c), in)
			respond(c, 201, v, err)
		}
	})
	e.POST("/my-claims/:id/submit", func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := s.SubmitClaim(c.Request.Context(), actorOf(c), id)
			respond(c, 200, v, err)
		}
	})
	e.POST("/my-claims/:id/lines/:line/receipt", func(c *gin.Context) {
		id, ok := pid(c, "id")
		line, ok2 := pid(c, "line")
		if !ok || !ok2 {
			return
		}
		fh, err := c.FormFile("file")
		if err != nil {
			httpx.Fail(c, domerr.Validation(map[string]string{"file": "attach the receipt as form field \"file\""}))
			return
		}
		f, err := fh.Open()
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		defer f.Close()
		v, err := s.UploadReceipt(c.Request.Context(), actorOf(c), id, line, fh.Filename, f, fh.Size)
		respond(c, 201, v, err)
	})
	e.GET("/receipts/:id", h.receipt)
}

func (h *Handlers) getClaim(c *gin.Context) {
	if id, ok := pid(c, "id"); ok {
		v, err := h.Finance.GetClaim(c.Request.Context(), actorOf(c), id)
		respond(c, 200, v, err)
	}
}

func (h *Handlers) receipt(c *gin.Context) {
	if id, ok := pid(c, "id"); ok {
		v, err := h.Finance.ReceiptURL(c.Request.Context(), actorOf(c), id)
		respond(c, 200, v, err)
	}
}

// queryProject reads the optional project_id filter; anything that is not a UUID is ignored (an unknown project lists nothing).
func queryProject(c *gin.Context) *uuid.UUID {
	id, err := uuid.Parse(c.Query("project_id"))
	if err != nil {
		return nil
	}
	return &id
}

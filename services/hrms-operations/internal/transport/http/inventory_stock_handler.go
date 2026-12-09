package httptransport

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/domain/inventory"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// stockRoutes mounts stock movements, entitlements, employee allocations and sizes.
func (h *Handlers) stockRoutes(a *gin.RouterGroup, mw *middleware.Auth) {
	manage, issue := mw.Require("inventory.manage"), mw.Require("inventory.issue")
	either := mw.RequireAny("inventory.manage", "inventory.issue")

	a.POST("/stock/receipts", manage, func(c *gin.Context) {
		var in inventory.ReceiptInput
		if bind(c, &in) {
			respond(c, http.StatusCreated, gin.H{"ok": true}, h.Inventory.Receive(c.Request.Context(), actorOf(c), in))
		}
	})
	a.POST("/stock/adjustments", manage, func(c *gin.Context) {
		var in inventory.AdjustInput
		if bind(c, &in) {
			respond(c, http.StatusCreated, gin.H{"ok": true}, h.Inventory.Adjust(c.Request.Context(), actorOf(c), in))
		}
	})
	a.GET("/stock", either, func(c *gin.Context) {
		store, ok := queryID(c, "store_id")
		item, ok2 := queryID(c, "item_id")
		if !ok || !ok2 {
			return
		}
		v, err := h.Inventory.Balances(c.Request.Context(), actorOf(c), store, item)
		items(c, v, err)
	})
	a.GET("/stock/ledger", either, func(c *gin.Context) {
		store, ok := queryID(c, "store_id")
		item, ok2 := queryID(c, "item_id")
		if !ok || !ok2 {
			return
		}
		v, err := h.Inventory.Ledger(c.Request.Context(), actorOf(c), store, item, c.Query("from"), c.Query("to"))
		items(c, v, err)
	})
	a.POST("/stock/write-offs", issue, func(c *gin.Context) {
		var in inventory.WriteOffInput
		if bind(c, &in) {
			v, err := h.Inventory.WriteOff(c.Request.Context(), actorOf(c), in)
			respond(c, http.StatusCreated, v, err)
		}
	})

	a.GET("/entitlements", either, func(c *gin.Context) {
		v, err := h.Inventory.ListEntitlements(c.Request.Context(), actorOf(c))
		items(c, v, err)
	})
	a.POST("/entitlements", manage, func(c *gin.Context) {
		var in inventory.EntitlementInput
		if bind(c, &in) {
			respond(c, http.StatusCreated, gin.H{"ok": true}, h.Inventory.SaveEntitlement(c.Request.Context(), actorOf(c), in))
		}
	})
	a.DELETE("/entitlements/:id", manage, func(c *gin.Context) {
		id, ok := pathID(c, "id")
		if !ok {
			return
		}
		if err := h.Inventory.DeleteEntitlement(c.Request.Context(), actorOf(c), id); err != nil {
			httpx.Fail(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	})

	a.GET("/allocations", either, func(c *gin.Context) {
		emp, ok := queryID(c, "employee_id")
		if !ok {
			return
		}
		v, err := h.Inventory.ListAllocations(c.Request.Context(), actorOf(c), emp, c.Query("status"), false)
		items(c, v, err)
	})
	a.POST("/allocations", issue, func(c *gin.Context) {
		var in inventory.IssueInput
		if bind(c, &in) {
			v, err := h.Inventory.Issue(c.Request.Context(), actorOf(c), in)
			respond(c, http.StatusCreated, v, err)
		}
	})
	a.POST("/allocations/:id/return", issue, func(c *gin.Context) {
		id, ok := pathID(c, "id")
		var in inventory.ReturnInput
		if ok && bind(c, &in) {
			v, err := h.Inventory.Return(c.Request.Context(), actorOf(c), id, in)
			respond(c, http.StatusOK, v, err)
		}
	})
	a.POST("/allocations/:id/damage-loss", issue, func(c *gin.Context) {
		id, ok := pathID(c, "id")
		var in inventory.DamageLossInput
		if ok && bind(c, &in) {
			v, err := h.Inventory.DamageLoss(c.Request.Context(), actorOf(c), id, in)
			respond(c, http.StatusOK, v, err)
		}
	})
	a.POST("/allocations/:id/exchange", issue, func(c *gin.Context) {
		id, ok := pathID(c, "id")
		var in inventory.ExchangeInput
		if ok && bind(c, &in) {
			v, err := h.Inventory.Exchange(c.Request.Context(), actorOf(c), id, in)
			respond(c, http.StatusCreated, v, err)
		}
	})

	a.GET("/employees/:id/sizes", either, func(c *gin.Context) {
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			items(c, nil, domerr.NotFound("not found"))
			return
		}
		v, err := h.Inventory.Sizes(c.Request.Context(), actorOf(c), &id)
		items(c, v, err)
	})
	a.PUT("/employees/:id/sizes", issue, func(c *gin.Context) {
		id, ok := pathID(c, "id")
		if !ok {
			return
		}
		var in sizesBody
		if bind(c, &in) {
			respond(c, http.StatusOK, gin.H{"ok": true}, h.Inventory.SaveSizes(c.Request.Context(), actorOf(c), &id, in.Sizes))
		}
	})
}

// sizesBody is the payload of the employee size-save endpoints.
type sizesBody struct {
	Sizes []inventory.SizeView `json:"sizes" binding:"required,dive"`
}

// replacementRoutes mounts replacement-request review and salary recoveries.
func (h *Handlers) replacementRoutes(a *gin.RouterGroup, mw *middleware.Auth) {
	vouchers, review := mw.Require("inventory.vouchers.manage"), mw.Require("inventory.requests.review")

	a.GET("/replacement-requests", mw.RequireAny("inventory.requests.review", "inventory.manage"), func(c *gin.Context) {
		v, err := h.Inventory.ListRequests(c.Request.Context(), actorOf(c), c.Query("status"), false)
		items(c, v, err)
	})
	decide := func(approve bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			id, ok := pathID(c, "id")
			var in inventory.ReviewInput
			if ok && bind(c, &in) {
				v, err := h.Inventory.Review(c.Request.Context(), actorOf(c), id, approve, in)
				respond(c, http.StatusOK, v, err)
			}
		}
	}
	a.POST("/replacement-requests/:id/approve", review, decide(true))
	a.POST("/replacement-requests/:id/reject", review, decide(false))

	a.GET("/recoveries", mw.RequireAny("inventory.vouchers.manage", "inventory.requests.review"), func(c *gin.Context) {
		emp, ok := queryID(c, "employee_id")
		if !ok {
			return
		}
		v, err := h.Inventory.ListRecoveries(c.Request.Context(), actorOf(c), c.Query("status"), emp, false)
		items(c, v, err)
	})
	a.POST("/recoveries/:id/waive", vouchers, func(c *gin.Context) {
		id, ok := pathID(c, "id")
		if !ok {
			return
		}
		var in struct {
			Reason string `json:"reason" binding:"required,max=200"`
		}
		if bind(c, &in) {
			respond(c, http.StatusOK, gin.H{"ok": true}, h.Inventory.Waive(c.Request.Context(), actorOf(c), id, in.Reason))
		}
	})
}

// selfServiceRoutes mounts the employee's own uniform allocations, sizes, replacement
// requests and recoveries.
func (h *Handlers) selfServiceRoutes(rg *gin.RouterGroup, mw *middleware.Auth) {
	e := rg.Group("/inventory", mw.Authenticate(false), mw.Require("inventory.self.view"))

	e.GET("/my-allocations", func(c *gin.Context) {
		v, err := h.Inventory.ListAllocations(c.Request.Context(), actorOf(c), nil, c.Query("status"), true)
		items(c, v, err)
	})
	e.GET("/my-sizes", func(c *gin.Context) {
		v, err := h.Inventory.Sizes(c.Request.Context(), actorOf(c), nil)
		items(c, v, err)
	})
	e.PUT("/my-sizes", func(c *gin.Context) {
		var in sizesBody
		if bind(c, &in) {
			respond(c, http.StatusOK, gin.H{"ok": true}, h.Inventory.SaveSizes(c.Request.Context(), actorOf(c), nil, in.Sizes))
		}
	})
	e.POST("/my-allocations/:id/confirm", func(c *gin.Context) {
		if id, ok := pathID(c, "id"); ok {
			v, err := h.Inventory.Confirm(c.Request.Context(), actorOf(c), id)
			respond(c, http.StatusOK, v, err)
		}
	})
	e.GET("/my-replacement-requests", func(c *gin.Context) {
		v, err := h.Inventory.ListRequests(c.Request.Context(), actorOf(c), c.Query("status"), true)
		items(c, v, err)
	})
	e.POST("/my-replacement-requests", func(c *gin.Context) {
		var in inventory.RequestInput
		if bind(c, &in) {
			v, err := h.Inventory.CreateRequest(c.Request.Context(), actorOf(c), in)
			respond(c, http.StatusCreated, v, err)
		}
	})
	e.GET("/my-recoveries", func(c *gin.Context) {
		v, err := h.Inventory.ListRecoveries(c.Request.Context(), actorOf(c), c.Query("status"), nil, true)
		items(c, v, err)
	})
}

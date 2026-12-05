package inventory

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

type Handler struct{ Svc *Service }

func pid(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpx.Fail(c, httpx.NotFound("not found"))
		return uuid.Nil, false
	}
	return id, true
}

func optUUID(c *gin.Context, name string) (*uuid.UUID, bool) {
	v := c.Query(name)
	if v == "" {
		return nil, true
	}
	id, err := uuid.Parse(v)
	if err != nil {
		httpx.Fail(c, httpx.Validation(map[string]string{name: "must be a valid id"}))
		return nil, false
	}
	return &id, true
}

func respond(c *gin.Context, status int, v any, err error) {
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(status, v)
}

func (h *Handler) Routes(rg *gin.RouterGroup, mw *middleware.Auth) {
	a := rg.Group("/admin/inventory", mw.Authenticate(false))
	manage, issue := mw.Require("inventory.manage"), mw.Require("inventory.issue")
	either := mw.RequireAny("inventory.manage", "inventory.issue")
	p := func(c *gin.Context) middleware.Principal { return middleware.PrincipalFrom(c) }

	list := func(f func(c *gin.Context) (any, error)) gin.HandlerFunc {
		return func(c *gin.Context) {
			v, err := f(c)
			respond(c, http.StatusOK, gin.H{"items": v}, err)
		}
	}
	a.GET("/groups", either, list(func(c *gin.Context) (any, error) { return h.Svc.ListGroups(c.Request.Context(), p(c)) }))
	a.GET("/items", either, list(func(c *gin.Context) (any, error) { return h.Svc.ListItems(c.Request.Context(), p(c)) }))
	a.GET("/stores", either, list(func(c *gin.Context) (any, error) { return h.Svc.ListStores(c.Request.Context(), p(c)) }))

	save := func(status int, id bool, in func() any, run func(c *gin.Context, id *uuid.UUID, in any) (any, error)) gin.HandlerFunc {
		return func(c *gin.Context) {
			var key *uuid.UUID
			if id {
				v, ok := pid(c)
				if !ok {
					return
				}
				key = &v
			}
			body := in()
			if err := httpx.Bind(c, body); err != nil {
				httpx.Fail(c, err)
				return
			}
			v, err := run(c, key, body)
			respond(c, status, v, err)
		}
	}
	grp := func() any { return &GroupInput{} }
	itm := func() any { return &ItemInput{} }
	sto := func() any { return &StoreInput{} }
	rg1 := func(c *gin.Context, id *uuid.UUID, in any) (any, error) {
		return h.Svc.SaveGroup(c.Request.Context(), p(c), id, *in.(*GroupInput))
	}
	ri1 := func(c *gin.Context, id *uuid.UUID, in any) (any, error) {
		return h.Svc.SaveItem(c.Request.Context(), p(c), id, *in.(*ItemInput))
	}
	rs1 := func(c *gin.Context, id *uuid.UUID, in any) (any, error) {
		return h.Svc.SaveStore(c.Request.Context(), p(c), id, *in.(*StoreInput))
	}
	a.POST("/groups", manage, save(201, false, grp, rg1))
	a.PUT("/groups/:id", manage, save(200, true, grp, rg1))
	a.POST("/items", manage, save(201, false, itm, ri1))
	a.PUT("/items/:id", manage, save(200, true, itm, ri1))
	a.POST("/stores", manage, save(201, false, sto, rs1))
	a.PUT("/stores/:id", manage, save(200, true, sto, rs1))

	a.POST("/stock/receipts", manage, func(c *gin.Context) {
		var in ReceiptInput
		if err := httpx.Bind(c, &in); err != nil {
			httpx.Fail(c, err)
			return
		}
		respond(c, 201, gin.H{"ok": true}, h.Svc.Receive(c.Request.Context(), p(c), in))
	})
	a.POST("/stock/adjustments", manage, func(c *gin.Context) {
		var in AdjustInput
		if err := httpx.Bind(c, &in); err != nil {
			httpx.Fail(c, err)
			return
		}
		respond(c, 201, gin.H{"ok": true}, h.Svc.Adjust(c.Request.Context(), p(c), in))
	})
	a.GET("/stock", either, list(func(c *gin.Context) (any, error) {
		s, ok := optUUID(c, "store_id")
		i, ok2 := optUUID(c, "item_id")
		if !ok || !ok2 {
			return []BalanceRow{}, nil
		}
		return h.Svc.Balances(c.Request.Context(), p(c), s, i)
	}))
	a.GET("/stock/ledger", either, list(func(c *gin.Context) (any, error) {
		s, ok := optUUID(c, "store_id")
		i, ok2 := optUUID(c, "item_id")
		if !ok || !ok2 {
			return []LedgerRow{}, nil
		}
		return h.Svc.Ledger(c.Request.Context(), p(c), s, i, c.Query("from"), c.Query("to"))
	}))

	a.GET("/entitlements", either, list(func(c *gin.Context) (any, error) { return h.Svc.ListEntitlements(c.Request.Context(), p(c)) }))
	a.POST("/entitlements", manage, func(c *gin.Context) {
		var in EntitlementInput
		if err := httpx.Bind(c, &in); err != nil {
			httpx.Fail(c, err)
			return
		}
		respond(c, 201, gin.H{"ok": true}, h.Svc.SaveEntitlement(c.Request.Context(), p(c), in))
	})
	a.DELETE("/entitlements/:id", manage, func(c *gin.Context) {
		id, ok := pid(c)
		if !ok {
			return
		}
		if err := h.Svc.DeleteEntitlement(c.Request.Context(), p(c), id); err != nil {
			httpx.Fail(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	})

	a.GET("/allocations", either, list(func(c *gin.Context) (any, error) {
		e, ok := optUUID(c, "employee_id")
		if !ok {
			return []AllocationView{}, nil
		}
		return h.Svc.ListAllocations(c.Request.Context(), p(c), e, c.Query("status"), false)
	}))
	a.POST("/allocations", issue, func(c *gin.Context) {
		var in IssueInput
		if err := httpx.Bind(c, &in); err != nil {
			httpx.Fail(c, err)
			return
		}
		v, err := h.Svc.Issue(c.Request.Context(), p(c), in)
		respond(c, 201, v, err)
	})
	a.POST("/allocations/:id/return", issue, func(c *gin.Context) {
		id, ok := pid(c)
		if !ok {
			return
		}
		var in ReturnInput
		if err := httpx.Bind(c, &in); err != nil {
			httpx.Fail(c, err)
			return
		}
		v, err := h.Svc.Return(c.Request.Context(), p(c), id, in)
		respond(c, 200, v, err)
	})
	a.GET("/employees/:id/sizes", either, list(func(c *gin.Context) (any, error) {
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			return nil, httpx.NotFound("not found")
		}
		return h.Svc.Sizes(c.Request.Context(), p(c), &id)
	}))
	a.PUT("/employees/:id/sizes", issue, func(c *gin.Context) {
		id, ok := pid(c)
		if !ok {
			return
		}
		var in struct {
			Sizes []SizeView `json:"sizes" binding:"required,dive"`
		}
		if err := httpx.Bind(c, &in); err != nil {
			httpx.Fail(c, err)
			return
		}
		respond(c, 200, gin.H{"ok": true}, h.Svc.SaveSizes(c.Request.Context(), p(c), &id, in.Sizes))
	})

	e := rg.Group("/inventory", mw.Authenticate(false), mw.Require("inventory.self.view"))
	e.GET("/my-allocations", list(func(c *gin.Context) (any, error) {
		return h.Svc.ListAllocations(c.Request.Context(), p(c), nil, c.Query("status"), true)
	}))
	e.GET("/my-sizes", list(func(c *gin.Context) (any, error) { return h.Svc.Sizes(c.Request.Context(), p(c), nil) }))
	e.PUT("/my-sizes", func(c *gin.Context) {
		var in struct {
			Sizes []SizeView `json:"sizes" binding:"required,dive"`
		}
		if err := httpx.Bind(c, &in); err != nil {
			httpx.Fail(c, err)
			return
		}
		respond(c, 200, gin.H{"ok": true}, h.Svc.SaveSizes(c.Request.Context(), p(c), nil, in.Sizes))
	})
}

package inventory

import (
	"net/http"
	"regexp"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
	"github.com/SandeepHemba/HRMS/shared/tabular"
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
	a.POST("/allocations/:id/damage-loss", issue, func(c *gin.Context) {
		id, ok := pid(c)
		if !ok {
			return
		}
		var in DamageLossInput
		if err := httpx.Bind(c, &in); err != nil {
			httpx.Fail(c, err)
			return
		}
		v, err := h.Svc.DamageLoss(c.Request.Context(), p(c), id, in)
		respond(c, 200, v, err)
	})
	a.POST("/allocations/:id/exchange", issue, func(c *gin.Context) {
		id, ok := pid(c)
		if !ok {
			return
		}
		var in ExchangeInput
		if err := httpx.Bind(c, &in); err != nil {
			httpx.Fail(c, err)
			return
		}
		v, err := h.Svc.Exchange(c.Request.Context(), p(c), id, in)
		respond(c, 201, v, err)
	})
	a.POST("/stock/write-offs", issue, func(c *gin.Context) {
		var in WriteOffInput
		if err := httpx.Bind(c, &in); err != nil {
			httpx.Fail(c, err)
			return
		}
		v, err := h.Svc.WriteOff(c.Request.Context(), p(c), in)
		respond(c, 201, v, err)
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

	vouchers, reports, review := mw.Require("inventory.vouchers.manage"), mw.Require("inventory.reports.view"), mw.Require("inventory.requests.review")
	a.GET("/gst-slabs", either, list(func(c *gin.Context) (any, error) { return h.Svc.ListSlabs(c.Request.Context(), p(c)) }))
	slb := func() any { return &SlabInput{} }
	rsl := func(c *gin.Context, id *uuid.UUID, in any) (any, error) {
		return h.Svc.SaveSlab(c.Request.Context(), p(c), id, *in.(*SlabInput))
	}
	a.POST("/gst-slabs", vouchers, save(201, false, slb, rsl))
	a.PUT("/gst-slabs/:id", vouchers, save(200, true, slb, rsl))
	a.GET("/parties", either, list(func(c *gin.Context) (any, error) {
		return h.Svc.ListParties(c.Request.Context(), p(c), c.Query("party_type"))
	}))
	par := func() any { return &PartyInput{} }
	rpa := func(c *gin.Context, id *uuid.UUID, in any) (any, error) {
		return h.Svc.SaveParty(c.Request.Context(), p(c), id, *in.(*PartyInput))
	}
	a.POST("/parties", vouchers, save(201, false, par, rpa))
	a.PUT("/parties/:id", vouchers, save(200, true, par, rpa))

	a.GET("/vouchers", mw.RequireAny("inventory.vouchers.manage", "inventory.reports.view"), list(func(c *gin.Context) (any, error) {
		pt, ok := optUUID(c, "party_id")
		if !ok {
			return []VoucherView{}, nil
		}
		return h.Svc.ListVouchers(c.Request.Context(), p(c), c.Query("voucher_type"), pt, c.Query("from_date"), c.Query("to_date"))
	}))
	a.GET("/vouchers/:id", mw.RequireAny("inventory.vouchers.manage", "inventory.reports.view"), func(c *gin.Context) {
		id, ok := pid(c)
		if !ok {
			return
		}
		v, err := h.Svc.GetVoucher(c.Request.Context(), p(c), id)
		respond(c, 200, v, err)
	})
	a.POST("/vouchers", vouchers, func(c *gin.Context) {
		var in VoucherInput
		if err := httpx.Bind(c, &in); err != nil {
			httpx.Fail(c, err)
			return
		}
		v, err := h.Svc.PostVoucher(c.Request.Context(), p(c), in)
		respond(c, 201, v, err)
	})

	a.GET("/statements/:kind", reports, h.statement)

	a.GET("/replacement-requests", mw.RequireAny("inventory.requests.review", "inventory.manage"), list(func(c *gin.Context) (any, error) {
		return h.Svc.ListRequests(c.Request.Context(), p(c), c.Query("status"), false)
	}))
	decide := func(approve bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			id, ok := pid(c)
			if !ok {
				return
			}
			var in ReviewInput
			if err := httpx.Bind(c, &in); err != nil {
				httpx.Fail(c, err)
				return
			}
			v, err := h.Svc.Review(c.Request.Context(), p(c), id, approve, in)
			respond(c, 200, v, err)
		}
	}
	a.POST("/replacement-requests/:id/approve", review, decide(true))
	a.POST("/replacement-requests/:id/reject", review, decide(false))

	a.GET("/recoveries", mw.RequireAny("inventory.vouchers.manage", "inventory.requests.review"), list(func(c *gin.Context) (any, error) {
		e, ok := optUUID(c, "employee_id")
		if !ok {
			return []RecoveryView{}, nil
		}
		return h.Svc.ListRecoveries(c.Request.Context(), p(c), c.Query("status"), e, false)
	}))
	a.POST("/recoveries/:id/waive", vouchers, func(c *gin.Context) {
		id, ok := pid(c)
		if !ok {
			return
		}
		var in struct {
			Reason string `json:"reason" binding:"required,max=200"`
		}
		if err := httpx.Bind(c, &in); err != nil {
			httpx.Fail(c, err)
			return
		}
		respond(c, 200, gin.H{"ok": true}, h.Svc.Waive(c.Request.Context(), p(c), id, in.Reason))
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
	e.POST("/my-allocations/:id/confirm", func(c *gin.Context) {
		id, ok := pid(c)
		if !ok {
			return
		}
		v, err := h.Svc.Confirm(c.Request.Context(), p(c), id)
		respond(c, 200, v, err)
	})
	e.GET("/my-replacement-requests", list(func(c *gin.Context) (any, error) {
		return h.Svc.ListRequests(c.Request.Context(), p(c), c.Query("status"), true)
	}))
	e.POST("/my-replacement-requests", func(c *gin.Context) {
		var in RequestInput
		if err := httpx.Bind(c, &in); err != nil {
			httpx.Fail(c, err)
			return
		}
		v, err := h.Svc.CreateRequest(c.Request.Context(), p(c), in)
		respond(c, 201, v, err)
	})
	e.GET("/my-recoveries", list(func(c *gin.Context) (any, error) {
		return h.Svc.ListRecoveries(c.Request.Context(), p(c), c.Query("status"), nil, true)
	}))
}

var safeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// statement renders a report as JSON for the screen, or as CSV / XLSX for download.
func (h *Handler) statement(c *gin.Context) {
	ctx, pr := c.Request.Context(), middleware.PrincipalFrom(c)
	from, to := c.Query("from_date"), c.Query("to_date")
	var st Statement
	var err error
	switch kind := c.Param("kind"); kind {
	case "party-ledger":
		id, perr := uuid.Parse(c.Query("party_id"))
		if perr != nil {
			httpx.Fail(c, httpx.Validation(map[string]string{"party_id": "choose a party"}))
			return
		}
		st, err = h.Svc.PartyLedger(ctx, pr, id, from, to)
	case "receipts":
		st, err = h.Svc.CashStatement(ctx, pr, "RECEIPT", from, to)
	case "payments":
		st, err = h.Svc.CashStatement(ctx, pr, "PAYMENT", from, to)
	case "stock":
		sid, ok := optUUID(c, "store_id")
		if !ok {
			return
		}
		st, err = h.Svc.StockStatement(ctx, pr, sid, from, to)
	case "gst-purchase":
		st, err = h.Svc.GSTRegister(ctx, pr, "PURCHASE", from, to)
	case "gst-sales":
		st, err = h.Svc.GSTRegister(ctx, pr, "SALE", from, to)
	default:
		httpx.Fail(c, httpx.NotFound("unknown statement"))
		return
	}
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	switch format := c.DefaultQuery("format", "json"); format {
	case "json":
		type tbl struct {
			Name   string     `json:"name"`
			Header []string   `json:"header"`
			Rows   [][]string `json:"rows"`
		}
		out := []tbl{}
		for _, t := range st.Tables {
			rows := [][]string{}
			for _, r := range t.Rows {
				row := make([]string, len(r))
				for i, cell := range r {
					row[i] = cell.S
				}
				rows = append(rows, row)
			}
			out = append(out, tbl{t.Name, t.Header, rows})
		}
		c.JSON(http.StatusOK, gin.H{"title": st.Title, "tables": out})
	case "csv", "xlsx":
		base := safeName.ReplaceAllString(st.Title, "_") + "-" + from + "_" + to
		c.Header("Content-Disposition", `attachment; filename="`+base+"."+format+`"`)
		if format == "xlsx" {
			c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
			c.Status(http.StatusOK)
			_ = tabular.WriteXLSX(c.Writer, st.Tables)
			return
		}
		c.Header("Content-Type", "text/csv; charset=utf-8")
		c.Status(http.StatusOK)
		_ = tabular.WriteCSV(c.Writer, st.Tables)
	default:
		httpx.Fail(c, httpx.BadRequest("format must be json, csv or xlsx"))
	}
}

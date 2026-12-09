package httptransport

import (
	"net/http"
	"regexp"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/domain/inventory"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
	"github.com/SandeepHemba/HRMS/shared/tabular"
)

// voucherRoutes mounts vouchers and the downloadable statements.
func (h *Handlers) voucherRoutes(a *gin.RouterGroup, mw *middleware.Auth) {
	vouchers, reports := mw.Require("inventory.vouchers.manage"), mw.Require("inventory.reports.view")
	read := mw.RequireAny("inventory.vouchers.manage", "inventory.reports.view")

	a.GET("/vouchers", read, func(c *gin.Context) {
		party, ok := queryID(c, "party_id")
		if !ok {
			return
		}
		v, err := h.Inventory.ListVouchers(c.Request.Context(), actorOf(c), c.Query("voucher_type"), party, c.Query("from_date"), c.Query("to_date"))
		items(c, v, err)
	})
	a.GET("/vouchers/:id", read, func(c *gin.Context) {
		if id, ok := pathID(c, "id"); ok {
			v, err := h.Inventory.GetVoucher(c.Request.Context(), actorOf(c), id)
			respond(c, http.StatusOK, v, err)
		}
	})
	a.POST("/vouchers", vouchers, func(c *gin.Context) {
		var in inventory.VoucherInput
		if bind(c, &in) {
			v, err := h.Inventory.PostVoucher(c.Request.Context(), actorOf(c), in)
			respond(c, http.StatusCreated, v, err)
		}
	})
	a.GET("/statements/:kind", reports, h.statement)
}

var safeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// statement renders a report as JSON for the screen, or as CSV / XLSX for download.
func (h *Handlers) statement(c *gin.Context) {
	ctx, actor := c.Request.Context(), actorOf(c)
	from, to := c.Query("from_date"), c.Query("to_date")
	var st inventory.Statement
	var err error
	switch kind := c.Param("kind"); kind {
	case "party-ledger":
		id, perr := uuid.Parse(c.Query("party_id"))
		if perr != nil {
			httpx.Fail(c, domerr.Validation(map[string]string{"party_id": "choose a party"}))
			return
		}
		st, err = h.Inventory.PartyLedger(ctx, actor, id, from, to)
	case "receipts":
		st, err = h.Inventory.CashStatement(ctx, actor, "RECEIPT", from, to)
	case "payments":
		st, err = h.Inventory.CashStatement(ctx, actor, "PAYMENT", from, to)
	case "stock":
		sid, ok := queryID(c, "store_id")
		if !ok {
			return
		}
		st, err = h.Inventory.StockStatement(ctx, actor, sid, from, to)
	case "gst-purchase":
		st, err = h.Inventory.GSTRegister(ctx, actor, "PURCHASE", from, to)
	case "gst-sales":
		st, err = h.Inventory.GSTRegister(ctx, actor, "SALE", from, to)
	default:
		httpx.Fail(c, domerr.NotFound("unknown statement"))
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
		httpx.Fail(c, domerr.BadRequest("format must be json, csv or xlsx"))
	}
}

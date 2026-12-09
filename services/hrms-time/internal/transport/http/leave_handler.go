package httptransport

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/domain/leave"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

func (h *Handlers) registerLeave(rg *gin.RouterGroup, mw *middleware.Auth) {
	g := rg.Group("/leave", mw.Authenticate(false))
	read, manage := mw.Require("leave.read"), mw.Require("leave.manage")

	g.GET("/types", read, h.listTypes)
	g.POST("/types", manage, h.createType)
	g.PUT("/types/:id", manage, h.updateType)

	g.GET("/holidays", read, h.listHolidays)
	g.POST("/holidays", manage, h.createHoliday)
	g.DELETE("/holidays/:id", manage, h.deleteHoliday)

	apply := mw.Require("leave.apply")
	g.POST("/applications/preview", apply, h.preview)
	g.POST("/applications", apply, h.apply)
	g.GET("/applications", mw.RequireAny("leave.apply", "leave.team.read", "leave.read_all"), h.list)
	g.POST("/applications/:id/approve", mw.Require("leave.approve"), h.decide(true))
	g.POST("/applications/:id/reject", mw.Require("leave.approve"), h.decide(false))
	g.POST("/applications/:id/cancel", mw.RequireAny("leave.apply", "leave.manage"), h.cancel)

	g.GET("/balances", mw.RequireAny("leave.apply", "leave.team.read", "leave.read_all"), h.balances)
	g.POST("/balances/adjust", manage, h.adjust)
}

func pid(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpx.Fail(c, domerr.NotFound("not found"))
		return uuid.Nil, false
	}
	return id, true
}

func (h *Handlers) listTypes(c *gin.Context) {
	out, err := h.Leave.ListTypes(c.Request.Context(), actorOf(c))
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	if out == nil {
		out = []leave.TypeView{}
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Handlers) createType(c *gin.Context) {
	var in leave.TypeInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Leave.CreateType(c.Request.Context(), actorOf(c), in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

func (h *Handlers) updateType(c *gin.Context) {
	id, ok := pid(c)
	if !ok {
		return
	}
	var in leave.TypeInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Leave.UpdateType(c.Request.Context(), actorOf(c), id, in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handlers) listHolidays(c *gin.Context) {
	year := h.Leave.Now().Year()
	if y, err := strconv.Atoi(c.Query("year")); err == nil && y >= 2000 && y <= 2100 {
		year = y
	}
	from, to := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC)
	out, err := h.Leave.ListHolidays(c.Request.Context(), actorOf(c), from, to)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	if out == nil {
		out = []leave.HolidayView{}
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Handlers) createHoliday(c *gin.Context) {
	var in leave.HolidayInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Leave.CreateHoliday(c.Request.Context(), actorOf(c), in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

func (h *Handlers) deleteHoliday(c *gin.Context) {
	id, ok := pid(c)
	if !ok {
		return
	}
	if err := h.Leave.DeleteHoliday(c.Request.Context(), actorOf(c), id); err != nil {
		httpx.Fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handlers) preview(c *gin.Context) {
	var in leave.ApplyInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Leave.Preview(c.Request.Context(), actorOf(c), in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handlers) apply(c *gin.Context) {
	var in leave.ApplyInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Leave.Apply(c.Request.Context(), actorOf(c), in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

func (h *Handlers) list(c *gin.Context) {
	now := h.Leave.Now()
	lp := leave.ListParams{Status: c.Query("status"), Mine: c.Query("mine") == "true",
		From: dateOnly(now).AddDate(0, 0, -90), To: dateOnly(now).AddDate(0, 0, 180)}
	var err error
	if s := c.Query("from"); s != "" {
		if lp.From, err = time.Parse(leave.DateLayout, s); err != nil {
			httpx.Fail(c, domerr.Validation(map[string]string{"from": "use YYYY-MM-DD"}))
			return
		}
	}
	if s := c.Query("to"); s != "" {
		if lp.To, err = time.Parse(leave.DateLayout, s); err != nil {
			httpx.Fail(c, domerr.Validation(map[string]string{"to": "use YYYY-MM-DD"}))
			return
		}
	}
	if lp.To.Before(lp.From) || lp.To.Sub(lp.From) > 400*24*time.Hour {
		httpx.Fail(c, domerr.Validation(map[string]string{"to": "range must be 0-400 days"}))
		return
	}
	if s := c.Query("employee_id"); s != "" {
		id, e := uuid.Parse(s)
		if e != nil {
			httpx.Fail(c, domerr.Validation(map[string]string{"employee_id": "must be a UUID"}))
			return
		}
		lp.EmployeeID = &id
	}
	out, err := h.Leave.List(c.Request.Context(), actorOf(c), lp)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Handlers) decide(approve bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := pid(c)
		if !ok {
			return
		}
		var body struct {
			Remarks string `json:"remarks" binding:"max=500"`
		}
		if c.Request.ContentLength != 0 {
			if err := httpx.Bind(c, &body); err != nil {
				httpx.Fail(c, err)
				return
			}
		}
		out, err := h.Leave.Decide(c.Request.Context(), actorOf(c), id, approve, body.Remarks)
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	}
}

func (h *Handlers) cancel(c *gin.Context) {
	id, ok := pid(c)
	if !ok {
		return
	}
	var body struct {
		Reason string `json:"reason" binding:"max=500"`
	}
	if c.Request.ContentLength != 0 {
		if err := httpx.Bind(c, &body); err != nil {
			httpx.Fail(c, err)
			return
		}
	}
	out, err := h.Leave.Cancel(c.Request.Context(), actorOf(c), id, body.Reason)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handlers) balances(c *gin.Context) {
	year := h.Leave.Now().Year()
	if y, err := strconv.Atoi(c.Query("year")); err == nil && y >= 2000 && y <= 2200 {
		year = y
	}
	var emp *uuid.UUID
	if s := c.Query("employee_id"); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			httpx.Fail(c, domerr.Validation(map[string]string{"employee_id": "must be a UUID"}))
			return
		}
		emp = &id
	}
	out, err := h.Leave.Balances(c.Request.Context(), actorOf(c), emp, year)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"year": year, "items": out})
}

func (h *Handlers) adjust(c *gin.Context) {
	var in leave.AdjustInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	bal, err := h.Leave.Adjust(c.Request.Context(), actorOf(c), in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"balance": bal})
}

func dateOnly(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

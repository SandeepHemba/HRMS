package leave

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/backend/internal/httpx"
	"github.com/SandeepHemba/HRMS/backend/internal/middleware"
)

type Handler struct {
	Svc *Service
}

func (h *Handler) Routes(rg *gin.RouterGroup, mw *middleware.Auth) {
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
		httpx.Fail(c, httpx.NotFound("not found"))
		return uuid.Nil, false
	}
	return id, true
}

func (h *Handler) listTypes(c *gin.Context) {
	out, err := h.Svc.ListTypes(c.Request.Context(), middleware.PrincipalFrom(c))
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	if out == nil {
		out = []TypeView{}
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Handler) createType(c *gin.Context) {
	var in TypeInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Svc.CreateType(c.Request.Context(), middleware.PrincipalFrom(c), in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

func (h *Handler) updateType(c *gin.Context) {
	id, ok := pid(c)
	if !ok {
		return
	}
	var in TypeInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Svc.UpdateType(c.Request.Context(), middleware.PrincipalFrom(c), id, in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) listHolidays(c *gin.Context) {
	year := h.Svc.now().Year()
	if y, err := strconv.Atoi(c.Query("year")); err == nil && y >= 2000 && y <= 2100 {
		year = y
	}
	from, to := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC)
	out, err := h.Svc.ListHolidays(c.Request.Context(), middleware.PrincipalFrom(c), from, to)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	if out == nil {
		out = []HolidayView{}
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Handler) createHoliday(c *gin.Context) {
	var in HolidayInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Svc.CreateHoliday(c.Request.Context(), middleware.PrincipalFrom(c), in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

func (h *Handler) deleteHoliday(c *gin.Context) {
	id, ok := pid(c)
	if !ok {
		return
	}
	if err := h.Svc.DeleteHoliday(c.Request.Context(), middleware.PrincipalFrom(c), id); err != nil {
		httpx.Fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) preview(c *gin.Context) {
	var in ApplyInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Svc.Preview(c.Request.Context(), middleware.PrincipalFrom(c), in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) apply(c *gin.Context) {
	var in ApplyInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Svc.Apply(c.Request.Context(), middleware.PrincipalFrom(c), in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

func (h *Handler) list(c *gin.Context) {
	now := h.Svc.now()
	lp := ListParams{Status: c.Query("status"), Mine: c.Query("mine") == "true",
		From: dateOnly(now).AddDate(0, 0, -90), To: dateOnly(now).AddDate(0, 0, 180)}
	var err error
	if s := c.Query("from"); s != "" {
		if lp.From, err = time.Parse(dateLayout, s); err != nil {
			httpx.Fail(c, httpx.Validation(map[string]string{"from": "use YYYY-MM-DD"}))
			return
		}
	}
	if s := c.Query("to"); s != "" {
		if lp.To, err = time.Parse(dateLayout, s); err != nil {
			httpx.Fail(c, httpx.Validation(map[string]string{"to": "use YYYY-MM-DD"}))
			return
		}
	}
	if lp.To.Before(lp.From) || lp.To.Sub(lp.From) > 400*24*time.Hour {
		httpx.Fail(c, httpx.Validation(map[string]string{"to": "range must be 0-400 days"}))
		return
	}
	if s := c.Query("employee_id"); s != "" {
		id, e := uuid.Parse(s)
		if e != nil {
			httpx.Fail(c, httpx.Validation(map[string]string{"employee_id": "must be a UUID"}))
			return
		}
		lp.EmployeeID = &id
	}
	out, err := h.Svc.List(c.Request.Context(), middleware.PrincipalFrom(c), lp)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Handler) decide(approve bool) gin.HandlerFunc {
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
		out, err := h.Svc.Decide(c.Request.Context(), middleware.PrincipalFrom(c), id, approve, body.Remarks)
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	}
}

func (h *Handler) cancel(c *gin.Context) {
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
	out, err := h.Svc.Cancel(c.Request.Context(), middleware.PrincipalFrom(c), id, body.Reason)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) balances(c *gin.Context) {
	year := h.Svc.now().Year()
	if y, err := strconv.Atoi(c.Query("year")); err == nil && y >= 2000 && y <= 2200 {
		year = y
	}
	var emp *uuid.UUID
	if s := c.Query("employee_id"); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			httpx.Fail(c, httpx.Validation(map[string]string{"employee_id": "must be a UUID"}))
			return
		}
		emp = &id
	}
	out, err := h.Svc.Balances(c.Request.Context(), middleware.PrincipalFrom(c), emp, year)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"year": year, "items": out})
}

func (h *Handler) adjust(c *gin.Context) {
	var in AdjustInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	bal, err := h.Svc.Adjust(c.Request.Context(), middleware.PrincipalFrom(c), in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"balance": bal})
}

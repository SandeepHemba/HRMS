package httptransport

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/domain/attendance"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

func (h *Handlers) registerAttendance(rg *gin.RouterGroup, mw *middleware.Auth) {
	g := rg.Group("/attendance", mw.Authenticate(false))
	self := mw.Require("attendance.self")
	g.POST("/check-in", self, h.checkIn)
	g.POST("/check-out", self, h.checkOut)
	g.GET("/today", self, h.today)
	g.GET("/me", self, h.me)

	team := mw.RequireAny("attendance.read_all", "attendance.team.read")
	g.GET("/team", team, h.team)
	g.GET("/auto-absent", team, h.autoAbsent)

	// Tier 2: supervisors verify or enter the attendance of their direct reports.
	verify := mw.Require("attendance.verify")
	g.POST("/team/verify", verify, h.verifyDay)
	g.PUT("/team/entry", verify, h.enterDay)

	h.registerRegularizations(g, mw)
}

func (h *Handlers) verifyDay(c *gin.Context) {
	var in attendance.VerifyInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Attendance.VerifyDay(c.Request.Context(), actorOf(c), in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handlers) enterDay(c *gin.Context) {
	var in attendance.EntryInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Attendance.EnterDay(c.Request.Context(), actorOf(c), in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func bindOptional(c *gin.Context) (attendance.CheckInput, bool) {
	var in attendance.CheckInput
	if c.Request.ContentLength != 0 {
		if err := httpx.Bind(c, &in); err != nil {
			httpx.Fail(c, err)
			return in, false
		}
	}
	return in, true
}

func (h *Handlers) checkIn(c *gin.Context) {
	in, ok := bindOptional(c)
	if !ok {
		return
	}
	out, err := h.Attendance.CheckIn(c.Request.Context(), actorOf(c), in, httpx.ClientIP(c), c.Request.UserAgent())
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

func (h *Handlers) checkOut(c *gin.Context) {
	in, ok := bindOptional(c)
	if !ok {
		return
	}
	out, err := h.Attendance.CheckOut(c.Request.Context(), actorOf(c), in, httpx.ClientIP(c))
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handlers) today(c *gin.Context) {
	out, err := h.Attendance.Today(c.Request.Context(), actorOf(c))
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handlers) me(c *gin.Context) {
	from, to, err := attendance.Range(c.Query("from"), c.Query("to"), h.Attendance.Now())
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Attendance.MyDaily(c.Request.Context(), actorOf(c), from, to)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Handlers) team(c *gin.Context) {
	from, to, err := attendance.Range(c.Query("from"), c.Query("to"), h.Attendance.Now())
	if err != nil {
		httpx.Fail(c, err)
		return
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
	out, err := h.Attendance.TeamDaily(c.Request.Context(), actorOf(c), from, to, emp)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Handlers) autoAbsent(c *gin.Context) {
	from, to, err := attendance.Range(c.Query("from"), c.Query("to"), h.Attendance.Now())
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Attendance.AutoAbsentLog(c.Request.Context(), actorOf(c), from, to)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

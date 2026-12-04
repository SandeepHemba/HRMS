package attendance

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/backend/internal/httpx"
	"github.com/SandeepHemba/HRMS/backend/internal/middleware"
)

type Handler struct {
	Svc *Service
}

func (h *Handler) Routes(rg *gin.RouterGroup, mw *middleware.Auth) {
	g := rg.Group("/attendance", mw.Authenticate(false))
	self := mw.Require("attendance.self")
	g.POST("/check-in", self, h.checkIn)
	g.POST("/check-out", self, h.checkOut)
	g.GET("/today", self, h.today)
	g.GET("/me", self, h.me)

	team := mw.RequireAny("attendance.read_all", "attendance.team.read")
	g.GET("/team", team, h.team)
	g.GET("/auto-absent", team, h.autoAbsent)

	rg2 := g.Group("/regularizations")
	rg2.GET("", mw.RequireAny("attendance.regularize", "attendance.approve"), h.listRegs)
	rg2.POST("", mw.Require("attendance.regularize"), h.requestReg)
	rg2.POST("/:id/cancel", mw.Require("attendance.regularize"), h.cancelReg)
	rg2.POST("/:id/approve", mw.Require("attendance.approve"), h.decide(true))
	rg2.POST("/:id/reject", mw.Require("attendance.approve"), h.decide(false))
}

func bindOptional(c *gin.Context) (CheckInput, bool) {
	var in CheckInput
	if c.Request.ContentLength != 0 {
		if err := httpx.Bind(c, &in); err != nil {
			httpx.Fail(c, err)
			return in, false
		}
	}
	return in, true
}

func (h *Handler) checkIn(c *gin.Context) {
	in, ok := bindOptional(c)
	if !ok {
		return
	}
	out, err := h.Svc.CheckIn(c.Request.Context(), middleware.PrincipalFrom(c), in, httpx.ClientIP(c), c.Request.UserAgent())
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

func (h *Handler) checkOut(c *gin.Context) {
	in, ok := bindOptional(c)
	if !ok {
		return
	}
	out, err := h.Svc.CheckOut(c.Request.Context(), middleware.PrincipalFrom(c), in, httpx.ClientIP(c))
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) today(c *gin.Context) {
	out, err := h.Svc.Today(c.Request.Context(), middleware.PrincipalFrom(c))
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) me(c *gin.Context) {
	from, to, err := Range(c.Query("from"), c.Query("to"), h.Svc.now())
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Svc.MyDaily(c.Request.Context(), middleware.PrincipalFrom(c), from, to)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Handler) team(c *gin.Context) {
	from, to, err := Range(c.Query("from"), c.Query("to"), h.Svc.now())
	if err != nil {
		httpx.Fail(c, err)
		return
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
	out, err := h.Svc.TeamDaily(c.Request.Context(), middleware.PrincipalFrom(c), from, to, emp)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Handler) autoAbsent(c *gin.Context) {
	from, to, err := Range(c.Query("from"), c.Query("to"), h.Svc.now())
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Svc.AutoAbsentLog(c.Request.Context(), middleware.PrincipalFrom(c), from, to)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Handler) listRegs(c *gin.Context) {
	out, err := h.Svc.ListRegs(c.Request.Context(), middleware.PrincipalFrom(c), c.Query("status"), c.Query("mine") == "true")
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Handler) requestReg(c *gin.Context) {
	var in RegInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Svc.Request(c.Request.Context(), middleware.PrincipalFrom(c), in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

func regID(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpx.Fail(c, httpx.NotFound("regularization not found"))
		return uuid.Nil, false
	}
	return id, true
}

func (h *Handler) cancelReg(c *gin.Context) {
	id, ok := regID(c)
	if !ok {
		return
	}
	out, err := h.Svc.Cancel(c.Request.Context(), middleware.PrincipalFrom(c), id)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) decide(approve bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := regID(c)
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

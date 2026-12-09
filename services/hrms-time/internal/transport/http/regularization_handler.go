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

// registerRegularizations mounts /attendance/regularizations on the attendance group g.
func (h *Handlers) registerRegularizations(g *gin.RouterGroup, mw *middleware.Auth) {
	r := g.Group("/regularizations")
	r.GET("", mw.RequireAny("attendance.regularize", "attendance.approve"), h.listRegs)
	r.POST("", mw.Require("attendance.regularize"), h.requestReg)
	r.POST("/:id/cancel", mw.Require("attendance.regularize"), h.cancelReg)
	r.POST("/:id/approve", mw.Require("attendance.approve"), h.decideReg(true))
	r.POST("/:id/reject", mw.Require("attendance.approve"), h.decideReg(false))
}

func (h *Handlers) listRegs(c *gin.Context) {
	out, err := h.Attendance.ListRegs(c.Request.Context(), actorOf(c), c.Query("status"), c.Query("mine") == "true")
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Handlers) requestReg(c *gin.Context) {
	var in attendance.RegInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Attendance.Request(c.Request.Context(), actorOf(c), in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

func regID(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpx.Fail(c, domerr.NotFound("regularization not found"))
		return uuid.Nil, false
	}
	return id, true
}

func (h *Handlers) cancelReg(c *gin.Context) {
	id, ok := regID(c)
	if !ok {
		return
	}
	out, err := h.Attendance.Cancel(c.Request.Context(), actorOf(c), id)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handlers) decideReg(approve bool) gin.HandlerFunc {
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
		out, err := h.Attendance.Decide(c.Request.Context(), actorOf(c), id, approve, body.Remarks)
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	}
}

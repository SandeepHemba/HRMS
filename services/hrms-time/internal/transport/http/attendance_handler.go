package httptransport

import (
	"encoding/csv"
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

	// Tier 3: company admins enter, override and bulk-import attendance for anyone.
	manage := mw.Require("attendance.manage")
	g.PUT("/admin/entry", manage, h.adminEntry)
	g.POST("/admin/import", manage, h.adminImport)
	g.GET("/admin/import/template", manage, h.importTemplate)

	// Pre-approved overtime: admins for anyone, supervisors for direct reports; employees see their own.
	g.GET("/ot-slots", mw.RequireAny("attendance.self", "attendance.read_all", "attendance.team.read"), h.otSlots)
	assign := mw.RequireAny("attendance.manage", "attendance.verify")
	g.POST("/ot-slots", assign, h.assignOTSlot)
	g.DELETE("/ot-slots/:id", assign, h.cancelOTSlot)

	h.registerRegularizations(g, mw)
	h.registerAttNotify(g, mw)
}

func (h *Handlers) adminEntry(c *gin.Context) {
	var in attendance.AdminEntryInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Attendance.AdminEntry(c.Request.Context(), actorOf(c), in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

// adminImport takes a multipart CSV ("file") and an optional batch "reason", with ?mode=preview|commit.
func (h *Handlers) adminImport(c *gin.Context) {
	mode := c.DefaultQuery("mode", "preview")
	if mode != "preview" && mode != "commit" {
		httpx.Fail(c, domerr.Validation(map[string]string{"mode": "use preview or commit"}))
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, attendance.ImportMaxBytes+4096)
	fh, err := c.FormFile("file")
	if err != nil {
		httpx.Fail(c, domerr.Validation(map[string]string{"file": "attach a CSV file in the 'file' field (max 2 MB)"}))
		return
	}
	f, err := fh.Open()
	if err != nil {
		httpx.Fail(c, domerr.Validation(map[string]string{"file": "unreadable"}))
		return
	}
	defer f.Close()
	out, err := h.Attendance.Import(c.Request.Context(), actorOf(c), mode, f, c.PostForm("reason"))
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	if mode == "commit" {
		c.Header("Cache-Control", "no-store")
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handlers) importTemplate(c *gin.Context) {
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="attendance-import-template.csv"`)
	w := csv.NewWriter(c.Writer)
	_ = w.Write(attendance.ImportColumns)
	_ = w.Write(attendance.ImportTemplateRow)
	w.Flush()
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
	var proj *uuid.UUID
	if s := c.Query("project_id"); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			httpx.Fail(c, domerr.Validation(map[string]string{"project_id": "must be a UUID"}))
			return
		}
		proj = &id
	}
	out, err := h.Attendance.TeamDaily(c.Request.Context(), actorOf(c), from, to, emp, proj)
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

func (h *Handlers) otSlots(c *gin.Context) {
	from, to, err := attendance.Range(c.Query("from"), c.Query("to"), h.Attendance.Now())
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Attendance.OTSlots(c.Request.Context(), actorOf(c), from, to)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

func (h *Handlers) assignOTSlot(c *gin.Context) {
	var in attendance.OTSlotInput
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return
	}
	out, err := h.Attendance.AssignOTSlot(c.Request.Context(), actorOf(c), in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

func (h *Handlers) cancelOTSlot(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpx.Fail(c, domerr.NotFound("overtime slot not found"))
		return
	}
	if err := h.Attendance.CancelOTSlot(c.Request.Context(), actorOf(c), id); err != nil {
		httpx.Fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

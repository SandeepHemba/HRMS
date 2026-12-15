package httptransport

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/domain/attnotify"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// registerAttNotify mounts the attendance notification settings and delivery log; company admins only.
func (h *Handlers) registerAttNotify(g *gin.RouterGroup, mw *middleware.Auth) {
	manage := mw.Require("attendance.manage")
	n := g.Group("/admin/notifications", manage)
	n.GET("/rules", func(c *gin.Context) {
		out, err := h.AttNotify.Rules(c.Request.Context(), actorOf(c))
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": out})
	})
	n.PUT("/rules/:type", func(c *gin.Context) {
		var in attnotify.RuleInput
		if err := httpx.Bind(c, &in); err != nil {
			httpx.Fail(c, err)
			return
		}
		out, err := h.AttNotify.SaveRule(c.Request.Context(), actorOf(c), attnotify.Type(c.Param("type")), in)
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	})
	n.GET("/logs", func(c *gin.Context) {
		f := attnotify.LogFilter{Type: c.Query("type"), Status: c.Query("status"), Query: c.Query("q")}
		f.Limit, _ = strconv.Atoi(c.Query("limit"))
		f.Offset, _ = strconv.Atoi(c.Query("offset"))
		for _, d := range []struct {
			key string
			dst **time.Time
		}{{"from", &f.From}, {"to", &f.To}} {
			if v := c.Query(d.key); v != "" {
				t, err := time.Parse(time.DateOnly, v)
				if err != nil {
					httpx.Fail(c, domerr.Validation(map[string]string{d.key: "use the format YYYY-MM-DD"}))
					return
				}
				*d.dst = &t
			}
		}
		out, err := h.AttNotify.Logs(c.Request.Context(), actorOf(c), f)
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	})
	n.POST("/run", func(c *gin.Context) {
		out, err := h.AttNotify.RunNow(c.Request.Context(), actorOf(c))
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	})
}

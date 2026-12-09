package httptransport

import (
	"github.com/gin-gonic/gin"

	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// insightRoutes mounts the dashboard summary and the global search for any signed-in company user.
func (h *Handlers) insightRoutes(rg *gin.RouterGroup, mw *middleware.Auth) {
	g := rg.Group("", mw.Authenticate(false))
	g.GET("/dashboard/summary", func(c *gin.Context) {
		v, err := h.Insight.Summary(c.Request.Context(), actorOf(c))
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(200, v)
	})
	g.GET("/search", func(c *gin.Context) {
		v, err := h.Insight.Search(c.Request.Context(), actorOf(c), c.Query("q"))
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(200, v)
	})
}

package insight

import (
	"github.com/gin-gonic/gin"

	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

type Handler struct{ Svc *Service }

// Routes registers the dashboard summary and the global search for any signed-in company user.
func (h *Handler) Routes(rg *gin.RouterGroup, mw *middleware.Auth) {
	g := rg.Group("", mw.Authenticate(false))
	g.GET("/dashboard/summary", func(c *gin.Context) {
		v, err := h.Svc.Summary(c.Request.Context(), middleware.PrincipalFrom(c))
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(200, v)
	})
	g.GET("/search", func(c *gin.Context) {
		v, err := h.Svc.Search(c.Request.Context(), middleware.PrincipalFrom(c), c.Query("q"))
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(200, v)
	})
}

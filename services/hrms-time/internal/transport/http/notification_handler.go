package httptransport

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// registerNotifications mounts the caller's own inbox; every signed-in user has one.
func (h *Handlers) registerNotifications(rg *gin.RouterGroup, mw *middleware.Auth) {
	g := rg.Group("/notifications", mw.Authenticate(false))
	g.GET("", func(c *gin.Context) {
		out, err := h.Inbox.List(c.Request.Context(), actorOf(c))
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	})
	g.POST("/read", func(c *gin.Context) {
		var body struct {
			IDs []uuid.UUID `json:"ids" binding:"max=100"`
		}
		if c.Request.ContentLength != 0 {
			if err := httpx.Bind(c, &body); err != nil {
				httpx.Fail(c, err)
				return
			}
		}
		if err := h.Inbox.MarkRead(c.Request.Context(), actorOf(c), body.IDs); err != nil {
			httpx.Fail(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	})
}

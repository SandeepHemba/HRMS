package httptransport

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/domain/people"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// announcementRoutes mounts publishing (admin) and the employee feed.
func (h *Handlers) announcementRoutes(a, m *gin.RouterGroup, mw *middleware.Auth) {
	ann := mw.Require("announcement.manage")

	a.GET("/announcements", ann, func(c *gin.Context) {
		if page, size, ok := paging(c); ok {
			v, err := h.People.ListAnnouncements(c.Request.Context(), actorOf(c), page, size)
			items(c, v, err)
		}
	})
	a.POST("/announcements", ann, func(c *gin.Context) {
		var in people.AnnouncementInput
		if bind(c, &in) {
			v, err := h.People.SaveAnnouncement(c.Request.Context(), actorOf(c), nil, in)
			respond(c, http.StatusCreated, v, err)
		}
	})
	a.PUT("/announcements/:id", ann, func(c *gin.Context) {
		id, ok := pathID(c, "id")
		var in people.AnnouncementInput
		if ok && bind(c, &in) {
			v, err := h.People.SaveAnnouncement(c.Request.Context(), actorOf(c), &id, in)
			respond(c, http.StatusOK, v, err)
		}
	})
	a.POST("/announcements/:id/withdraw", ann, func(c *gin.Context) {
		if id, ok := pathID(c, "id"); ok {
			v, err := h.People.WithdrawAnnouncement(c.Request.Context(), actorOf(c), id)
			respond(c, http.StatusOK, v, err)
		}
	})

	m.GET("/announcements", mw.Require("announcement.read"), func(c *gin.Context) {
		if page, size, ok := paging(c); ok {
			v, err := h.People.MyAnnouncements(c.Request.Context(), actorOf(c), page, size)
			items(c, v, err)
		}
	})
}

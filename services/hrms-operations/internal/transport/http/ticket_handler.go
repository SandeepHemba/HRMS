package httptransport

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/domain/people"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// ticketRoutes mounts HR ticket handling (admin) and the employee's own tickets.
func (h *Handlers) ticketRoutes(a, m *gin.RouterGroup, mw *middleware.Auth) {
	tkt := mw.Require("ticket.manage")

	a.GET("/tickets", tkt, func(c *gin.Context) {
		if page, size, ok := paging(c); ok {
			v, err := h.People.ListTickets(c.Request.Context(), actorOf(c), true, c.Query("status"), page, size)
			items(c, v, err)
		}
	})
	a.GET("/tickets/:id", tkt, func(c *gin.Context) {
		if id, ok := pathID(c, "id"); ok {
			v, err := h.People.GetTicket(c.Request.Context(), actorOf(c), true, id)
			respond(c, http.StatusOK, v, err)
		}
	})
	a.POST("/tickets/:id/messages", tkt, func(c *gin.Context) {
		id, ok := pathID(c, "id")
		var in people.MessageInput
		if ok && bind(c, &in) {
			v, err := h.People.PostMessage(c.Request.Context(), actorOf(c), true, id, in)
			respond(c, http.StatusCreated, v, err)
		}
	})
	a.PUT("/tickets/:id", tkt, func(c *gin.Context) {
		id, ok := pathID(c, "id")
		var in people.TicketUpdate
		if ok && bind(c, &in) {
			v, err := h.People.UpdateTicket(c.Request.Context(), actorOf(c), id, in)
			respond(c, http.StatusOK, v, err)
		}
	})
	a.GET("/tickets/:id/attachment", tkt, h.ticketAttachmentURL(true))

	self := mw.Require("ticket.self")
	m.GET("/tickets", self, func(c *gin.Context) {
		if page, size, ok := paging(c); ok {
			v, err := h.People.ListTickets(c.Request.Context(), actorOf(c), false, c.Query("status"), page, size)
			items(c, v, err)
		}
	})
	m.POST("/tickets", self, func(c *gin.Context) {
		var in people.TicketInput
		if bind(c, &in) {
			v, err := h.People.CreateTicket(c.Request.Context(), actorOf(c), in)
			respond(c, http.StatusCreated, v, err)
		}
	})
	m.GET("/tickets/:id", self, func(c *gin.Context) {
		if id, ok := pathID(c, "id"); ok {
			v, err := h.People.GetTicket(c.Request.Context(), actorOf(c), false, id)
			respond(c, http.StatusOK, v, err)
		}
	})
	m.POST("/tickets/:id/messages", self, func(c *gin.Context) {
		id, ok := pathID(c, "id")
		var in people.MessageInput
		if ok && bind(c, &in) {
			v, err := h.People.PostMessage(c.Request.Context(), actorOf(c), false, id, in)
			respond(c, http.StatusCreated, v, err)
		}
	})
	m.POST("/tickets/:id/attachment", self, func(c *gin.Context) {
		id, ok := pathID(c, "id")
		if !ok {
			return
		}
		fh, err := c.FormFile("file")
		if err != nil {
			httpx.Fail(c, domerr.Validation(map[string]string{"file": "attach the file as form field \"file\""}))
			return
		}
		f, err := fh.Open()
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		defer f.Close()
		v, err := h.People.AttachToTicket(c.Request.Context(), actorOf(c), id, fh.Filename, f, fh.Size)
		respond(c, http.StatusCreated, v, err)
	})
	m.GET("/tickets/:id/attachment", self, h.ticketAttachmentURL(false))
}

func (h *Handlers) ticketAttachmentURL(admin bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if id, ok := pathID(c, "id"); ok {
			u, exp, err := h.People.TicketAttachmentURL(c.Request.Context(), actorOf(c), admin, id)
			respond(c, http.StatusOK, gin.H{"url": u, "expires_at": exp}, err)
		}
	}
}

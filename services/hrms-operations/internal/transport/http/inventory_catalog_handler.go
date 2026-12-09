package httptransport

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/domain/inventory"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// catalogRoutes mounts the masters: item groups, items, stores, GST slabs and parties.
func (h *Handlers) catalogRoutes(a *gin.RouterGroup, mw *middleware.Auth) {
	manage := mw.Require("inventory.manage")
	either := mw.RequireAny("inventory.manage", "inventory.issue")
	vouchers := mw.Require("inventory.vouchers.manage")

	a.GET("/groups", either, func(c *gin.Context) {
		v, err := h.Inventory.ListGroups(c.Request.Context(), actorOf(c))
		items(c, v, err)
	})
	a.GET("/items", either, func(c *gin.Context) {
		v, err := h.Inventory.ListItems(c.Request.Context(), actorOf(c))
		items(c, v, err)
	})
	a.GET("/stores", either, func(c *gin.Context) {
		v, err := h.Inventory.ListStores(c.Request.Context(), actorOf(c))
		items(c, v, err)
	})
	a.GET("/gst-slabs", either, func(c *gin.Context) {
		v, err := h.Inventory.ListSlabs(c.Request.Context(), actorOf(c))
		items(c, v, err)
	})
	a.GET("/parties", either, func(c *gin.Context) {
		v, err := h.Inventory.ListParties(c.Request.Context(), actorOf(c), c.Query("party_type"))
		items(c, v, err)
	})

	a.POST("/groups", manage, h.saveGroup(false))
	a.PUT("/groups/:id", manage, h.saveGroup(true))
	a.POST("/items", manage, h.saveItem(false))
	a.PUT("/items/:id", manage, h.saveItem(true))
	a.POST("/stores", manage, h.saveStore(false))
	a.PUT("/stores/:id", manage, h.saveStore(true))
	a.POST("/gst-slabs", vouchers, h.saveSlab(false))
	a.PUT("/gst-slabs/:id", vouchers, h.saveSlab(true))
	a.POST("/parties", vouchers, h.saveParty(false))
	a.PUT("/parties/:id", vouchers, h.saveParty(true))
}

// saveHandler builds a create (201) or update-by-id (200) handler around a save use case.
func saveHandler[In any, Out any](update bool, save func(c *gin.Context, id *uuid.UUID, in In) (Out, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		var key *uuid.UUID
		status := http.StatusCreated
		if update {
			v, ok := pathID(c, "id")
			if !ok {
				return
			}
			key, status = &v, http.StatusOK
		}
		var in In
		if !bind(c, &in) {
			return
		}
		out, err := save(c, key, in)
		respond(c, status, out, err)
	}
}

func (h *Handlers) saveGroup(update bool) gin.HandlerFunc {
	return saveHandler(update, func(c *gin.Context, id *uuid.UUID, in inventory.GroupInput) (inventory.GroupView, error) {
		return h.Inventory.SaveGroup(c.Request.Context(), actorOf(c), id, in)
	})
}

func (h *Handlers) saveItem(update bool) gin.HandlerFunc {
	return saveHandler(update, func(c *gin.Context, id *uuid.UUID, in inventory.ItemInput) (inventory.ItemView, error) {
		return h.Inventory.SaveItem(c.Request.Context(), actorOf(c), id, in)
	})
}

func (h *Handlers) saveStore(update bool) gin.HandlerFunc {
	return saveHandler(update, func(c *gin.Context, id *uuid.UUID, in inventory.StoreInput) (inventory.StoreView, error) {
		return h.Inventory.SaveStore(c.Request.Context(), actorOf(c), id, in)
	})
}

func (h *Handlers) saveSlab(update bool) gin.HandlerFunc {
	return saveHandler(update, func(c *gin.Context, id *uuid.UUID, in inventory.SlabInput) (inventory.SlabView, error) {
		return h.Inventory.SaveSlab(c.Request.Context(), actorOf(c), id, in)
	})
}

func (h *Handlers) saveParty(update bool) gin.HandlerFunc {
	return saveHandler(update, func(c *gin.Context, id *uuid.UUID, in inventory.PartyInput) (inventory.PartyView, error) {
		return h.Inventory.SaveParty(c.Request.Context(), actorOf(c), id, in)
	})
}

package httptransport

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

func (h *Handlers) registerOrg(rg *gin.RouterGroup, mw *middleware.Auth) {
	g := rg.Group("/org", mw.Authenticate(false))
	read, write := mw.Require("org.read"), mw.Require("org.manage")
	s := h.Org

	g.GET("/departments", read, list(s.ListDepartments))
	g.POST("/departments", write, create(s.CreateDepartment))
	g.PUT("/departments/:id", write, update(s.UpdateDepartment))

	g.GET("/designations", read, list(s.ListDesignations))
	g.POST("/designations", write, create(s.CreateDesignation))
	g.PUT("/designations/:id", write, update(s.UpdateDesignation))

	g.GET("/locations", read, list(s.ListLocations))
	g.POST("/locations", write, create(s.CreateLocation))
	g.PUT("/locations/:id", write, update(s.UpdateLocation))

	g.GET("/projects", read, list(s.ListProjects))
	g.POST("/projects", write, create(s.CreateProject))
	g.PUT("/projects/:id", write, update(s.UpdateProject))

	g.GET("/shifts", read, list(s.ListShifts))
	g.POST("/shifts", write, create(s.CreateShift))
	g.PUT("/shifts/:id", write, update(s.UpdateShift))
}

func list[V any](f func(context.Context, domain.Actor) ([]V, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		out, err := f(c.Request.Context(), actorOf(c))
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		if out == nil {
			out = []V{}
		}
		c.JSON(http.StatusOK, gin.H{"items": out})
	}
}

func create[In, V any](f func(context.Context, domain.Actor, In) (*V, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in In
		if err := httpx.Bind(c, &in); err != nil {
			httpx.Fail(c, err)
			return
		}
		out, err := f(c.Request.Context(), actorOf(c), in)
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		c.JSON(http.StatusCreated, out)
	}
}

func update[In, V any](f func(context.Context, domain.Actor, uuid.UUID, In) (*V, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			httpx.Fail(c, httpx.NotFound("not found"))
			return
		}
		var in In
		if err := httpx.Bind(c, &in); err != nil {
			httpx.Fail(c, err)
			return
		}
		out, err := f(c.Request.Context(), actorOf(c), id, in)
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	}
}

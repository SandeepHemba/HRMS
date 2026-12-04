package org

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/backend/internal/httpx"
	"github.com/SandeepHemba/HRMS/backend/internal/middleware"
)

type Handler struct {
	Svc *Service
}

func (h *Handler) Routes(rg *gin.RouterGroup, mw *middleware.Auth) {
	g := rg.Group("/org", mw.Authenticate(false))
	read, write := mw.Require("org.read"), mw.Require("org.manage")

	g.GET("/departments", read, list(h.Svc.ListDepartments))
	g.POST("/departments", write, create(h.Svc.CreateDepartment))
	g.PUT("/departments/:id", write, update(h.Svc.UpdateDepartment))

	g.GET("/designations", read, list(h.Svc.ListDesignations))
	g.POST("/designations", write, create(h.Svc.CreateDesignation))
	g.PUT("/designations/:id", write, update(h.Svc.UpdateDesignation))

	g.GET("/locations", read, list(h.Svc.ListLocations))
	g.POST("/locations", write, create(h.Svc.CreateLocation))
	g.PUT("/locations/:id", write, update(h.Svc.UpdateLocation))

	g.GET("/shifts", read, list(h.Svc.ListShifts))
	g.POST("/shifts", write, create(h.Svc.CreateShift))
	g.PUT("/shifts/:id", write, update(h.Svc.UpdateShift))
}

func list[V any](f func(context.Context, middleware.Principal) ([]V, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		out, err := f(c.Request.Context(), middleware.PrincipalFrom(c))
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

func create[In, V any](f func(context.Context, middleware.Principal, In) (*V, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in In
		if err := httpx.Bind(c, &in); err != nil {
			httpx.Fail(c, err)
			return
		}
		out, err := f(c.Request.Context(), middleware.PrincipalFrom(c), in)
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		c.JSON(http.StatusCreated, out)
	}
}

func update[In, V any](f func(context.Context, middleware.Principal, uuid.UUID, In) (*V, error)) gin.HandlerFunc {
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
		out, err := f(c.Request.Context(), middleware.PrincipalFrom(c), id, in)
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	}
}

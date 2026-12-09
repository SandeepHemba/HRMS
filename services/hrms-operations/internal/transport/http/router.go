// Package httptransport is the Gin HTTP layer of hrms-operations. It binds requests, maps
// the authenticated principal to a domain actor and delegates to the domain services; it
// contains no business rules and no SQL.
package httptransport

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/domain/inventory"
	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/domain/people"
	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// Handlers groups the domain services exposed over HTTP.
type Handlers struct {
	Inventory *inventory.Service
	People    *people.Service
}

// Register mounts every operations route under rg (normally /api/v1).
func (h *Handlers) Register(rg *gin.RouterGroup, mw *middleware.Auth) {
	h.registerInventory(rg, mw)
	h.registerPeople(rg, mw)
}

// registerInventory mounts the administrator and employee self-service inventory routes.
func (h *Handlers) registerInventory(rg *gin.RouterGroup, mw *middleware.Auth) {
	a := rg.Group("/admin/inventory", mw.Authenticate(false))
	h.catalogRoutes(a, mw)
	h.stockRoutes(a, mw)
	h.voucherRoutes(a, mw)
	h.replacementRoutes(a, mw)
	h.selfServiceRoutes(rg, mw)
}

// registerPeople mounts the performance, insurance, announcement, ticket and document routes.
func (h *Handlers) registerPeople(rg *gin.RouterGroup, mw *middleware.Auth) {
	a := rg.Group("/admin/people", mw.Authenticate(false))
	t := rg.Group("/people/team", mw.Authenticate(false), middleware.RequireRole("SUPERVISOR"), mw.Require("perf.team"))
	m := rg.Group("/people", mw.Authenticate(false))
	h.performanceRoutes(a, t, m, mw)
	h.insuranceRoutes(a, m, mw)
	h.announcementRoutes(a, m, mw)
	h.ticketRoutes(a, m, mw)
	h.documentRoutes(a, m, mw)
}

// actorOf maps the authenticated principal to the transport-neutral domain actor.
func actorOf(c *gin.Context) domain.Actor {
	p := middleware.PrincipalFrom(c)
	return domain.Actor{UserID: p.UserID, CompanyID: p.CompanyID, Role: p.Role}
}

// pathID parses a UUID path parameter; a malformed id is a 404.
func pathID(c *gin.Context, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param(name))
	if err != nil {
		httpx.Fail(c, domerr.NotFound("not found"))
		return uuid.Nil, false
	}
	return id, true
}

// queryID parses an optional UUID query parameter; a malformed one is a validation error.
func queryID(c *gin.Context, name string) (*uuid.UUID, bool) {
	v := c.Query(name)
	if v == "" {
		return nil, true
	}
	id, err := uuid.Parse(v)
	if err != nil {
		httpx.Fail(c, domerr.Validation(map[string]string{name: "must be a valid id"}))
		return nil, false
	}
	return &id, true
}

func bind(c *gin.Context, dst any) bool {
	if err := httpx.Bind(c, dst); err != nil {
		httpx.Fail(c, err)
		return false
	}
	return true
}

func paging(c *gin.Context) (int, int, bool) {
	page, size, err := httpx.PageParams(c)
	if err != nil {
		httpx.Fail(c, err)
		return 0, 0, false
	}
	return page, size, true
}

func respond(c *gin.Context, status int, v any, err error) {
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(status, v)
}

func items(c *gin.Context, v any, err error) { respond(c, http.StatusOK, gin.H{"items": v}, err) }

// Package httptransport is the Gin HTTP layer of hrms-workforce. It binds requests,
// maps the authenticated principal to a domain actor and delegates to the domain
// services; it contains no business rules and no SQL.
package httptransport

import (
	"github.com/gin-gonic/gin"

	"github.com/SandeepHemba/HRMS/services/hrms-workforce/internal/domain/employee"
	"github.com/SandeepHemba/HRMS/services/hrms-workforce/internal/domain/org"
	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// Handlers groups the domain services exposed over HTTP.
type Handlers struct {
	Org      *org.Service
	Employee *employee.Service
}

// Register mounts every workforce route under rg (normally /api/v1).
func (h *Handlers) Register(rg *gin.RouterGroup, mw *middleware.Auth) {
	h.registerOrg(rg, mw)
	h.registerEmployees(rg, mw)
}

// actorOf maps the authenticated principal to the transport-neutral domain actor.
func actorOf(c *gin.Context) domain.Actor {
	p := middleware.PrincipalFrom(c)
	return domain.Actor{UserID: p.UserID, CompanyID: p.CompanyID, Role: p.Role}
}

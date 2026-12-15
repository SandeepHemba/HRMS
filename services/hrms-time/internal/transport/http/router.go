// Package httptransport is the Gin HTTP layer of hrms-time. It binds requests, maps the
// authenticated principal to a domain actor and delegates to the domain services; it
// contains no business rules and no SQL.
package httptransport

import (
	"github.com/gin-gonic/gin"

	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/domain/attendance"
	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/domain/attnotify"
	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/domain/inbox"
	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/domain/leave"
	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// Handlers groups the domain services exposed over HTTP.
type Handlers struct {
	Attendance *attendance.Service
	Leave      *leave.Service
	Inbox      *inbox.Service
	AttNotify  *attnotify.Service
}

// Register mounts every time route under rg (normally /api/v1).
func (h *Handlers) Register(rg *gin.RouterGroup, mw *middleware.Auth) {
	h.registerAttendance(rg, mw)
	h.registerLeave(rg, mw)
	h.registerNotifications(rg, mw)
}

// actorOf maps the authenticated principal to the transport-neutral domain actor.
func actorOf(c *gin.Context) domain.Actor {
	p := middleware.PrincipalFrom(c)
	return domain.Actor{UserID: p.UserID, CompanyID: p.CompanyID, Role: p.Role}
}

// Package httptransport is the Gin HTTP layer of hrms-payroll. It binds requests, maps the
// authenticated principal to a domain actor and delegates to the domain services; it
// contains no business rules and no SQL.
package httptransport

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/finance"
	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/insight"
	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// Handlers groups the domain services exposed over HTTP.
type Handlers struct {
	Payroll *payroll.Service
	Finance *finance.Service
	Insight *insight.Service
}

// Register mounts every payroll route under rg (normally /api/v1).
func (h *Handlers) Register(rg *gin.RouterGroup, mw *middleware.Auth) {
	h.registerPayroll(rg, mw)
	h.registerFinance(rg, mw)
	h.insightRoutes(rg, mw)
}

// registerPayroll mounts setup, fixation, runs, payslips and statutory exports.
func (h *Handlers) registerPayroll(rg *gin.RouterGroup, mw *middleware.Auth) {
	h.setupRoutes(rg, mw)
	h.fixationRoutes(rg, mw)
	h.runRoutes(rg, mw)
	h.payslipRoutes(rg, mw)
	h.exportRoutes(rg, mw)
}

// actorOf maps the authenticated principal to the transport-neutral domain actor.
func actorOf(c *gin.Context) domain.Actor {
	p := middleware.PrincipalFrom(c)
	return domain.Actor{UserID: p.UserID, CompanyID: p.CompanyID, Role: p.Role}
}

// pid parses a UUID path parameter; a malformed id is a 404.
func pid(c *gin.Context, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param(name))
	if err != nil {
		httpx.Fail(c, domerr.NotFound("not found"))
		return uuid.Nil, false
	}
	return id, true
}

// respond writes the result of a service call.
func respond(c *gin.Context, status int, v any, err error) {
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(status, v)
}

// bind decodes and validates a JSON body, writing the error response on failure.
func bind(c *gin.Context, dst any) bool {
	if err := httpx.Bind(c, dst); err != nil {
		httpx.Fail(c, err)
		return false
	}
	return true
}

// servePDF sends a generated PDF as a download, or the error.
func servePDF(c *gin.Context, name string, b []byte, err error) {
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="`+name+`"`)
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "application/pdf", b)
}

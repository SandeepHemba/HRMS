// Package httptransport is the Gin HTTP layer of hrms-identity. It binds requests, maps
// the authenticated principal to a domain actor and delegates to the domain services;
// it contains no business rules and no SQL.
package httptransport

import (
	"github.com/gin-gonic/gin"

	"github.com/SandeepHemba/HRMS/services/hrms-identity/internal/domain/admin"
	"github.com/SandeepHemba/HRMS/services/hrms-identity/internal/domain/auth"
	"github.com/SandeepHemba/HRMS/services/hrms-identity/internal/domain/company"
	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// Handlers groups the domain services exposed over HTTP.
type Handlers struct {
	Auth    *auth.Service
	Admin   *admin.Service
	Company *company.Service
}

// Limits are the rate-limit middlewares of the public endpoints.
type Limits struct {
	Auth       gin.HandlerFunc // every public /auth endpoint
	Login      gin.HandlerFunc // /auth/login only
	Onboarding gin.HandlerFunc // /onboarding/*
}

// Register mounts every identity route under rg (normally /api/v1).
func (h *Handlers) Register(rg *gin.RouterGroup, mw *middleware.Auth, l Limits) {
	h.registerAuth(rg, gin.HandlersChain{l.Auth}, l.Login, mw)
	h.registerCompany(rg, gin.HandlersChain{l.Onboarding}, mw)
	h.registerUsers(rg, mw)
}

// actorOf maps the authenticated principal to the transport-neutral domain actor.
func actorOf(c *gin.Context) domain.Actor {
	p := middleware.PrincipalFrom(c)
	return domain.Actor{UserID: p.UserID, CompanyID: p.CompanyID, Role: p.Role}
}

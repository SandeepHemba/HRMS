package auth

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/SandeepHemba/HRMS/backend/internal/httpx"
	"github.com/SandeepHemba/HRMS/backend/internal/middleware"
)

type Handler struct {
	Svc *Service
}

type loginRequest struct {
	CompanyCode string `json:"company_code" binding:"omitempty,max=12"`
	Identifier  string `json:"identifier" binding:"required,max=254"`
	Password    string `json:"password" binding:"required,max=256"`
	TOTPCode    string `json:"totp_code" binding:"omitempty,max=10"`
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token" binding:"required,max=256"`
}

type changePasswordRequest struct {
	CurrentPassword string `json:"current_password" binding:"required,max=256"`
	NewPassword     string `json:"new_password" binding:"required,max=128"`
}

type totpCodeRequest struct {
	Code string `json:"code" binding:"required,len=6,numeric"`
}

type totpDisableRequest struct {
	Password string `json:"password" binding:"required,max=256"`
	Code     string `json:"code" binding:"required,len=6,numeric"`
}

// Routes registers /auth endpoints. public carries rate-limit middleware for
// unauthenticated endpoints; mw provides authentication.
func (h *Handler) Routes(rg *gin.RouterGroup, public gin.HandlersChain, loginLimit gin.HandlerFunc, mw *middleware.Auth) {
	g := rg.Group("/auth")
	pub := g.Group("", public...)
	pub.POST("/login", loginLimit, h.login)
	pub.POST("/refresh", h.refresh)

	// full sessions only
	full := g.Group("", mw.Authenticate(false))
	full.POST("/logout", h.logout)
	full.GET("/me", mw.Require("profile.self.read"), h.me)
	full.POST("/change-password", mw.Require("profile.self.read"), h.changePassword)

	// TOTP enrolment is reachable from a restricted (setup-required) session too
	t := g.Group("/totp", mw.Authenticate(true), mw.Require("auth.totp.manage"))
	t.POST("/setup", h.totpSetup)
	t.POST("/enable", h.totpEnable)
	t.POST("/disable", h.totpDisable)
}

func (h *Handler) login(c *gin.Context) {
	var req loginRequest
	if err := httpx.Bind(c, &req); err != nil {
		httpx.Fail(c, err)
		return
	}
	s, err := h.Svc.Login(c.Request.Context(), LoginInput{
		CompanyCode: req.CompanyCode, Identifier: req.Identifier, Password: req.Password, TOTPCode: req.TOTPCode,
		UserAgent: c.Request.UserAgent(), IP: httpx.ClientIP(c),
	})
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, s)
}

func (h *Handler) refresh(c *gin.Context) {
	var req refreshRequest
	if err := httpx.Bind(c, &req); err != nil {
		httpx.Fail(c, err)
		return
	}
	s, err := h.Svc.Refresh(c.Request.Context(), req.RefreshToken, c.Request.UserAgent(), httpx.ClientIP(c))
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, s)
}

func (h *Handler) logout(c *gin.Context) {
	if err := h.Svc.Logout(c.Request.Context(), middleware.PrincipalFrom(c)); err != nil {
		httpx.Fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) me(c *gin.Context) {
	u, err := h.Svc.Me(c.Request.Context(), middleware.PrincipalFrom(c))
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, u)
}

func (h *Handler) totpSetup(c *gin.Context) {
	out, err := h.Svc.BeginTOTP(c.Request.Context(), middleware.PrincipalFrom(c))
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) totpEnable(c *gin.Context) {
	var req totpCodeRequest
	if err := httpx.Bind(c, &req); err != nil {
		httpx.Fail(c, err)
		return
	}
	access, exp, err := h.Svc.EnableTOTP(c.Request.Context(), middleware.PrincipalFrom(c), req.Code)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"access_token": access, "access_expires_at": exp.UTC().Format(time.RFC3339), "totp_enabled": true})
}

func (h *Handler) totpDisable(c *gin.Context) {
	var req totpDisableRequest
	if err := httpx.Bind(c, &req); err != nil {
		httpx.Fail(c, err)
		return
	}
	if err := h.Svc.DisableTOTP(c.Request.Context(), middleware.PrincipalFrom(c), req.Password, req.Code); err != nil {
		httpx.Fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) changePassword(c *gin.Context) {
	var req changePasswordRequest
	if err := httpx.Bind(c, &req); err != nil {
		httpx.Fail(c, err)
		return
	}
	if err := h.Svc.ChangePassword(c.Request.Context(), middleware.PrincipalFrom(c), req.CurrentPassword, req.NewPassword); err != nil {
		httpx.Fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

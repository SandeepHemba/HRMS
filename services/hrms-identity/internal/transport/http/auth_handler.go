package httptransport

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/SandeepHemba/HRMS/services/hrms-identity/internal/domain/auth"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

type loginRequest struct {
	CompanyCode string `json:"company_code" binding:"omitempty,max=12"`
	Identifier  string `json:"identifier" binding:"required,max=254"`
	Password    string `json:"password" binding:"required,max=256"`
	TOTPCode    string `json:"totp_code" binding:"omitempty,max=10"`
}

type forgotRequest struct {
	CompanyCode string `json:"company_code" binding:"omitempty,max=12"`
	Identifier  string `json:"identifier" binding:"required,max=254"`
}

type resetRequest struct {
	CompanyCode string `json:"company_code" binding:"omitempty,max=12"`
	Identifier  string `json:"identifier" binding:"required,max=254"`
	OTP         string `json:"otp" binding:"required,len=6,numeric"`
	NewPassword string `json:"new_password" binding:"required,max=128"`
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

// registerAuth registers /auth endpoints. public carries rate-limit middleware for
// unauthenticated endpoints; mw provides authentication.
func (h *Handlers) registerAuth(rg *gin.RouterGroup, public gin.HandlersChain, loginLimit gin.HandlerFunc, mw *middleware.Auth) {
	g := rg.Group("/auth")
	pub := g.Group("", public...)
	pub.POST("/login", loginLimit, h.login)
	pub.POST("/refresh", h.refresh)
	pub.POST("/forgot-password", h.forgotPassword)
	pub.POST("/reset-password", h.resetPassword)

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

func (h *Handlers) login(c *gin.Context) {
	var req loginRequest
	if err := httpx.Bind(c, &req); err != nil {
		httpx.Fail(c, err)
		return
	}
	s, err := h.Auth.Login(c.Request.Context(), auth.LoginInput{
		CompanyCode: req.CompanyCode, Identifier: req.Identifier, Password: req.Password, TOTPCode: req.TOTPCode,
		UserAgent: c.Request.UserAgent(), IP: httpx.ClientIP(c),
	})
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, s)
}

func (h *Handlers) refresh(c *gin.Context) {
	var req refreshRequest
	if err := httpx.Bind(c, &req); err != nil {
		httpx.Fail(c, err)
		return
	}
	s, err := h.Auth.Refresh(c.Request.Context(), req.RefreshToken, c.Request.UserAgent(), httpx.ClientIP(c))
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, s)
}

func (h *Handlers) logout(c *gin.Context) {
	if err := h.Auth.Logout(c.Request.Context(), actorOf(c), middleware.PrincipalFrom(c).SessionID); err != nil {
		httpx.Fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handlers) me(c *gin.Context) {
	u, err := h.Auth.Me(c.Request.Context(), actorOf(c))
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, u)
}

func (h *Handlers) totpSetup(c *gin.Context) {
	out, err := h.Auth.BeginTOTP(c.Request.Context(), actorOf(c))
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handlers) totpEnable(c *gin.Context) {
	var req totpCodeRequest
	if err := httpx.Bind(c, &req); err != nil {
		httpx.Fail(c, err)
		return
	}
	access, exp, err := h.Auth.EnableTOTP(c.Request.Context(), actorOf(c), middleware.PrincipalFrom(c).SessionID, req.Code)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"access_token": access, "access_expires_at": exp.UTC().Format(time.RFC3339), "totp_enabled": true})
}

func (h *Handlers) totpDisable(c *gin.Context) {
	var req totpDisableRequest
	if err := httpx.Bind(c, &req); err != nil {
		httpx.Fail(c, err)
		return
	}
	if err := h.Auth.DisableTOTP(c.Request.Context(), actorOf(c), req.Password, req.Code); err != nil {
		httpx.Fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handlers) changePassword(c *gin.Context) {
	var req changePasswordRequest
	if err := httpx.Bind(c, &req); err != nil {
		httpx.Fail(c, err)
		return
	}
	if err := h.Auth.ChangePassword(c.Request.Context(), actorOf(c), req.CurrentPassword, req.NewPassword); err != nil {
		httpx.Fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handlers) forgotPassword(c *gin.Context) {
	var req forgotRequest
	if err := httpx.Bind(c, &req); err != nil {
		httpx.Fail(c, err)
		return
	}
	res, err := h.Auth.ForgotPassword(c.Request.Context(), auth.ForgotInput{CompanyCode: req.CompanyCode, Identifier: req.Identifier, IP: httpx.ClientIP(c)})
	c.Header("Cache-Control", "no-store")
	if err != nil {
		failRetry(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *Handlers) resetPassword(c *gin.Context) {
	var req resetRequest
	if err := httpx.Bind(c, &req); err != nil {
		httpx.Fail(c, err)
		return
	}
	err := h.Auth.ResetPassword(c.Request.Context(), auth.ResetInput{CompanyCode: req.CompanyCode, Identifier: req.Identifier, OTP: req.OTP,
		NewPassword: req.NewPassword, UserAgent: c.Request.UserAgent(), IP: httpx.ClientIP(c)})
	c.Header("Cache-Control", "no-store")
	if err != nil {
		failRetry(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Password updated. Sign in with your new password."})
}

// failRetry adds Retry-After to throttling errors raised by the reset flow.
func failRetry(c *gin.Context, err error) {
	he := httpx.Normalize(err)
	if he.Status == http.StatusTooManyRequests {
		c.Header("Retry-After", he.Details["retry_after"])
		delete(he.Details, "retry_after")
	}
	httpx.Fail(c, he)
}

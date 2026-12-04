package company

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/backend/internal/httpx"
	"github.com/SandeepHemba/HRMS/backend/internal/middleware"
)

type Handler struct {
	Svc *Service
}

type step1Form struct {
	LegalName     string `form:"legal_name" binding:"required"`
	TradeName     string `form:"trade_name" binding:"required"`
	GSTIN         string `form:"gstin" binding:"required"`
	Address       string `form:"registered_address" binding:"required"`
	City          string `form:"city"`
	Pincode       string `form:"pincode"`
	ContactEmail  string `form:"contact_email" binding:"required"`
	ContactMobile string `form:"contact_mobile" binding:"required"`
}

type step2Request struct {
	OnboardingToken string `json:"onboarding_token" binding:"required,max=100"`
	FullName        string `json:"full_name" binding:"required,max=150"`
	Email           string `json:"email" binding:"required,max=254"`
	Mobile          string `json:"mobile" binding:"required,max=20"`
	Password        string `json:"password" binding:"required,max=128"`
}

type decisionRequest struct {
	Reason string `json:"reason" binding:"omitempty,max=500"`
}

// Routes registers onboarding (public, rate-limited) and platform review routes.
func (h *Handler) Routes(rg *gin.RouterGroup, public gin.HandlersChain, mw *middleware.Auth) {
	ob := rg.Group("/onboarding", public...)
	ob.POST("/company", h.step1)
	ob.POST("/admin", h.step2)

	pf := rg.Group("/platform/companies",
		mw.Authenticate(false), middleware.RequireRole("PLATFORM_ADMIN"))
	pf.GET("", mw.Require("platform.company.read"), h.list)
	pf.GET("/:id", mw.Require("platform.company.read"), h.get)
	pf.GET("/:id/gst-certificate", mw.Require("platform.company.read"), h.certificate)
	pf.POST("/:id/approve", mw.Require("platform.company.review"), h.approve)
	pf.POST("/:id/reject", mw.Require("platform.company.review"), h.reject)
}

func (h *Handler) step1(c *gin.Context) {
	var f step1Form
	if err := httpx.BindForm(c, &f); err != nil {
		httpx.Fail(c, err)
		return
	}
	fh, err := c.FormFile("gst_certificate")
	if err != nil {
		httpx.Fail(c, httpx.Validation(map[string]string{"gst_certificate": "required"}))
		return
	}
	res, err := h.Svc.StartOnboarding(c.Request.Context(), Step1Input{
		LegalName: f.LegalName, TradeName: f.TradeName, GSTIN: f.GSTIN, Address: f.Address, City: f.City,
		Pincode: f.Pincode, ContactEmail: f.ContactEmail, ContactMobile: f.ContactMobile, Certificate: fh,
	})
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, res)
}

func (h *Handler) step2(c *gin.Context) {
	var r step2Request
	if err := httpx.Bind(c, &r); err != nil {
		httpx.Fail(c, err)
		return
	}
	res, err := h.Svc.CompleteOnboarding(c.Request.Context(), Step2Input{
		Token: r.OnboardingToken, FullName: r.FullName, Email: r.Email, Mobile: r.Mobile, Password: r.Password,
	})
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, res)
}

func (h *Handler) list(c *gin.Context) {
	limit := clampInt(c.Query("limit"), 1, 100, 25)
	offset := clampInt(c.Query("offset"), 0, 1_000_000, 0)
	out, err := h.Svc.List(c.Request.Context(), middleware.PrincipalFrom(c), c.Query("status"), int32(limit), int32(offset))
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out, "limit": limit, "offset": offset})
}

func (h *Handler) get(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	v, err := h.Svc.Get(c.Request.Context(), middleware.PrincipalFrom(c), id)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, v)
}

func (h *Handler) certificate(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	l, err := h.Svc.CertificateURL(c.Request.Context(), middleware.PrincipalFrom(c), id)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, l)
}

func (h *Handler) approve(c *gin.Context) { h.decide(c, true) }
func (h *Handler) reject(c *gin.Context)  { h.decide(c, false) }

func (h *Handler) decide(c *gin.Context, approve bool) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var r decisionRequest
	if c.Request.ContentLength != 0 {
		if err := httpx.Bind(c, &r); err != nil {
			httpx.Fail(c, err)
			return
		}
	}
	v, err := h.Svc.Decide(c.Request.Context(), middleware.PrincipalFrom(c), id, approve, r.Reason)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, v)
}

func idParam(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpx.Fail(c, httpx.BadRequest("invalid id"))
		return uuid.Nil, false
	}
	return id, true
}

func clampInt(s string, lo, hi, def int) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return max(lo, min(hi, n))
}

package httptransport

import (
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-identity/internal/domain/company"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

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

// registerCompany mounts onboarding (public, rate-limited) and platform review routes.
func (h *Handlers) registerCompany(rg *gin.RouterGroup, public gin.HandlersChain, mw *middleware.Auth) {
	ob := rg.Group("/onboarding", public...)
	ob.POST("/company", h.step1)
	ob.POST("/admin", h.step2)

	pf := rg.Group("/platform/companies",
		mw.Authenticate(false), middleware.RequireRole("PLATFORM_ADMIN"))
	pf.GET("", mw.Require("platform.company.read"), h.listCompanies)
	pf.GET("/:id", mw.Require("platform.company.read"), h.getCompany)
	pf.GET("/:id/gst-certificate", mw.Require("platform.company.read"), h.certificate)
	pf.POST("/:id/approve", mw.Require("platform.company.review"), h.approve)
	pf.POST("/:id/reject", mw.Require("platform.company.review"), h.reject)
}

func (h *Handlers) step1(c *gin.Context) {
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
	res, err := h.Company.StartOnboarding(c.Request.Context(), company.Step1Input{
		LegalName: f.LegalName, TradeName: f.TradeName, GSTIN: f.GSTIN, Address: f.Address, City: f.City,
		Pincode: f.Pincode, ContactEmail: f.ContactEmail, ContactMobile: f.ContactMobile,
		Certificate: &company.Certificate{Filename: fh.Filename, Size: fh.Size, Open: func() (io.ReadCloser, error) { return fh.Open() }},
	})
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, res)
}

func (h *Handlers) step2(c *gin.Context) {
	var r step2Request
	if err := httpx.Bind(c, &r); err != nil {
		httpx.Fail(c, err)
		return
	}
	res, err := h.Company.CompleteOnboarding(c.Request.Context(), company.Step2Input{
		Token: r.OnboardingToken, FullName: r.FullName, Email: r.Email, Mobile: r.Mobile, Password: r.Password,
	})
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, res)
}

func (h *Handlers) listCompanies(c *gin.Context) {
	limit, offset, perr := pageLimitOffset(c)
	if perr != nil {
		httpx.Fail(c, perr)
		return
	}
	out, err := h.Company.List(c.Request.Context(), actorOf(c), c.Query("status"), int32(limit), int32(offset))
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": out, "limit": limit, "offset": offset})
}

func (h *Handlers) getCompany(c *gin.Context) {
	id, ok := companyID(c)
	if !ok {
		return
	}
	v, err := h.Company.Get(c.Request.Context(), actorOf(c), id)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, v)
}

func (h *Handlers) certificate(c *gin.Context) {
	id, ok := companyID(c)
	if !ok {
		return
	}
	l, err := h.Company.CertificateURL(c.Request.Context(), actorOf(c), id)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, l)
}

func (h *Handlers) approve(c *gin.Context) { h.decide(c, true) }
func (h *Handlers) reject(c *gin.Context)  { h.decide(c, false) }

func (h *Handlers) decide(c *gin.Context, approve bool) {
	id, ok := companyID(c)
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
	v, err := h.Company.Decide(c.Request.Context(), actorOf(c), id, approve, r.Reason)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, v)
}

func companyID(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpx.Fail(c, httpx.BadRequest("invalid id"))
		return uuid.Nil, false
	}
	return id, true
}

// pageLimitOffset reads limit (default 20, capped at 100) and offset (default 0); malformed or negative values are rejected.
func pageLimitOffset(c *gin.Context) (limit, offset int, err error) {
	limit, offset = httpx.DefaultPageSize, 0
	if raw := c.Query("limit"); raw != "" {
		n, e := strconv.Atoi(raw)
		if e != nil || n < 1 {
			return 0, 0, httpx.BadRequest("limit must be a positive whole number")
		}
		limit = min(n, httpx.MaxPageSize)
	}
	if raw := c.Query("offset"); raw != "" {
		n, e := strconv.Atoi(raw)
		if e != nil || n < 0 {
			return 0, 0, httpx.BadRequest("offset must be zero or a positive whole number")
		}
		offset = min(n, 1_000_000)
	}
	return
}

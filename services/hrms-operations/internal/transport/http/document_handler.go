package httptransport

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// documentRoutes mounts the employee document vault: admin verification and uploads on
// behalf of an employee, and the employee's own documents.
func (h *Handlers) documentRoutes(a, m *gin.RouterGroup, mw *middleware.Auth) {
	doc := mw.Require("document.manage")

	a.GET("/documents", doc, func(c *gin.Context) {
		emp, ok := queryID(c, "employee_id")
		if !ok {
			return
		}
		if page, size, ok := paging(c); ok {
			v, err := h.People.ListDocuments(c.Request.Context(), actorOf(c), true, emp, c.Query("verified"), page, size)
			items(c, v, err)
		}
	})
	a.GET("/documents/:id/url", doc, h.documentURL(true))
	a.POST("/documents/:id/verify", doc, h.verifyDocument(true))
	a.POST("/documents/:id/unverify", doc, h.verifyDocument(false))
	a.POST("/employee-documents/:employee_id", doc, func(c *gin.Context) {
		if emp, ok := pathID(c, "employee_id"); ok {
			h.uploadDocument(c, &emp)
		}
	})

	ds := mw.Require("document.self")
	m.GET("/documents", ds, func(c *gin.Context) {
		if page, size, ok := paging(c); ok {
			v, err := h.People.ListDocuments(c.Request.Context(), actorOf(c), false, nil, "", page, size)
			items(c, v, err)
		}
	})
	m.POST("/documents", ds, func(c *gin.Context) { h.uploadDocument(c, nil) })
	m.GET("/documents/:id/url", ds, h.documentURL(false))
	m.DELETE("/documents/:id", ds, func(c *gin.Context) {
		if id, ok := pathID(c, "id"); ok {
			if err := h.People.DeleteDocument(c.Request.Context(), actorOf(c), id); err != nil {
				httpx.Fail(c, err)
				return
			}
			c.Status(http.StatusNoContent)
		}
	})
}

func (h *Handlers) documentURL(admin bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if id, ok := pathID(c, "id"); ok {
			u, exp, err := h.People.DocumentURL(c.Request.Context(), actorOf(c), admin, id)
			respond(c, http.StatusOK, gin.H{"url": u, "expires_at": exp}, err)
		}
	}
}

func (h *Handlers) verifyDocument(verified bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if id, ok := pathID(c, "id"); ok {
			v, err := h.People.VerifyDocument(c.Request.Context(), actorOf(c), id, verified)
			respond(c, http.StatusOK, v, err)
		}
	}
}

// uploadDocument handles the multipart vault upload for both the employee (emp == nil) and
// the administrator-on-behalf paths.
func (h *Handlers) uploadDocument(c *gin.Context, emp *uuid.UUID) {
	fh, err := c.FormFile("file")
	if err != nil {
		httpx.Fail(c, domerr.Validation(map[string]string{"file": "attach the file as form field \"file\""}))
		return
	}
	f, err := fh.Open()
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	defer f.Close()
	v, err := h.People.UploadDocument(c.Request.Context(), actorOf(c), emp, c.PostForm("doc_type"), c.PostForm("title"), fh.Filename, f, fh.Size)
	respond(c, http.StatusCreated, v, err)
}

package people

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

type Handler struct{ Svc *Service }

func pid(c *gin.Context, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param(name))
	if err != nil {
		httpx.Fail(c, httpx.NotFound("not found"))
		return uuid.Nil, false
	}
	return id, true
}

func queryID(c *gin.Context, name string) (*uuid.UUID, bool) {
	v := c.Query(name)
	if v == "" {
		return nil, true
	}
	id, err := uuid.Parse(v)
	if err != nil {
		httpx.Fail(c, httpx.Validation(map[string]string{name: "must be a valid id"}))
		return nil, false
	}
	return &id, true
}

func respond(c *gin.Context, status int, v any, err error) {
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(status, v)
}

func items(c *gin.Context, v any, err error) { respond(c, http.StatusOK, gin.H{"items": v}, err) }

func (h *Handler) Routes(rg *gin.RouterGroup, mw *middleware.Auth) {
	p := middleware.PrincipalFrom
	bind := func(c *gin.Context, dst any) bool {
		if err := httpx.Bind(c, dst); err != nil {
			httpx.Fail(c, err)
			return false
		}
		return true
	}
	paging := func(c *gin.Context) (int, int, bool) {
		page, size, err := httpx.PageParams(c)
		if err != nil {
			httpx.Fail(c, err)
			return 0, 0, false
		}
		return page, size, true
	}

	// ---- admin ----
	a := rg.Group("/admin/people", mw.Authenticate(false))
	perf, ins, ann, tkt, doc := mw.Require("perf.manage"), mw.Require("insurance.manage"), mw.Require("announcement.manage"), mw.Require("ticket.manage"), mw.Require("document.manage")

	a.GET("/performance/cycles", perf, func(c *gin.Context) {
		if page, size, ok := paging(c); ok {
			v, err := h.Svc.ListCycles(c.Request.Context(), p(c), page, size)
			items(c, v, err)
		}
	})
	a.POST("/performance/cycles", perf, func(c *gin.Context) {
		var in CycleInput
		if bind(c, &in) {
			v, err := h.Svc.SaveCycle(c.Request.Context(), p(c), nil, in)
			respond(c, http.StatusCreated, v, err)
		}
	})
	a.PUT("/performance/cycles/:id", perf, func(c *gin.Context) {
		id, ok := pid(c, "id")
		var in CycleInput
		if ok && bind(c, &in) {
			v, err := h.Svc.SaveCycle(c.Request.Context(), p(c), &id, in)
			respond(c, http.StatusOK, v, err)
		}
	})
	for _, t := range []struct{ path, to string }{{"activate", "ACTIVE"}, {"close", "CLOSED"}} {
		to := t.to
		a.POST("/performance/cycles/:id/"+t.path, perf, func(c *gin.Context) {
			if id, ok := pid(c, "id"); ok {
				v, err := h.Svc.SetCycleStatus(c.Request.Context(), p(c), id, to)
				respond(c, http.StatusOK, v, err)
			}
		})
	}
	a.GET("/performance/cycles/:id/overview", perf, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		if page, size, ok := paging(c); ok {
			cy, rows, err := h.Svc.Overview(c.Request.Context(), p(c), id, page, size)
			respond(c, http.StatusOK, gin.H{"cycle": cy, "items": rows}, err)
		}
	})

	a.GET("/insurance/policies", ins, func(c *gin.Context) {
		if page, size, ok := paging(c); ok {
			v, err := h.Svc.ListPolicies(c.Request.Context(), p(c), page, size)
			items(c, v, err)
		}
	})
	a.POST("/insurance/policies", ins, func(c *gin.Context) {
		var in PolicyInput
		if bind(c, &in) {
			v, err := h.Svc.SavePolicy(c.Request.Context(), p(c), nil, in)
			respond(c, http.StatusCreated, v, err)
		}
	})
	a.PUT("/insurance/policies/:id", ins, func(c *gin.Context) {
		id, ok := pid(c, "id")
		var in PolicyInput
		if ok && bind(c, &in) {
			v, err := h.Svc.SavePolicy(c.Request.Context(), p(c), &id, in)
			respond(c, http.StatusOK, v, err)
		}
	})
	a.GET("/insurance/enrollments", ins, func(c *gin.Context) {
		pol, ok := queryID(c, "policy_id")
		if !ok {
			return
		}
		if page, size, ok := paging(c); ok {
			v, err := h.Svc.ListEnrollments(c.Request.Context(), p(c), pol, page, size)
			items(c, v, err)
		}
	})
	a.POST("/insurance/enrollments", ins, func(c *gin.Context) {
		var in EnrollInput
		if bind(c, &in) {
			v, err := h.Svc.Enroll(c.Request.Context(), p(c), in)
			respond(c, http.StatusCreated, v, err)
		}
	})
	a.POST("/insurance/enrollments/:id/cancel", ins, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := h.Svc.CancelEnrollment(c.Request.Context(), p(c), id)
			respond(c, http.StatusOK, v, err)
		}
	})

	a.GET("/announcements", ann, func(c *gin.Context) {
		if page, size, ok := paging(c); ok {
			v, err := h.Svc.ListAnnouncements(c.Request.Context(), p(c), page, size)
			items(c, v, err)
		}
	})
	a.POST("/announcements", ann, func(c *gin.Context) {
		var in AnnouncementInput
		if bind(c, &in) {
			v, err := h.Svc.SaveAnnouncement(c.Request.Context(), p(c), nil, in)
			respond(c, http.StatusCreated, v, err)
		}
	})
	a.PUT("/announcements/:id", ann, func(c *gin.Context) {
		id, ok := pid(c, "id")
		var in AnnouncementInput
		if ok && bind(c, &in) {
			v, err := h.Svc.SaveAnnouncement(c.Request.Context(), p(c), &id, in)
			respond(c, http.StatusOK, v, err)
		}
	})
	a.POST("/announcements/:id/withdraw", ann, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := h.Svc.WithdrawAnnouncement(c.Request.Context(), p(c), id)
			respond(c, http.StatusOK, v, err)
		}
	})

	a.GET("/tickets", tkt, func(c *gin.Context) {
		if page, size, ok := paging(c); ok {
			v, err := h.Svc.ListTickets(c.Request.Context(), p(c), true, c.Query("status"), page, size)
			items(c, v, err)
		}
	})
	a.GET("/tickets/:id", tkt, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := h.Svc.GetTicket(c.Request.Context(), p(c), true, id)
			respond(c, http.StatusOK, v, err)
		}
	})
	a.POST("/tickets/:id/messages", tkt, func(c *gin.Context) {
		id, ok := pid(c, "id")
		var in MessageInput
		if ok && bind(c, &in) {
			v, err := h.Svc.PostMessage(c.Request.Context(), p(c), true, id, in)
			respond(c, http.StatusCreated, v, err)
		}
	})
	a.PUT("/tickets/:id", tkt, func(c *gin.Context) {
		id, ok := pid(c, "id")
		var in TicketUpdate
		if ok && bind(c, &in) {
			v, err := h.Svc.UpdateTicket(c.Request.Context(), p(c), id, in)
			respond(c, http.StatusOK, v, err)
		}
	})
	a.GET("/tickets/:id/attachment", tkt, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			u, exp, err := h.Svc.TicketAttachmentURL(c.Request.Context(), p(c), true, id)
			respond(c, http.StatusOK, gin.H{"url": u, "expires_at": exp}, err)
		}
	})

	a.GET("/documents", doc, func(c *gin.Context) {
		emp, ok := queryID(c, "employee_id")
		if !ok {
			return
		}
		if page, size, ok := paging(c); ok {
			v, err := h.Svc.ListDocuments(c.Request.Context(), p(c), true, emp, c.Query("verified"), page, size)
			items(c, v, err)
		}
	})
	a.GET("/documents/:id/url", doc, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			u, exp, err := h.Svc.DocumentURL(c.Request.Context(), p(c), true, id)
			respond(c, http.StatusOK, gin.H{"url": u, "expires_at": exp}, err)
		}
	})
	a.POST("/documents/:id/verify", doc, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := h.Svc.VerifyDocument(c.Request.Context(), p(c), id, true)
			respond(c, http.StatusOK, v, err)
		}
	})
	a.POST("/documents/:id/unverify", doc, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := h.Svc.VerifyDocument(c.Request.Context(), p(c), id, false)
			respond(c, http.StatusOK, v, err)
		}
	})
	a.POST("/employee-documents/:employee_id", doc, func(c *gin.Context) {
		emp, ok := pid(c, "employee_id")
		if !ok {
			return
		}
		h.uploadDoc(c, &emp)
	})

	// ---- supervisor ----
	t := rg.Group("/people/team", mw.Authenticate(false), middleware.RequireRole("SUPERVISOR"), mw.Require("perf.team"))
	t.GET("/performance", func(c *gin.Context) {
		cy, ok := pid2(c)
		if !ok {
			return
		}
		v, err := h.Svc.Team(c.Request.Context(), p(c), cy)
		items(c, v, err)
	})
	t.POST("/performance/goals", func(c *gin.Context) {
		var in GoalInput
		if bind(c, &in) {
			v, err := h.Svc.AssignGoal(c.Request.Context(), p(c), in)
			respond(c, http.StatusCreated, v, err)
		}
	})
	t.PUT("/performance/goals/:id", func(c *gin.Context) {
		id, ok := pid(c, "id")
		var in GoalUpdate
		if ok && bind(c, &in) {
			v, err := h.Svc.UpdateGoal(c.Request.Context(), p(c), id, in, true)
			respond(c, http.StatusOK, v, err)
		}
	})
	t.POST("/performance/reviews/:id/score", func(c *gin.Context) {
		id, ok := pid(c, "id")
		var in ScoreInput
		if ok && bind(c, &in) {
			v, err := h.Svc.Score(c.Request.Context(), p(c), id, in)
			respond(c, http.StatusOK, v, err)
		}
	})

	// ---- self service (employees and supervisors) ----
	m := rg.Group("/people", mw.Authenticate(false))
	m.GET("/performance", mw.Require("perf.self"), func(c *gin.Context) {
		v, err := h.Svc.MyPerformance(c.Request.Context(), p(c))
		items(c, v, err)
	})
	m.PUT("/performance/goals/:id/progress", mw.Require("perf.self"), func(c *gin.Context) {
		id, ok := pid(c, "id")
		var in ProgressInput
		if ok && bind(c, &in) {
			v, err := h.Svc.UpdateGoal(c.Request.Context(), p(c), id, GoalUpdate{ProgressPct: &in.ProgressPct}, false)
			respond(c, http.StatusOK, v, err)
		}
	})
	m.POST("/performance/cycles/:id/self-review", mw.Require("perf.self"), func(c *gin.Context) {
		id, ok := pid(c, "id")
		var in SelfInput
		if ok && bind(c, &in) {
			v, err := h.Svc.SubmitSelf(c.Request.Context(), p(c), id, in)
			respond(c, http.StatusOK, v, err)
		}
	})
	m.GET("/insurance", mw.Require("insurance.self"), func(c *gin.Context) {
		v, err := h.Svc.MyInsurance(c.Request.Context(), p(c))
		items(c, v, err)
	})
	m.PUT("/insurance/:id/nominee", mw.Require("insurance.self"), func(c *gin.Context) {
		id, ok := pid(c, "id")
		var in NomineeInput
		if ok && bind(c, &in) {
			v, err := h.Svc.UpdateNominee(c.Request.Context(), p(c), id, in)
			respond(c, http.StatusOK, v, err)
		}
	})
	m.GET("/announcements", mw.Require("announcement.read"), func(c *gin.Context) {
		if page, size, ok := paging(c); ok {
			v, err := h.Svc.MyAnnouncements(c.Request.Context(), p(c), page, size)
			items(c, v, err)
		}
	})

	ts := mw.Require("ticket.self")
	m.GET("/tickets", ts, func(c *gin.Context) {
		if page, size, ok := paging(c); ok {
			v, err := h.Svc.ListTickets(c.Request.Context(), p(c), false, c.Query("status"), page, size)
			items(c, v, err)
		}
	})
	m.POST("/tickets", ts, func(c *gin.Context) {
		var in TicketInput
		if bind(c, &in) {
			v, err := h.Svc.CreateTicket(c.Request.Context(), p(c), in)
			respond(c, http.StatusCreated, v, err)
		}
	})
	m.GET("/tickets/:id", ts, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := h.Svc.GetTicket(c.Request.Context(), p(c), false, id)
			respond(c, http.StatusOK, v, err)
		}
	})
	m.POST("/tickets/:id/messages", ts, func(c *gin.Context) {
		id, ok := pid(c, "id")
		var in MessageInput
		if ok && bind(c, &in) {
			v, err := h.Svc.PostMessage(c.Request.Context(), p(c), false, id, in)
			respond(c, http.StatusCreated, v, err)
		}
	})
	m.POST("/tickets/:id/attachment", ts, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		fh, err := c.FormFile("file")
		if err != nil {
			httpx.Fail(c, httpx.Validation(map[string]string{"file": "attach the file as form field \"file\""}))
			return
		}
		f, err := fh.Open()
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		defer f.Close()
		v, err := h.Svc.AttachToTicket(c.Request.Context(), p(c), id, fh.Filename, f, fh.Size)
		respond(c, http.StatusCreated, v, err)
	})
	m.GET("/tickets/:id/attachment", ts, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			u, exp, err := h.Svc.TicketAttachmentURL(c.Request.Context(), p(c), false, id)
			respond(c, http.StatusOK, gin.H{"url": u, "expires_at": exp}, err)
		}
	})

	ds := mw.Require("document.self")
	m.GET("/documents", ds, func(c *gin.Context) {
		if page, size, ok := paging(c); ok {
			v, err := h.Svc.ListDocuments(c.Request.Context(), p(c), false, nil, "", page, size)
			items(c, v, err)
		}
	})
	m.POST("/documents", ds, func(c *gin.Context) { h.uploadDoc(c, nil) })
	m.GET("/documents/:id/url", ds, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			u, exp, err := h.Svc.DocumentURL(c.Request.Context(), p(c), false, id)
			respond(c, http.StatusOK, gin.H{"url": u, "expires_at": exp}, err)
		}
	})
	m.DELETE("/documents/:id", ds, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			if err := h.Svc.DeleteDocument(c.Request.Context(), p(c), id); err != nil {
				httpx.Fail(c, err)
				return
			}
			c.Status(http.StatusNoContent)
		}
	})
}

func pid2(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Query("cycle_id"))
	if err != nil {
		httpx.Fail(c, httpx.Validation(map[string]string{"cycle_id": "a cycle id is required"}))
		return uuid.Nil, false
	}
	return id, true
}

// uploadDoc handles the multipart vault upload for both employee (emp == nil) and admin-on-behalf paths.
func (h *Handler) uploadDoc(c *gin.Context, emp *uuid.UUID) {
	fh, err := c.FormFile("file")
	if err != nil {
		httpx.Fail(c, httpx.Validation(map[string]string{"file": "attach the file as form field \"file\""}))
		return
	}
	f, err := fh.Open()
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	defer f.Close()
	v, err := h.Svc.UploadDocument(c.Request.Context(), middleware.PrincipalFrom(c), emp, c.PostForm("doc_type"), c.PostForm("title"), fh.Filename, f, fh.Size)
	respond(c, http.StatusCreated, v, err)
}

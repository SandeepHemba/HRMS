package httptransport

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/domain/people"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// performanceRoutes mounts review cycles (admin), team goals and scoring (supervisor) and
// the self-service appraisal (employees and supervisors).
func (h *Handlers) performanceRoutes(a, t, m *gin.RouterGroup, mw *middleware.Auth) {
	perf := mw.Require("perf.manage")

	a.GET("/performance/cycles", perf, func(c *gin.Context) {
		if page, size, ok := paging(c); ok {
			v, err := h.People.ListCycles(c.Request.Context(), actorOf(c), page, size)
			items(c, v, err)
		}
	})
	a.POST("/performance/cycles", perf, func(c *gin.Context) {
		var in people.CycleInput
		if bind(c, &in) {
			v, err := h.People.SaveCycle(c.Request.Context(), actorOf(c), nil, in)
			respond(c, http.StatusCreated, v, err)
		}
	})
	a.PUT("/performance/cycles/:id", perf, func(c *gin.Context) {
		id, ok := pathID(c, "id")
		var in people.CycleInput
		if ok && bind(c, &in) {
			v, err := h.People.SaveCycle(c.Request.Context(), actorOf(c), &id, in)
			respond(c, http.StatusOK, v, err)
		}
	})
	for _, tr := range []struct{ path, to string }{{"activate", "ACTIVE"}, {"close", "CLOSED"}} {
		to := tr.to
		a.POST("/performance/cycles/:id/"+tr.path, perf, func(c *gin.Context) {
			if id, ok := pathID(c, "id"); ok {
				v, err := h.People.SetCycleStatus(c.Request.Context(), actorOf(c), id, to)
				respond(c, http.StatusOK, v, err)
			}
		})
	}
	a.GET("/performance/cycles/:id/overview", perf, func(c *gin.Context) {
		id, ok := pathID(c, "id")
		if !ok {
			return
		}
		if page, size, ok := paging(c); ok {
			cy, rows, err := h.People.Overview(c.Request.Context(), actorOf(c), id, page, size)
			respond(c, http.StatusOK, gin.H{"cycle": cy, "items": rows}, err)
		}
	})

	// ---- supervisor ----
	t.GET("/performance", func(c *gin.Context) {
		cy, err := uuid.Parse(c.Query("cycle_id"))
		if err != nil {
			httpx.Fail(c, domerr.Validation(map[string]string{"cycle_id": "a cycle id is required"}))
			return
		}
		v, err := h.People.Team(c.Request.Context(), actorOf(c), cy)
		items(c, v, err)
	})
	t.POST("/performance/goals", func(c *gin.Context) {
		var in people.GoalInput
		if bind(c, &in) {
			v, err := h.People.AssignGoal(c.Request.Context(), actorOf(c), in)
			respond(c, http.StatusCreated, v, err)
		}
	})
	t.PUT("/performance/goals/:id", func(c *gin.Context) {
		id, ok := pathID(c, "id")
		var in people.GoalUpdate
		if ok && bind(c, &in) {
			v, err := h.People.UpdateGoal(c.Request.Context(), actorOf(c), id, in, true)
			respond(c, http.StatusOK, v, err)
		}
	})
	t.POST("/performance/reviews/:id/score", func(c *gin.Context) {
		id, ok := pathID(c, "id")
		var in people.ScoreInput
		if ok && bind(c, &in) {
			v, err := h.People.Score(c.Request.Context(), actorOf(c), id, in)
			respond(c, http.StatusOK, v, err)
		}
	})

	// ---- self service ----
	self := mw.Require("perf.self")
	m.GET("/performance", self, func(c *gin.Context) {
		v, err := h.People.MyPerformance(c.Request.Context(), actorOf(c))
		items(c, v, err)
	})
	m.PUT("/performance/goals/:id/progress", self, func(c *gin.Context) {
		id, ok := pathID(c, "id")
		var in people.ProgressInput
		if ok && bind(c, &in) {
			v, err := h.People.UpdateGoal(c.Request.Context(), actorOf(c), id, people.GoalUpdate{ProgressPct: &in.ProgressPct}, false)
			respond(c, http.StatusOK, v, err)
		}
	})
	m.POST("/performance/cycles/:id/self-review", self, func(c *gin.Context) {
		id, ok := pathID(c, "id")
		var in people.SelfInput
		if ok && bind(c, &in) {
			v, err := h.People.SubmitSelf(c.Request.Context(), actorOf(c), id, in)
			respond(c, http.StatusOK, v, err)
		}
	})
}

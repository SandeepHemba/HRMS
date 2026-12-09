package httptransport

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/domain/people"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// insuranceRoutes mounts group-policy administration and the member's own enrollments.
func (h *Handlers) insuranceRoutes(a, m *gin.RouterGroup, mw *middleware.Auth) {
	ins := mw.Require("insurance.manage")

	a.GET("/insurance/policies", ins, func(c *gin.Context) {
		if page, size, ok := paging(c); ok {
			v, err := h.People.ListPolicies(c.Request.Context(), actorOf(c), page, size)
			items(c, v, err)
		}
	})
	a.POST("/insurance/policies", ins, func(c *gin.Context) {
		var in people.PolicyInput
		if bind(c, &in) {
			v, err := h.People.SavePolicy(c.Request.Context(), actorOf(c), nil, in)
			respond(c, http.StatusCreated, v, err)
		}
	})
	a.PUT("/insurance/policies/:id", ins, func(c *gin.Context) {
		id, ok := pathID(c, "id")
		var in people.PolicyInput
		if ok && bind(c, &in) {
			v, err := h.People.SavePolicy(c.Request.Context(), actorOf(c), &id, in)
			respond(c, http.StatusOK, v, err)
		}
	})
	a.GET("/insurance/enrollments", ins, func(c *gin.Context) {
		pol, ok := queryID(c, "policy_id")
		if !ok {
			return
		}
		if page, size, ok := paging(c); ok {
			v, err := h.People.ListEnrollments(c.Request.Context(), actorOf(c), pol, page, size)
			items(c, v, err)
		}
	})
	a.POST("/insurance/enrollments", ins, func(c *gin.Context) {
		var in people.EnrollInput
		if bind(c, &in) {
			v, err := h.People.Enroll(c.Request.Context(), actorOf(c), in)
			respond(c, http.StatusCreated, v, err)
		}
	})
	a.POST("/insurance/enrollments/:id/cancel", ins, func(c *gin.Context) {
		if id, ok := pathID(c, "id"); ok {
			v, err := h.People.CancelEnrollment(c.Request.Context(), actorOf(c), id)
			respond(c, http.StatusOK, v, err)
		}
	})

	self := mw.Require("insurance.self")
	m.GET("/insurance", self, func(c *gin.Context) {
		v, err := h.People.MyInsurance(c.Request.Context(), actorOf(c))
		items(c, v, err)
	})
	m.PUT("/insurance/:id/nominee", self, func(c *gin.Context) {
		id, ok := pathID(c, "id")
		var in people.NomineeInput
		if ok && bind(c, &in) {
			v, err := h.People.UpdateNominee(c.Request.Context(), actorOf(c), id, in)
			respond(c, http.StatusOK, v, err)
		}
	})
}

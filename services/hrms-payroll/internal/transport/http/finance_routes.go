package httptransport

import (
	"github.com/gin-gonic/gin"

	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// financeGroups are the three audiences that share the finance services: administrators act
// on everyone, supervisors on their direct reports, employees on their own records.
type financeGroups struct {
	admin, team, self *gin.RouterGroup

	// administrator permissions
	heads, loans, expenses, anyAdmin gin.HandlerFunc
}

// registerFinance mounts loans, advances, expense claims and full-and-final settlement.
func (h *Handlers) registerFinance(rg *gin.RouterGroup, mw *middleware.Auth) {
	g := financeGroups{
		admin:    rg.Group("/admin/finance", mw.Authenticate(false)),
		team:     rg.Group("/finance/team", mw.Authenticate(false), mw.Require("finance.team.review")),
		self:     rg.Group("/finance", mw.Authenticate(false), mw.Require("finance.self")),
		heads:    mw.Require("finance.heads.manage"),
		loans:    mw.Require("finance.loans.approve"),
		expenses: mw.Require("finance.expenses.approve"),
		anyAdmin: mw.RequireAny("finance.heads.manage", "finance.loans.approve", "finance.expenses.approve"),
	}
	h.loanRoutes(g)
	h.expenseRoutes(g)
	h.fnfRoutes(rg, mw)
}

// items wraps a list result in the {"items": ...} envelope.
func items(c *gin.Context, v any, err error) { respond(c, 200, gin.H{"items": v}, err) }

// bindJSON decodes and validates a JSON body into a new T.
func bindJSON[T any](c *gin.Context) (T, bool) {
	var in T
	if err := httpx.Bind(c, &in); err != nil {
		httpx.Fail(c, err)
		return in, false
	}
	return in, true
}

func notFound(c *gin.Context) { httpx.Fail(c, domerr.NotFound("not found")) }

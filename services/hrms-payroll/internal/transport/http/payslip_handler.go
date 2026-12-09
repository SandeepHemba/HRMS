package httptransport

import (
	"github.com/gin-gonic/gin"

	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// payslipRoutes mounts the employee self-service payslip routes (structure, tax declaration
// and payslips share the /payroll self-service group, see selfServiceRoutes).
func (h *Handlers) payslipRoutes(rg *gin.RouterGroup, mw *middleware.Auth) {
	h.selfServiceRoutes(rg, mw)
}

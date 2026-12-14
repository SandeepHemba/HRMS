package httptransport

import (
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/httpx"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// runRoutes mounts the payroll run state machine DRAFT -> PROCESSED -> LOCKED -> PAID and
// the arrears list.
func (h *Handlers) runRoutes(rg *gin.RouterGroup, mw *middleware.Auth) {
	a := rg.Group("/admin/payroll", mw.Authenticate(false))
	// The closed-month prompt of the attendance screens, for supervisors as well as admins.
	editor := rg.Group("/payroll", mw.Authenticate(false), mw.RequireAny("attendance.verify", "attendance.manage"))
	editor.GET("/closed-period", func(c *gin.Context) {
		v, err := h.Payroll.Period(c.Request.Context(), actorOf(c), c.Query("date"))
		respond(c, 200, v, err)
	})
	editor.POST("/retro-settlement", func(c *gin.Context) {
		var in payroll.SettleInput
		if bind(c, &in) {
			v, err := h.Payroll.SettleRetro(c.Request.Context(), actorOf(c), in)
			respond(c, 200, gin.H{"items": v}, err)
		}
	})
	process, lock := mw.Require("payroll.runs.process"), mw.Require("payroll.runs.lock")

	a.POST("/runs/preview", process, func(c *gin.Context) {
		var in payroll.RunInput
		if bind(c, &in) {
			lines, _ := strconv.ParseBool(c.Query("lines"))
			v, err := h.Payroll.PreviewRun(c.Request.Context(), actorOf(c), in, lines)
			respond(c, 200, v, err)
		}
	})
	a.GET("/runs", process, func(c *gin.Context) {
		v, err := h.Payroll.ListRuns(c.Request.Context(), actorOf(c))
		respond(c, 200, gin.H{"items": v}, err)
	})
	a.POST("/runs", process, func(c *gin.Context) {
		var in payroll.RunInput
		if bind(c, &in) {
			v, err := h.Payroll.CreateRun(c.Request.Context(), actorOf(c), in)
			respond(c, 201, v, err)
		}
	})
	a.GET("/runs/:id", process, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			lines, _ := strconv.ParseBool(c.Query("lines"))
			v, err := h.Payroll.GetRun(c.Request.Context(), actorOf(c), id, lines)
			respond(c, 200, v, err)
		}
	})
	a.GET("/runs/:id/items/:item", process, func(c *gin.Context) {
		rid, ok := pid(c, "id")
		if !ok {
			return
		}
		iid, ok := pid(c, "item")
		if !ok {
			return
		}
		v, err := h.Payroll.GetItem(c.Request.Context(), actorOf(c), rid, iid)
		respond(c, 200, v, err)
	})
	// one-off earnings and deductions on a DRAFT payslip; each change returns the recalculated run
	manual := func(c *gin.Context, status int, fn func(run uuid.UUID, in payroll.ManualInput) (payroll.RunDetail, error)) {
		if id, ok := pid(c, "id"); ok {
			var in payroll.ManualInput
			if bind(c, &in) {
				v, err := fn(id, in)
				respond(c, status, v, err)
			}
		}
	}
	a.POST("/runs/:id/overrides", process, func(c *gin.Context) {
		manual(c, 201, func(run uuid.UUID, in payroll.ManualInput) (payroll.RunDetail, error) {
			return h.Payroll.AddManualLine(c.Request.Context(), actorOf(c), run, in)
		})
	})
	a.PUT("/runs/:id/overrides/:line", process, func(c *gin.Context) {
		if line, ok := pid(c, "line"); ok {
			manual(c, 200, func(run uuid.UUID, in payroll.ManualInput) (payroll.RunDetail, error) {
				return h.Payroll.UpdateManualLine(c.Request.Context(), actorOf(c), run, line, in)
			})
		}
	})
	a.DELETE("/runs/:id/overrides/:line", process, func(c *gin.Context) {
		rid, ok := pid(c, "id")
		if !ok {
			return
		}
		line, ok := pid(c, "line")
		if !ok {
			return
		}
		v, err := h.Payroll.DeleteManualLine(c.Request.Context(), actorOf(c), rid, line)
		respond(c, 200, v, err)
	})
	// hold, un-hold and release the salary on one payslip
	held := func(c *gin.Context, fn func(run, item uuid.UUID) error) {
		rid, ok := pid(c, "id")
		if !ok {
			return
		}
		iid, ok := pid(c, "item")
		if !ok {
			return
		}
		err := fn(rid, iid)
		var v payroll.ItemView
		if err == nil {
			v, err = h.Payroll.GetItem(c.Request.Context(), actorOf(c), rid, iid)
		}
		respond(c, 200, v, err)
	}
	a.POST("/runs/:id/items/:item/hold", process, func(c *gin.Context) {
		var in payroll.HoldInput
		if bind(c, &in) {
			held(c, func(run, item uuid.UUID) error {
				return h.Payroll.HoldSalary(c.Request.Context(), actorOf(c), run, item, in)
			})
		}
	})
	a.DELETE("/runs/:id/items/:item/hold", process, func(c *gin.Context) {
		held(c, func(run, item uuid.UUID) error {
			return h.Payroll.RemoveHold(c.Request.Context(), actorOf(c), run, item)
		})
	})
	a.POST("/runs/:id/items/:item/release", lock, func(c *gin.Context) {
		var in payroll.ReleaseInput
		if bind(c, &in) {
			held(c, func(run, item uuid.UUID) error {
				return h.Payroll.ReleaseSalary(c.Request.Context(), actorOf(c), run, item, in)
			})
		}
	})
	a.POST("/runs/:id/process", process, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := h.Payroll.ProcessRun(c.Request.Context(), actorOf(c), id)
			respond(c, 200, v, err)
		}
	})
	a.POST("/runs/:id/lock", lock, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := h.Payroll.LockRun(c.Request.Context(), actorOf(c), id)
			respond(c, 200, v, err)
		}
	})
	a.POST("/runs/:id/mark-paid", lock, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			var in payroll.PaidInput // optional: payment_mode, payment_reference, paid_on, note
			if c.Request.ContentLength != 0 && !bind(c, &in) {
				return
			}
			v, err := h.Payroll.MarkPaidWith(c.Request.Context(), actorOf(c), id, in)
			respond(c, 200, v, err)
		}
	})
	a.GET("/runs/:id/dispatch", process, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := h.Payroll.DispatchStatus(c.Request.Context(), actorOf(c), id)
			respond(c, 200, v, err)
		}
	})
	a.POST("/runs/:id/dispatch-payslips", lock, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			var in payroll.DispatchInput // optional
			if c.Request.ContentLength != 0 && !bind(c, &in) {
				return
			}
			v, err := h.Payroll.DispatchPayslips(c.Request.Context(), actorOf(c), id, in)
			respond(c, 202, v, err)
		}
	})
	a.GET("/arrears", process, func(c *gin.Context) {
		v, err := h.Payroll.ListArrears(c.Request.Context(), actorOf(c), c.Query("status"))
		respond(c, 200, gin.H{"items": v}, err)
	})

	// Missed salary recovered after payroll was settled (retroactive attendance adjustments).
	a.GET("/retro-adjustments", process, func(c *gin.Context) {
		v, err := h.Payroll.ListRetro(c.Request.Context(), actorOf(c), c.Query("status"))
		respond(c, 200, gin.H{"items": v}, err)
	})
	a.GET("/payments", process, func(c *gin.Context) {
		emp, err := uuid.Parse(c.Query("employee_id"))
		if err != nil {
			httpx.Fail(c, domerr.Validation(map[string]string{"employee_id": "a valid employee id is required"}))
			return
		}
		v, err := h.Payroll.EmployeePayments(c.Request.Context(), actorOf(c), emp)
		respond(c, 200, gin.H{"items": v}, err)
	})
	a.GET("/retro-adjustments/:id/pdf", process, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			b, name, err := h.Payroll.RetroReceiptPDF(c.Request.Context(), actorOf(c), id)
			servePDF(c, name, b, err)
		}
	})
	a.POST("/retro-adjustments/reprice", process, func(c *gin.Context) {
		n, err := h.Payroll.RepriceStaleRetro(c.Request.Context(), actorOf(c))
		respond(c, 200, gin.H{"repriced": n}, err)
	})
	a.GET("/retro-adjustments/:id", process, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := h.Payroll.GetRetro(c.Request.Context(), actorOf(c), id)
			respond(c, 200, v, err)
		}
	})
	// Mode A: pay with the next regular run. Mode B: pay now, off-cycle.
	a.POST("/retro-adjustments/queue", process, func(c *gin.Context) {
		var in payroll.RetroIDs
		if bind(c, &in) {
			v, err := h.Payroll.QueueRetro(c.Request.Context(), actorOf(c), in)
			respond(c, 200, gin.H{"items": v}, err)
		}
	})
	a.POST("/retro-adjustments/pay-off-cycle", lock, func(c *gin.Context) {
		var in payroll.OffCycleBatchInput
		if bind(c, &in) {
			v, err := h.Payroll.PayOffCycle(c.Request.Context(), actorOf(c), in)
			respond(c, 200, gin.H{"items": v}, err)
		}
	})
	a.POST("/retro-adjustments/:id/unqueue", process, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := h.Payroll.UnqueueRetro(c.Request.Context(), actorOf(c), id)
			respond(c, 200, v, err)
		}
	})
	a.POST("/retro-adjustments/:id/dismiss", process, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		var in struct {
			Reason string `json:"reason"`
		}
		if bind(c, &in) {
			v, err := h.Payroll.DismissRetro(c.Request.Context(), actorOf(c), id, in.Reason)
			respond(c, 200, v, err)
		}
	})
	a.POST("/retro-adjustments/:id/pay-off-cycle", lock, func(c *gin.Context) {
		id, ok := pid(c, "id")
		if !ok {
			return
		}
		var in payroll.OffCycleInput
		if bind(c, &in) {
			v, err := h.Payroll.PayOffCycle(c.Request.Context(), actorOf(c), payroll.OffCycleBatchInput{RetroIDs: payroll.RetroIDs{IDs: []uuid.UUID{id}}, OffCycleInput: in})
			if err == nil && len(v) == 1 {
				respond(c, 200, v[0], nil)
				return
			}
			respond(c, 200, nil, err)
		}
	})
	a.POST("/retro-adjustments/:id/reprice", process, func(c *gin.Context) {
		if id, ok := pid(c, "id"); ok {
			v, err := h.Payroll.RepriceRetro(c.Request.Context(), actorOf(c), id)
			respond(c, 200, v, err)
		}
	})
}

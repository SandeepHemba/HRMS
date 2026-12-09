package attendance

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/events"
)

// RegInput is the payload of a regularization request.
type RegInput struct {
	BusinessDate string    `json:"business_date" binding:"required"`
	ReqIn        time.Time `json:"req_in" binding:"required"`
	ReqOut       time.Time `json:"req_out" binding:"required"`
	Reason       string    `json:"reason" binding:"required,max=500"`
}

// RegView is the API shape of a regularization request.
type RegView struct {
	ID           uuid.UUID  `json:"id"`
	EmployeeID   uuid.UUID  `json:"employee_id"`
	EmpCode      string     `json:"emp_code,omitempty"`
	EmployeeName string     `json:"employee_name,omitempty"`
	BusinessDate string     `json:"business_date"`
	ReqIn        time.Time  `json:"req_in"`
	ReqOut       time.Time  `json:"req_out"`
	Reason       string     `json:"reason"`
	Status       string     `json:"status"`
	DecidedAt    *time.Time `json:"decided_at,omitempty"`
	Remarks      *string    `json:"remarks,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

func regView(r Regularization) RegView {
	return RegView{ID: r.ID, EmployeeID: r.EmployeeID, EmpCode: r.EmpCode, EmployeeName: r.EmployeeName, BusinessDate: r.BusinessDate.Format(DateLayout),
		ReqIn: r.ReqIn, ReqOut: r.ReqOut, Reason: r.Reason, Status: r.Status, DecidedAt: r.DecidedAt, Remarks: r.Remarks, CreatedAt: r.CreatedAt}
}

// validateRequest checks the shape of a request before any storage is touched.
func (in RegInput) validateRequest() (bd time.Time, reason string, err error) {
	v := map[string]string{}
	bd, perr := time.Parse(DateLayout, in.BusinessDate)
	if perr != nil {
		v["business_date"] = "use YYYY-MM-DD"
	}
	reason = strings.TrimSpace(in.Reason)
	if len([]rune(reason)) < 5 {
		v["reason"] = "at least 5 characters"
	}
	if !in.ReqOut.After(in.ReqIn) || in.ReqOut.Sub(in.ReqIn) > 24*time.Hour {
		v["req_out"] = "must be after req_in and within 24 hours of it"
	}
	if len(v) > 0 {
		return bd, reason, domerr.Validation(v)
	}
	return bd, reason, nil
}

// checkWindow enforces the date rules of a request against the company calendar and the clock.
func (in RegInput) checkWindow(bd time.Time, loc *time.Location, now time.Time, doj time.Time) error {
	today := dateOnly(now.In(loc))
	if bd.After(today) || bd.Before(today.AddDate(0, 0, -regWindowDays)) {
		return domerr.Validation(map[string]string{"business_date": "must be within the last 14 days and not in the future"})
	}
	if in.ReqIn.In(loc).Format(DateLayout) != bd.Format(DateLayout) {
		return domerr.Validation(map[string]string{"req_in": "must fall on the business date (overnight shifts are filed against the day they started)"})
	}
	if in.ReqIn.After(now.Add(5*time.Minute)) || in.ReqOut.After(now.Add(5*time.Minute)) {
		return domerr.Validation(map[string]string{"req_out": "cannot be in the future"})
	}
	if doj.After(bd) {
		return domerr.Validation(map[string]string{"business_date": "before the date of joining"})
	}
	return nil
}

// Request files a regularization for a past/current business date (D11: overnight
// shifts are regularized against the date the shift started).
func (s *Service) Request(ctx context.Context, a domain.Actor, in RegInput) (*RegView, error) {
	bd, reason, err := in.validateRequest()
	if err != nil {
		return nil, err
	}
	var out RegView
	err = s.UoW.Do(ctx, a, "regularization", func(ctx context.Context, tx Tx) error {
		emp, err := s.employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		co, err := tx.Company(ctx, emp.CompanyID)
		if err != nil {
			return err
		}
		if err := in.checkWindow(bd, companyLoc(co), s.Now(), emp.DOJ); err != nil {
			return err
		}
		n, err := tx.CountOverlapping(ctx, emp.ID, in.ReqIn, in.ReqOut)
		if err != nil {
			return err
		}
		if n > 0 {
			return domerr.Conflict("the requested period overlaps time that is already recorded")
		}
		r, err := tx.InsertRegularization(ctx, NewRegularization{CompanyID: emp.CompanyID, EmployeeID: emp.ID, BusinessDate: bd,
			ReqIn: in.ReqIn, ReqOut: in.ReqOut, Reason: reason})
		if err != nil {
			return err
		}
		out = regView(r)
		ev := baseEvent(emp, bd)
		ev.Reason = reason
		// Approver is the supervisor; companies without one route to the admins.
		ev.To = tx.Recipients(ctx, emp, false, true, false)
		if len(ev.To) == 0 {
			ev.To = tx.Recipients(ctx, emp, false, false, true)
		}
		if err := tx.Publish(ctx, emp.CompanyID, events.SubjectAttRegRequested, ev); err != nil {
			return err
		}
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &emp.CompanyID, Action: "REGULARIZATION_REQUESTED", EntityType: "att_regularization",
			EntityID: r.ID.String(), New: out})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Cancel withdraws the caller's own pending request.
func (s *Service) Cancel(ctx context.Context, a domain.Actor, id uuid.UUID) (*RegView, error) {
	var out RegView
	err := s.UoW.Do(ctx, a, "regularization", func(ctx context.Context, tx Tx) error {
		emp, err := s.employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		r, err := tx.RegularizationForUpdate(ctx, id)
		if err != nil || r.EmployeeID != emp.ID {
			return domain.ErrNoRows
		}
		r, err = tx.CancelRegularization(ctx, id)
		if err != nil {
			return domerr.Conflict("only a pending request can be cancelled")
		}
		out = regView(r)
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &emp.CompanyID, Action: "REGULARIZATION_CANCELLED", EntityType: "att_regularization", EntityID: id.String()})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Decide approves or rejects. Supervisors decide only for direct reports; admins for
// anyone; nobody decides their own request.
func (s *Service) Decide(ctx context.Context, a domain.Actor, id uuid.UUID, approve bool, remarks string) (*RegView, error) {
	remarks = strings.TrimSpace(remarks)
	if !approve && len([]rune(remarks)) < 3 {
		return nil, domerr.Validation(map[string]string{"remarks": "a reason of at least 3 characters is required to reject"})
	}
	var out RegView
	err := s.UoW.Do(ctx, a, "regularization", func(ctx context.Context, tx Tx) error {
		reg, err := tx.RegularizationForUpdate(ctx, id)
		if err != nil {
			return err
		}
		emp, err := tx.EmployeeByID(ctx, reg.EmployeeID)
		if err != nil {
			return err
		}
		if emp.UserID == a.UserID {
			return domerr.Forbidden("you cannot decide your own request")
		}
		if a.Role != RoleCompanyAdmin {
			me, err := tx.EmployeeByUser(ctx, a.UserID)
			if err != nil || emp.SupervisorID == nil || *emp.SupervisorID != me.ID {
				return domain.ErrNoRows // outside the caller's team: same answer as "does not exist"
			}
		}
		if reg.Status != RegPending {
			return domerr.Conflict("this request was already " + strings.ToLower(reg.Status))
		}
		status := RegRejected
		if approve {
			status = RegApproved
		}
		dec, err := tx.DecideRegularization(ctx, id, status, a.UserID, remarks)
		if err != nil {
			return err
		}
		if approve {
			n, err := tx.CountOverlapping(ctx, emp.ID, reg.ReqIn, reg.ReqOut)
			if err != nil {
				return err
			}
			if n > 0 {
				return domerr.Conflict("time has been recorded for this period since the request was made")
			}
			sh := loadShift(ctx, tx, emp.ShiftID)
			if err := tx.InsertRegularizedSession(ctx, RegularizedSession{CompanyID: emp.CompanyID, EmployeeID: emp.ID,
				BusinessDate: reg.BusinessDate, ShiftID: emp.ShiftID, In: reg.ReqIn, Out: reg.ReqOut,
				WorkedMin: int(reg.ReqOut.Sub(reg.ReqIn).Minutes())}); err != nil {
				return err
			}
			if err := tx.CorrectAutoAbsent(ctx, a.UserID, remarks, emp.ID, reg.BusinessDate); err != nil {
				return err
			}
			if err := recompute(ctx, tx, emp.CompanyID, emp.ID, reg.BusinessDate, sh); err != nil {
				return err
			}
		}
		ev := baseEvent(emp, reg.BusinessDate)
		ev.Decision, ev.Remarks = status, remarks
		ev.To = tx.Recipients(ctx, emp, true, false, false)
		if err := tx.Publish(ctx, emp.CompanyID, events.SubjectAttRegDecided, ev); err != nil {
			return err
		}
		out = regView(dec)
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &emp.CompanyID, Action: "REGULARIZATION_" + status, EntityType: "att_regularization",
			EntityID: id.String(), Previous: map[string]any{"status": reg.Status}, New: map[string]any{"status": status}, Reason: remarks})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func validRegStatus(s string) bool {
	switch s {
	case RegPending, RegApproved, RegRejected, RegCancelled:
		return true
	}
	return false
}

// ListRegs returns the caller's view: employees see their own, supervisors their
// team's (mine=true narrows to their own), admins everything.
func (s *Service) ListRegs(ctx context.Context, a domain.Actor, status string, mine bool) ([]RegView, error) {
	if status != "" && !validRegStatus(status) {
		return nil, domerr.Validation(map[string]string{"status": "unknown status"})
	}
	f := RegFilter{Status: status}
	out := []RegView{}
	err := s.UoW.Do(ctx, a, "regularization", func(ctx context.Context, tx Tx) error {
		if a.Role != RoleCompanyAdmin {
			me, err := tx.EmployeeByUser(ctx, a.UserID)
			if err != nil {
				return errNoProfile()
			}
			if a.Role == RoleEmployee || mine {
				f.EmployeeID = &me.ID
			} else {
				f.ScopeSupervisor = &me.ID
			}
		}
		rows, err := tx.ListRegularizations(ctx, f)
		for _, r := range rows {
			out = append(out, regView(r))
		}
		return err
	})
	return out, err
}

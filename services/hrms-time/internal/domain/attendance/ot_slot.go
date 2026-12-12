package attendance

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/timeutil"
)

// Limits of one overtime / extra-work slot.
const (
	OTSlotMinMinutes = 15
	OTSlotMaxMinutes = 16 * 60
	OTSlotAheadDays  = 60
)

// OTSlot is a pre-approved overtime / extra-work window of one employee-day.
type OTSlot struct {
	ID             uuid.UUID
	CompanyID      uuid.UUID
	EmployeeID     uuid.UUID
	EmpCode        string
	EmployeeName   string
	BusinessDate   time.Time
	StartsAt       time.Time
	EndsAt         time.Time
	MaxMinutes     int
	Reason         string
	Status         string
	PayableMinutes int // worked inside the window so far
	CreatedBy      uuid.UUID
}

// OTSlotInput assigns a slot. Times are wall-clock in the company's time zone; an end at or before
// the start means the next day.
type OTSlotInput struct {
	EmployeeID uuid.UUID `json:"employee_id" binding:"required"`
	Date       string    `json:"date" binding:"required"`
	StartTime  string    `json:"start_time" binding:"required"`
	EndTime    string    `json:"end_time" binding:"required"`
	MaxMinutes *int      `json:"max_approved_minutes"`
	Reason     string    `json:"reason" binding:"required,max=500"`
}

// OTSlotView is the API representation of a slot.
type OTSlotView struct {
	ID              uuid.UUID `json:"id"`
	EmployeeID      uuid.UUID `json:"employee_id"`
	EmpCode         string    `json:"emp_code"`
	EmployeeName    string    `json:"employee_name"`
	Date            string    `json:"date"`
	StartsAt        time.Time `json:"starts_at"`
	EndsAt          time.Time `json:"ends_at"`
	MaxMinutes      int       `json:"max_approved_minutes"`
	ApprovedMinutes int       `json:"approved_ot_minutes"`
	Reason          string    `json:"reason"`
	Status          string    `json:"status"`
}

// OTSlotFilter narrows the slot list; ScopeSupervisor limits it to direct reports and Own to one person.
type OTSlotFilter struct {
	From, To        time.Time
	EmployeeID      *uuid.UUID
	ScopeSupervisor *uuid.UUID
}

func otView(s OTSlot) OTSlotView {
	return OTSlotView{ID: s.ID, EmployeeID: s.EmployeeID, EmpCode: s.EmpCode, EmployeeName: s.EmployeeName, Date: s.BusinessDate.Format(DateLayout),
		StartsAt: s.StartsAt, EndsAt: s.EndsAt, MaxMinutes: s.MaxMinutes, ApprovedMinutes: s.PayableMinutes, Reason: s.Reason, Status: s.Status}
}

func slotClock(field, v string) (int, error) {
	t, err := time.Parse("15:04", v)
	if err != nil {
		return 0, domerr.Validation(map[string]string{field: "use HH:MM"})
	}
	return t.Hour()*60 + t.Minute(), nil
}

// otTarget resolves whom the actor may give extra work: an admin anyone, a supervisor a direct report.
func otTarget(ctx context.Context, tx Tx, a domain.Actor, empID uuid.UUID) (Employee, error) {
	if a.Role == RoleCompanyAdmin {
		return tx.EmployeeByID(ctx, empID)
	}
	return supervisorTarget(ctx, tx, a, empID)
}

func errPayrollClosed() error {
	return domerr.Conflict("payroll for that date is already processed, so overtime can no longer be approved or withdrawn for it")
}

// AssignOTSlot pre-approves an overtime window for one employee-day.
func (s *Service) AssignOTSlot(ctx context.Context, a domain.Actor, in OTSlotInput) (*OTSlotView, error) {
	bd, err := time.Parse(DateLayout, in.Date)
	if err != nil {
		return nil, domerr.Validation(map[string]string{"date": "use YYYY-MM-DD"})
	}
	from, err := slotClock("start_time", in.StartTime)
	if err != nil {
		return nil, err
	}
	to, err := slotClock("end_time", in.EndTime)
	if err != nil {
		return nil, err
	}
	if to <= from {
		to += 24 * 60
	}
	span := to - from
	if span < OTSlotMinMinutes || span > OTSlotMaxMinutes {
		return nil, domerr.Validation(map[string]string{"end_time": "a slot lasts between 15 minutes and 16 hours"})
	}
	max := span
	if in.MaxMinutes != nil {
		if *in.MaxMinutes < 1 || *in.MaxMinutes > span {
			return nil, domerr.Validation(map[string]string{"max_approved_minutes": "must be between 1 and the slot's length"})
		}
		max = *in.MaxMinutes
	}
	reason := strings.TrimSpace(in.Reason)
	if len(reason) < 3 {
		return nil, domerr.Validation(map[string]string{"reason": "give a reason of 3 to 500 characters"})
	}
	var out OTSlotView
	err = s.UoW.Do(ctx, a, "overtime slot", func(ctx context.Context, tx Tx) error {
		emp, err := otTarget(ctx, tx, a, in.EmployeeID)
		if err != nil {
			return err
		}
		co, err := tx.Company(ctx, emp.CompanyID)
		if err != nil {
			return err
		}
		today := dateOnly(s.Now().In(companyLoc(co)))
		switch {
		case bd.Before(emp.DOJ):
			return domerr.Validation(map[string]string{"date": "before the employee's date of joining"})
		case bd.After(today.AddDate(0, 0, OTSlotAheadDays)):
			return domerr.Validation(map[string]string{"date": "at most 60 days ahead"})
		case a.Role != RoleCompanyAdmin && bd.Before(today.AddDate(0, 0, -SupervisorLookbackDays)):
			return domerr.Validation(map[string]string{"date": "supervisors can only approve overtime for the last 45 days"})
		}
		if closed, err := tx.PayrollClosed(ctx, bd); err != nil {
			return err
		} else if closed {
			return errPayrollClosed()
		}
		// on a working day the shift itself is never overtime
		rest, err := tx.RestDay(ctx, emp.ID, bd)
		if err != nil {
			return err
		}
		if !rest && emp.ShiftID != nil {
			sh, err := tx.Shift(ctx, *emp.ShiftID)
			if err != nil {
				return err
			}
			end := sh.EndMin
			if end <= sh.StartMin {
				end += 24 * 60
			}
			if from < end && to > sh.StartMin {
				return domerr.Validation(map[string]string{"start_time": "on a working day the slot must be outside shift hours (" +
					timeutil.DisplayClock(sh.StartMin) + " to " + timeutil.DisplayClock(sh.EndMin) + ")"})
			}
		}
		day := time.Date(bd.Year(), bd.Month(), bd.Day(), 0, 0, 0, 0, companyLoc(co))
		slot, err := tx.InsertOTSlot(ctx, OTSlot{CompanyID: emp.CompanyID, EmployeeID: emp.ID, BusinessDate: bd,
			StartsAt: day.Add(time.Duration(from) * time.Minute), EndsAt: day.Add(time.Duration(to) * time.Minute), MaxMinutes: max, Reason: reason, CreatedBy: a.UserID})
		if err != nil {
			return err
		}
		slot.EmpCode, slot.EmployeeName = emp.EmpCode, strings.TrimSpace(emp.FirstName+" "+emp.LastName)
		out = otView(slot)
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &emp.CompanyID, Action: "OVERTIME_SLOT_ASSIGNED", EntityType: "att_ot_slots",
			EntityID: slot.ID.String(), New: map[string]any{"date": in.Date, "start": in.StartTime, "end": in.EndTime, "max_minutes": max}, Reason: reason})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// CancelOTSlot withdraws an approved slot while payroll for its date is still open.
func (s *Service) CancelOTSlot(ctx context.Context, a domain.Actor, id uuid.UUID) error {
	return s.UoW.Do(ctx, a, "overtime slot", func(ctx context.Context, tx Tx) error {
		slot, err := tx.OTSlotByID(ctx, id)
		if err != nil {
			return err
		}
		emp, err := otTarget(ctx, tx, a, slot.EmployeeID)
		if err != nil {
			return err
		}
		if closed, err := tx.PayrollClosed(ctx, slot.BusinessDate); err != nil {
			return err
		} else if closed {
			return errPayrollClosed()
		}
		ok, err := tx.CancelOTSlot(ctx, id, a.UserID)
		if err != nil {
			return err
		}
		if !ok {
			return domerr.Conflict("this slot is already cancelled")
		}
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &emp.CompanyID, Action: "OVERTIME_SLOT_CANCELLED", EntityType: "att_ot_slots", EntityID: id.String()})
	})
}

// OTSlots lists approved slots: an admin sees the company's, a supervisor their direct reports', anyone
// else only their own.
func (s *Service) OTSlots(ctx context.Context, a domain.Actor, from, to time.Time) ([]OTSlotView, error) {
	out := []OTSlotView{}
	err := s.UoW.Do(ctx, a, "overtime slots", func(ctx context.Context, tx Tx) error {
		f := OTSlotFilter{From: from, To: to}
		switch a.Role {
		case RoleCompanyAdmin:
		case RoleSupervisor:
			me, err := tx.EmployeeByUser(ctx, a.UserID)
			if err != nil {
				return err
			}
			f.ScopeSupervisor = &me.ID
		default:
			me, err := s.employeeOf(ctx, tx, a)
			if err != nil {
				return err
			}
			f.EmployeeID = &me.ID
		}
		rows, err := tx.ListOTSlots(ctx, f)
		for _, r := range rows {
			out = append(out, otView(r))
		}
		return err
	})
	return out, err
}

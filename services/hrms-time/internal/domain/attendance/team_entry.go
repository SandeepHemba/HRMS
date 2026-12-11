package attendance

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/events"
)

// SupervisorLookbackDays is how far back a supervisor may verify or enter attendance (Tier 2).
const SupervisorLookbackDays = 45

// VerifyInput asks to verify an existing attendance day of a direct report.
type VerifyInput struct {
	EmployeeID   uuid.UUID `json:"employee_id" binding:"required"`
	BusinessDate string    `json:"business_date" binding:"required"`
	Note         string    `json:"note" binding:"max=500"`
}

// EntryInput adds or corrects a direct report's attendance day.
type EntryInput struct {
	EmployeeID      uuid.UUID  `json:"employee_id" binding:"required"`
	BusinessDate    string     `json:"business_date" binding:"required"`
	Status          string     `json:"status" binding:"required"`
	InTime          *time.Time `json:"in_time"`
	OutTime         *time.Time `json:"out_time"`
	Reason          string     `json:"reason" binding:"required,max=500"`
	ClientReference string     `json:"client_reference" binding:"max=200"`
}

// TeamEntryResult is the outcome of a verify or entry.
type TeamEntryResult struct {
	Action string  `json:"action"` // ADD | UPDATE | VERIFY
	Day    DayView `json:"day"`
}

// supervisorTarget resolves the employee a supervisor may act on: only a direct report, never
// oneself. Anyone else is indistinguishable from "does not exist".
func supervisorTarget(ctx context.Context, tx Tx, a domain.Actor, empID uuid.UUID) (Employee, error) {
	if a.Role != RoleSupervisor {
		return Employee{}, domerr.Forbidden("only a supervisor can verify or enter a team's attendance")
	}
	emp, err := tx.EmployeeByID(ctx, empID)
	if err != nil {
		return Employee{}, err
	}
	if emp.UserID == a.UserID {
		return Employee{}, domerr.Forbidden("you cannot verify or enter your own attendance")
	}
	me, err := tx.EmployeeByUser(ctx, a.UserID)
	if err != nil || emp.SupervisorID == nil || *emp.SupervisorID != me.ID {
		return Employee{}, domain.ErrNoRows
	}
	return emp, nil
}

// checkSupervisorDate enforces the Tier 2 window: not in the future, not before the date of
// joining, not older than SupervisorLookbackDays (company calendar).
func (s *Service) checkSupervisorDate(raw string, co Company, doj time.Time) (time.Time, error) {
	bd, err := time.Parse(DateLayout, raw)
	if err != nil {
		return bd, domerr.Validation(map[string]string{"business_date": "use YYYY-MM-DD"})
	}
	today := dateOnly(s.Now().In(companyLoc(co)))
	switch {
	case bd.After(today):
		return bd, domerr.Validation(map[string]string{"business_date": "cannot be in the future"})
	case bd.Before(today.AddDate(0, 0, -SupervisorLookbackDays)):
		return bd, domerr.Validation(map[string]string{"business_date": "supervisors can only verify or enter the last 45 days; ask your admin for older dates"})
	case doj.After(bd):
		return bd, domerr.Validation(map[string]string{"business_date": "before the employee's date of joining"})
	}
	return bd, nil
}

func (s *Service) teamEvent(ctx context.Context, tx Tx, emp Employee, bd time.Time, subject, status, reason string) error {
	ev := baseEvent(emp, bd)
	ev.Decision, ev.Reason = status, reason
	ev.To = tx.Recipients(ctx, emp, true, false, false)
	return tx.Publish(ctx, emp.CompanyID, subject, ev)
}

func viewOf(ctx context.Context, tx Tx, emp Employee, bd time.Time) (DayView, error) {
	r, err := tx.DailyOn(ctx, emp.ID, bd)
	if err != nil {
		return DayView{}, err
	}
	r.EmpCode, r.EmployeeName = emp.EmpCode, strings.TrimSpace(emp.FirstName+" "+emp.LastName)
	return dayView(r), nil
}

// VerifyDay lets a supervisor confirm an existing day of a direct report. Status, times and
// the origin (a punch stays EMPLOYEE_PUNCH) are untouched; who verified it and when is recorded.
func (s *Service) VerifyDay(ctx context.Context, a domain.Actor, in VerifyInput) (*TeamEntryResult, error) {
	note := strings.TrimSpace(in.Note)
	var out TeamEntryResult
	err := s.UoW.Do(ctx, a, "attendance verification", func(ctx context.Context, tx Tx) error {
		emp, err := supervisorTarget(ctx, tx, a, in.EmployeeID)
		if err != nil {
			return err
		}
		co, err := tx.Company(ctx, emp.CompanyID)
		if err != nil {
			return err
		}
		bd, err := s.checkSupervisorDate(in.BusinessDate, co, emp.DOJ)
		if err != nil {
			return err
		}
		cur, err := tx.DailyOn(ctx, emp.ID, bd)
		if err != nil {
			if errors.Is(err, domain.ErrNoRows) {
				return domerr.Conflict("no attendance is recorded for that day; add it with an entry instead")
			}
			return err
		}
		if err := tx.MarkVerified(ctx, emp.ID, bd, a.UserID, note); err != nil {
			return err
		}
		src := cur.Source
		if src == "" {
			src = SourcePunch
		}
		reason := note
		if len(reason) < 3 {
			reason = "Verified by supervisor"
		}
		if err := tx.InsertDailyHistory(ctx, DailyHistoryEntry{CompanyID: emp.CompanyID, EmployeeID: emp.ID, BusinessDate: bd, Action: HistoryVerify,
			OldStatus: cur.Status, NewStatus: cur.Status, OldSource: src, NewSource: src, OldFirstIn: cur.FirstIn, OldLastOut: cur.LastOut,
			NewFirstIn: cur.FirstIn, NewLastOut: cur.LastOut, Reason: reason, ActorID: a.UserID}); err != nil {
			return err
		}
		if err := s.teamEvent(ctx, tx, emp, bd, events.SubjectAttVerified, cur.Status, note); err != nil {
			return err
		}
		if err := tx.Audit(ctx, domain.AuditEntry{CompanyID: &emp.CompanyID, Action: "ATTENDANCE_VERIFIED", EntityType: "att_daily",
			EntityID: emp.ID.String() + "/" + bd.Format(DateLayout), Previous: map[string]any{"status": cur.Status, "source": src},
			New: map[string]any{"status": cur.Status, "source": src}, Reason: reason}); err != nil {
			return err
		}
		v, err := viewOf(ctx, tx, emp, bd)
		out = TeamEntryResult{Action: HistoryVerify, Day: v}
		return err
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// EnterDay lets a supervisor add or correct a direct report's day (source SUPERVISOR_ENTRY). A
// mandatory reason is kept in the history; the day is never overwritten by later punch roll-ups.
func (s *Service) EnterDay(ctx context.Context, a domain.Actor, in EntryInput) (*TeamEntryResult, error) {
	var out TeamEntryResult
	err := s.UoW.Do(ctx, a, "attendance entry", func(ctx context.Context, tx Tx) error {
		emp, err := supervisorTarget(ctx, tx, a, in.EmployeeID)
		if err != nil {
			return err
		}
		co, err := tx.Company(ctx, emp.CompanyID)
		if err != nil {
			return err
		}
		bd, err := s.checkSupervisorDate(in.BusinessDate, co, emp.DOJ)
		if err != nil {
			return err
		}
		m := ManualDay{CompanyID: emp.CompanyID, EmployeeID: emp.ID, BusinessDate: bd, Status: in.Status, In: in.InTime, Out: in.OutTime,
			Source: SourceSupervisorEntry, Reason: in.Reason, ClientReference: strings.TrimSpace(in.ClientReference), ActorID: a.UserID}
		if err := ValidateManualDay(m); err != nil {
			return err
		}
		if m.In != nil {
			loc := companyLoc(co)
			if m.In.In(loc).Format(DateLayout) != bd.Format(DateLayout) {
				return domerr.Validation(map[string]string{"in_time": "must fall on the business date"})
			}
			if m.Out.Sub(*m.In) > 24*time.Hour {
				return domerr.Validation(map[string]string{"out_time": "must be within 24 hours of the in time"})
			}
			if lim := s.Now().Add(5 * time.Minute); m.In.After(lim) || m.Out.After(lim) {
				return domerr.Validation(map[string]string{"out_time": "cannot be in the future"})
			}
		}
		prev, _ := tx.DailyOn(ctx, emp.ID, bd)
		action, err := RecordManualDay(ctx, tx, m)
		if err != nil {
			return err
		}
		if err := s.teamEvent(ctx, tx, emp, bd, events.SubjectAttOverridden, m.Status, strings.TrimSpace(m.Reason)); err != nil {
			return err
		}
		if err := tx.Audit(ctx, domain.AuditEntry{CompanyID: &emp.CompanyID, Action: "ATTENDANCE_" + action, EntityType: "att_daily",
			EntityID: emp.ID.String() + "/" + bd.Format(DateLayout), Previous: map[string]any{"status": prev.Status, "source": prev.Source},
			New: map[string]any{"status": m.Status, "source": m.Source}, Reason: strings.TrimSpace(m.Reason)}); err != nil {
			return err
		}
		v, err := viewOf(ctx, tx, emp, bd)
		out = TeamEntryResult{Action: action, Day: v}
		return err
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

package leave

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/events"
)

const (
	// DateLayout is the wire format of dates.
	DateLayout   = "2006-01-02"
	backdateDays = 30
	horizonDays  = 366
)

// Service implements leave. Clock is injectable for tests; nil = wall clock.
type Service struct {
	UoW   UnitOfWork
	Clock func() time.Time
}

// Now is the service's current time.
func (s *Service) Now() time.Time {
	if s.Clock != nil {
		return s.Clock()
	}
	return time.Now()
}

func dateOnly(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func companyOf(a domain.Actor) (uuid.UUID, error) {
	if a.CompanyID == nil {
		return uuid.Nil, domerr.Forbidden("a company context is required")
	}
	return *a.CompanyID, nil
}

func ptr[T any](v T) *T { return &v }

// ApplyInput is the payload of a leave request or preview.
type ApplyInput struct {
	LeaveTypeID uuid.UUID `json:"leave_type_id" binding:"required"`
	FromDate    string    `json:"from_date" binding:"required"`
	ToDate      string    `json:"to_date"` // defaults to from_date
	HalfDay     string    `json:"half_day" binding:"omitempty,oneof=NONE FIRST SECOND"`
	Reason      string    `json:"reason" binding:"required,max=500"`
}

// Preview is what a request would cost, without filing it.
type Preview struct {
	LeaveType string   `json:"leave_type"`
	Days      float64  `json:"days"`
	Dates     []string `json:"dates"`
	Tracked   bool     `json:"tracked"`
	Balance   *float64 `json:"balance,omitempty"`
	Remaining *float64 `json:"remaining,omitempty"`
}

// AppView is the API shape of a leave application.
type AppView struct {
	ID           uuid.UUID  `json:"id"`
	EmployeeID   uuid.UUID  `json:"employee_id"`
	EmpCode      string     `json:"emp_code,omitempty"`
	EmployeeName string     `json:"employee_name,omitempty"`
	LeaveTypeID  uuid.UUID  `json:"leave_type_id"`
	LeaveType    string     `json:"leave_type,omitempty"`
	FromDate     string     `json:"from_date"`
	ToDate       string     `json:"to_date"`
	HalfDay      string     `json:"half_day"`
	Days         float64    `json:"days"`
	Reason       string     `json:"reason"`
	Status       string     `json:"status"`
	DecidedAt    *time.Time `json:"decided_at,omitempty"`
	Remarks      *string    `json:"remarks,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	AppliedBy    string     `json:"applied_by,omitempty"`
	DecidedBy    string     `json:"decided_by,omitempty"` // approved, rejected or cancelled by
}

func appView(a Application) AppView {
	return AppView{ID: a.ID, EmployeeID: a.EmployeeID, EmpCode: a.EmpCode, EmployeeName: a.EmployeeName, LeaveTypeID: a.LeaveTypeID, LeaveType: a.TypeName,
		FromDate: a.From.Format(DateLayout), ToDate: a.To.Format(DateLayout), HalfDay: a.Half, Days: a.Days, Reason: a.Reason, Status: a.Status,
		DecidedAt: a.DecidedAt, Remarks: a.Remarks, CreatedAt: a.CreatedAt, AppliedBy: a.AppliedByName, DecidedBy: a.DecidedByName}
}

func (s *Service) employeeOf(ctx context.Context, tx Tx, a domain.Actor) (Employee, error) {
	e, err := tx.EmployeeByUser(ctx, a.UserID)
	if err != nil {
		return Employee{}, errNoProfile()
	}
	if e.Status != StatusActive && e.Status != StatusOnNotice {
		return Employee{}, domerr.Forbidden("your employment status does not allow leave requests")
	}
	return e, nil
}

func companyToday(ctx context.Context, tx Tx, companyID uuid.UUID, now time.Time) (time.Time, error) {
	tz, err := tx.CompanyTimezone(ctx, companyID)
	if err != nil {
		return time.Time{}, err
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	return dateOnly(now.In(loc)), nil
}

type planned struct {
	typ     Type
	plan    DayPlan
	from    time.Time
	to      time.Time
	half    string
	balance float64
}

// parseRequest validates the shape of a request (dates, reason, half-day choice).
func parseRequest(in ApplyInput) (from, to time.Time, half string, err error) {
	v := map[string]string{}
	from, e1 := time.Parse(DateLayout, in.FromDate)
	if e1 != nil {
		v["from_date"] = "use YYYY-MM-DD"
	}
	to = from
	if in.ToDate != "" {
		var e2 error
		if to, e2 = time.Parse(DateLayout, in.ToDate); e2 != nil {
			v["to_date"] = "use YYYY-MM-DD"
		}
	}
	if n := len([]rune(strings.TrimSpace(in.Reason))); n < 3 {
		v["reason"] = "at least 3 characters"
	}
	half = HalfNone
	if in.HalfDay != "" {
		half = in.HalfDay
	}
	if len(v) > 0 {
		return from, to, half, domerr.Validation(v)
	}
	return from, to, half, nil
}

// checkRules applies the leave type's rules and the calendar window to a well-formed
// request. today is the current date in the company's time zone.
func checkRules(from, to time.Time, half string, typ Type, emp Employee, today time.Time) error {
	v := map[string]string{}
	switch {
	case to.Before(from):
		v["to_date"] = "cannot be before from_date"
	case from.Year() != to.Year():
		v["to_date"] = "a request cannot span two calendar years; submit one request per year"
	case half != HalfNone && !from.Equal(to):
		v["half_day"] = "a half day needs from_date = to_date"
	case half != HalfNone && !typ.HalfDayAllowed:
		v["half_day"] = "this leave type does not allow half days"
	case from.Before(dateOnly(emp.DOJ)):
		v["from_date"] = "before the date of joining"
	}
	if from.Before(today.AddDate(0, 0, -backdateDays)) {
		v["from_date"] = fmt.Sprintf("leave can be back-dated by at most %d days", backdateDays)
	}
	if to.After(today.AddDate(0, 0, horizonDays)) {
		v["to_date"] = "too far in the future"
	}
	if len(v) > 0 {
		return domerr.Validation(v)
	}
	return nil
}

// plan validates a request against the type's rules, the calendar and the balance.
func (s *Service) plan(ctx context.Context, tx Tx, emp Employee, in ApplyInput) (*planned, error) {
	typ, err := tx.GetType(ctx, in.LeaveTypeID)
	if err != nil || !typ.Active {
		return nil, domerr.Validation(map[string]string{"leave_type_id": "unknown or inactive leave type"})
	}
	if typ.Gender != nil && (emp.Gender == nil || *emp.Gender != *typ.Gender) {
		return nil, domerr.Validation(map[string]string{"leave_type_id": "this leave type is not available to you"})
	}
	from, to, half, err := parseRequest(in)
	if err != nil {
		return nil, err
	}
	today, err := companyToday(ctx, tx, emp.CompanyID, s.Now())
	if err != nil {
		return nil, err
	}
	if err := checkRules(from, to, half, typ, emp, today); err != nil {
		return nil, err
	}

	hd, err := tx.PublicHolidayDates(ctx, from, to, emp.LocationID)
	if err != nil {
		return nil, err
	}
	holidays := make(map[time.Time]bool, len(hd))
	for _, d := range hd {
		holidays[dateOnly(d)] = true
	}
	weeklyOff := []int16{0}
	if emp.ShiftID != nil {
		if off, err := tx.WeeklyOff(ctx, *emp.ShiftID); err == nil {
			weeklyOff = off
		}
	}
	plan, err := CountDays(from, to, half, weeklyOff, holidays, typ.CountWeeklyOffs)
	if err != nil {
		return nil, domerr.Validation(map[string]string{"from_date": err.Error()})
	}
	if typ.MaxConsecutiveDays != nil && plan.Days > float64(*typ.MaxConsecutiveDays) {
		return nil, domerr.Validation(map[string]string{"to_date": fmt.Sprintf("%s allows at most %d consecutive days", typ.Name, *typ.MaxConsecutiveDays)})
	}
	pl := &planned{typ: typ, plan: plan, from: from, to: to, half: half}
	if typ.Tracked {
		if pl.balance, err = tx.Balance(ctx, emp.ID, typ.ID, from.Year()); err != nil {
			return nil, err
		}
		if plan.Days > pl.balance {
			return nil, domerr.Validation(map[string]string{"leave_type_id": fmt.Sprintf("insufficient %s balance: %.1f day(s) available, %.1f requested", typ.Name, pl.balance, plan.Days)})
		}
	}
	return pl, nil
}

// Preview reports what a request would cost without filing it.
func (s *Service) Preview(ctx context.Context, a domain.Actor, in ApplyInput) (*Preview, error) {
	var out Preview
	err := s.UoW.Do(ctx, a, "leave", func(ctx context.Context, tx Tx) error {
		emp, err := s.employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		pl, err := s.plan(ctx, tx, emp, in)
		if err != nil {
			return err
		}
		out = Preview{LeaveType: pl.typ.Name, Days: pl.plan.Days, Dates: []string{}, Tracked: pl.typ.Tracked}
		for _, d := range pl.plan.Dates {
			out.Dates = append(out.Dates, d.Format(DateLayout))
		}
		if pl.typ.Tracked {
			bal, rem := pl.balance, pl.balance-pl.plan.Days
			out.Balance, out.Remaining = &bal, &rem
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func leaveEvent(emp Employee, typ Type, a Application) events.LeaveEvent {
	name := emp.FirstName
	if emp.LastName != "" {
		name += " " + emp.LastName
	}
	return events.LeaveEvent{CompanyID: emp.CompanyID, EmployeeID: emp.ID, EmpCode: emp.EmpCode, EmployeeName: name, LeaveType: typ.Name,
		FromDate: a.From.Format(DateLayout), ToDate: a.To.Format(DateLayout), Days: a.Days}
}

// Apply files a request. The balance is reserved (ledger DEBIT) immediately so two
// pending requests can never over-commit it; rejection or cancellation credits it back.
func (s *Service) Apply(ctx context.Context, a domain.Actor, in ApplyInput) (*AppView, error) {
	var out AppView
	err := s.UoW.Do(ctx, a, "leave", func(ctx context.Context, tx Tx) error {
		me, err := s.employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		// Serialise this employee's leave writes: balance check and debit are one atomic step.
		emp, err := tx.EmployeeForUpdate(ctx, me.ID)
		if err != nil {
			return err
		}
		pl, err := s.plan(ctx, tx, emp, in)
		if err != nil {
			return err
		}
		app, err := tx.InsertApplication(ctx, NewApplication{CompanyID: emp.CompanyID, EmployeeID: emp.ID, LeaveTypeID: pl.typ.ID,
			From: pl.from, To: pl.to, Half: pl.half, Days: pl.plan.Days, Reason: strings.TrimSpace(in.Reason)})
		if err != nil {
			return err
		}
		slots := []int{1, 2}
		switch pl.half {
		case HalfFirst:
			slots = []int{1}
		case HalfSecond:
			slots = []int{2}
		}
		for _, d := range pl.plan.Dates {
			for _, sl := range slots {
				if err := tx.InsertDay(ctx, emp.CompanyID, app.ID, emp.ID, d, sl); err != nil {
					return err
				}
			}
		}
		if pl.typ.Tracked {
			if err := tx.InsertLedger(ctx, LedgerEntry{CompanyID: emp.CompanyID, EmployeeID: emp.ID, LeaveTypeID: pl.typ.ID, Year: pl.from.Year(),
				Txn: TxnDebit, Qty: -pl.plan.Days, ApplicationID: &app.ID, Note: ptr("reserved on application")}); err != nil {
				return err
			}
		}
		ev := leaveEvent(emp, pl.typ, app)
		ev.Reason = app.Reason
		ev.To = tx.Recipients(ctx, emp, false, true, false)
		if len(ev.To) == 0 {
			ev.To = tx.Recipients(ctx, emp, false, false, true)
		}
		if err := tx.Publish(ctx, emp.CompanyID, events.SubjectLeaveRequested, ev); err != nil {
			return err
		}
		approvers, err := tx.Approvers(ctx, emp)
		if err != nil {
			return err
		}
		if err := tx.Notify(ctx, emp.CompanyID, without(approvers, a.UserID), Notice{Kind: "LEAVE_APPLIED", Link: LinkApprovals,
			Title: fmt.Sprintf("%s applied for %s", fullName(emp), pl.typ.Name),
			Body:  fmt.Sprintf("%s. Reason: %s", span(app), app.Reason)}); err != nil {
			return err
		}
		out = appView(app)
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &emp.CompanyID, Action: "LEAVE_APPLIED", EntityType: "leave_application", EntityID: app.ID.String(), New: out})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// release undoes an application's holds: slots freed, balance credited, LEAVE roll-ups removed.
func release(ctx context.Context, tx Tx, app Application, typ Type, actor *uuid.UUID, note string) error {
	days, err := tx.DeactivateDays(ctx, app.ID)
	if err != nil {
		return err
	}
	if typ.Tracked {
		if err := tx.InsertLedger(ctx, LedgerEntry{CompanyID: app.CompanyID, EmployeeID: app.EmployeeID, LeaveTypeID: typ.ID, Year: app.From.Year(),
			Txn: TxnCredit, Qty: app.Days, ApplicationID: &app.ID, Note: &note, CreatedBy: actor}); err != nil {
			return err
		}
	}
	done := map[time.Time]bool{}
	for _, d := range days {
		if !done[d] {
			done[d] = true
			if err := tx.DeleteDaily(ctx, app.EmployeeID, d); err != nil {
				return err
			}
		}
	}
	return nil
}

// Decide approves or rejects. Supervisors decide for direct reports, admins for anyone;
// nobody decides their own request.
func (s *Service) Decide(ctx context.Context, a domain.Actor, id uuid.UUID, approve bool, remarks string) (*AppView, error) {
	remarks = strings.TrimSpace(remarks)
	if !approve && len([]rune(remarks)) < 3 {
		return nil, domerr.Validation(map[string]string{"remarks": "a reason of at least 3 characters is required to reject"})
	}
	var out AppView
	err := s.UoW.Do(ctx, a, "leave request", func(ctx context.Context, tx Tx) error {
		app, err := tx.ApplicationForUpdate(ctx, id)
		if err != nil {
			return err
		}
		emp, err := tx.EmployeeForUpdate(ctx, app.EmployeeID)
		if err != nil {
			return err
		}
		if emp.UserID == a.UserID {
			return domerr.Forbidden("you cannot decide your own request")
		}
		if a.Role != RoleCompanyAdmin {
			me, err := tx.EmployeeByUser(ctx, a.UserID)
			if err != nil || emp.SupervisorID == nil || *emp.SupervisorID != me.ID {
				return domain.ErrNoRows
			}
		}
		if app.Status != StatusPending {
			return domerr.Conflict("this request was already " + strings.ToLower(app.Status))
		}
		typ, err := tx.GetType(ctx, app.LeaveTypeID)
		if err != nil {
			return err
		}
		status := StatusRejected
		if approve {
			status = StatusApproved
		}
		dec, err := tx.Decide(ctx, id, status, a.UserID, remarks)
		if err != nil {
			return err
		}
		if approve {
			days, err := tx.FullDays(ctx, id)
			if err != nil {
				return err
			}
			for _, d := range days {
				if err := tx.UpsertDaily(ctx, emp.CompanyID, emp.ID, d); err != nil {
					return err
				}
			}
		} else if err := release(ctx, tx, dec, typ, &a.UserID, "released: rejected"); err != nil {
			return err
		}
		ev := leaveEvent(emp, typ, dec)
		ev.Decision, ev.Remarks = status, remarks
		ev.To = tx.Recipients(ctx, emp, true, false, false)
		if err := tx.Publish(ctx, emp.CompanyID, events.SubjectLeaveDecided, ev); err != nil {
			return err
		}
		verb := strings.ToLower(status)
		if err := tx.Notify(ctx, emp.CompanyID, []uuid.UUID{emp.UserID}, Notice{Kind: "LEAVE_" + status, Link: LinkMyLeave,
			Title: fmt.Sprintf("Your %s was %s", typ.Name, verb), Body: notedBy(span(dec), remarks)}); err != nil {
			return err
		}
		out = appView(dec)
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &emp.CompanyID, Action: "LEAVE_" + status, EntityType: "leave_application", EntityID: id.String(),
			Previous: map[string]any{"status": app.Status}, New: map[string]any{"status": status}, Reason: remarks})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Cancel lets the owner withdraw a pending request or an approved one that has not
// started; an admin may cancel any live request with a reason.
func (s *Service) Cancel(ctx context.Context, a domain.Actor, id uuid.UUID, reason string) (*AppView, error) {
	reason = strings.TrimSpace(reason)
	var out AppView
	err := s.UoW.Do(ctx, a, "leave request", func(ctx context.Context, tx Tx) error {
		app, err := tx.ApplicationForUpdate(ctx, id)
		if err != nil {
			return err
		}
		emp, err := tx.EmployeeForUpdate(ctx, app.EmployeeID)
		if err != nil {
			return err
		}
		admin := a.Role == RoleCompanyAdmin
		owner := emp.UserID == a.UserID
		if !admin && !owner {
			return domain.ErrNoRows
		}
		if app.Status != StatusPending && app.Status != StatusApproved {
			return domerr.Conflict("this request is already " + strings.ToLower(app.Status))
		}
		if admin && !owner && len([]rune(reason)) < 3 {
			return domerr.Validation(map[string]string{"reason": "a reason of at least 3 characters is required"})
		}
		if owner && app.Status == StatusApproved {
			today, err := companyToday(ctx, tx, emp.CompanyID, s.Now())
			if err != nil {
				return err
			}
			if !app.From.After(today) {
				return domerr.Forbidden("approved leave that has started can only be cancelled by your administrator")
			}
		}
		typ, err := tx.GetType(ctx, app.LeaveTypeID)
		if err != nil {
			return err
		}
		dec, err := tx.Cancel(ctx, id, a.UserID, reason)
		if err != nil {
			return err
		}
		if err := release(ctx, tx, dec, typ, &a.UserID, "released: cancelled"); err != nil {
			return err
		}
		ev := leaveEvent(emp, typ, dec)
		ev.Decision, ev.Remarks = "CANCELLED", reason
		ev.To = tx.Recipients(ctx, emp, !owner, true, false)
		if err := tx.Publish(ctx, emp.CompanyID, events.SubjectLeaveDecided, ev); err != nil {
			return err
		}
		// whoever did not cancel it is told: the approvers when the employee withdraws, the employee (and
		// approvers) when an administrator cancels
		told, err := tx.Approvers(ctx, emp)
		if err != nil {
			return err
		}
		if !owner {
			if err := tx.Notify(ctx, emp.CompanyID, []uuid.UUID{emp.UserID}, Notice{Kind: "LEAVE_CANCELLED", Link: LinkMyLeave,
				Title: fmt.Sprintf("Your %s was cancelled by an administrator", typ.Name), Body: notedBy(span(dec), reason)}); err != nil {
				return err
			}
		}
		if err := tx.Notify(ctx, emp.CompanyID, without(told, a.UserID), Notice{Kind: "LEAVE_CANCELLED", Link: LinkApprovals,
			Title: fmt.Sprintf("%s for %s was cancelled", typ.Name, fullName(emp)), Body: notedBy(span(dec), reason)}); err != nil {
			return err
		}
		out = appView(dec)
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &emp.CompanyID, Action: "LEAVE_CANCELLED", EntityType: "leave_application", EntityID: id.String(),
			Previous: map[string]any{"status": app.Status}, New: map[string]any{"status": "CANCELLED"}, Reason: reason})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ---------------------------------------------------------------------------
// Reads
// ---------------------------------------------------------------------------

// ListParams filters the application list.
type ListParams struct {
	Status     string
	EmployeeID *uuid.UUID
	From, To   time.Time
	Mine       bool
}

func validStatus(s string) bool {
	switch s {
	case StatusPending, StatusApproved, StatusRejected, StatusCancelled:
		return true
	}
	return false
}

// List returns the applications visible to the caller.
func (s *Service) List(ctx context.Context, a domain.Actor, lp ListParams) ([]AppView, error) {
	f := AppFilter{From: lp.From, To: lp.To, EmployeeID: lp.EmployeeID, Status: lp.Status}
	if lp.Status != "" && !validStatus(lp.Status) {
		return nil, domerr.Validation(map[string]string{"status": "unknown status"})
	}
	out := []AppView{}
	err := s.UoW.Do(ctx, a, "leave", func(ctx context.Context, tx Tx) error {
		if a.Role != RoleCompanyAdmin {
			me, err := tx.EmployeeByUser(ctx, a.UserID)
			if err != nil {
				return errNoProfile()
			}
			if a.Role == RoleEmployee || lp.Mine {
				f.EmployeeID, f.ScopeSupervisor = &me.ID, nil
			} else {
				f.ScopeSupervisor = &me.ID
			}
		}
		rows, err := tx.ListApplications(ctx, f)
		for _, r := range rows {
			out = append(out, appView(r))
		}
		return err
	})
	return out, err
}

// BalanceView is one leave type's balance for an employee-year.
type BalanceView struct {
	LeaveTypeID uuid.UUID `json:"leave_type_id"`
	Code        string    `json:"code"`
	Name        string    `json:"name"`
	Paid        bool      `json:"paid"`
	Tracked     bool      `json:"tracked"`
	Balance     float64   `json:"balance"` // available now (pending requests are already deducted)
	PendingDays float64   `json:"pending_days"`
	TakenDays   float64   `json:"taken_days"`
}

// Balances returns one employee-year. employeeID nil = the caller. Admins may read
// anyone; supervisors their direct reports.
func (s *Service) Balances(ctx context.Context, a domain.Actor, employeeID *uuid.UUID, year int) ([]BalanceView, error) {
	out := []BalanceView{}
	err := s.UoW.Do(ctx, a, "employee", func(ctx context.Context, tx Tx) error {
		var target uuid.UUID
		if a.Role == RoleCompanyAdmin && employeeID != nil {
			target = *employeeID
			if _, err := tx.EmployeeByID(ctx, target); err != nil {
				return err
			}
		} else {
			me, err := tx.EmployeeByUser(ctx, a.UserID)
			if err != nil {
				return errNoProfile()
			}
			target = me.ID
			if employeeID != nil && *employeeID != me.ID {
				t, err := tx.EmployeeByID(ctx, *employeeID)
				if err != nil || a.Role != RoleSupervisor || t.SupervisorID == nil || *t.SupervisorID != me.ID {
					return domain.ErrNoRows
				}
				target = t.ID
			}
		}
		rows, err := tx.Balances(ctx, target, year)
		for _, r := range rows {
			out = append(out, BalanceView{LeaveTypeID: r.LeaveTypeID, Code: r.Code, Name: r.Name, Paid: r.Paid, Tracked: r.Tracked,
				Balance: r.Balance, PendingDays: r.PendingDays, TakenDays: r.TakenDays})
		}
		return err
	})
	return out, err
}

// AdjustInput is the payload of a manual balance correction.
type AdjustInput struct {
	EmployeeID  uuid.UUID `json:"employee_id" binding:"required"`
	LeaveTypeID uuid.UUID `json:"leave_type_id" binding:"required"`
	Year        int       `json:"year" binding:"required"`
	Days        float64   `json:"days" binding:"required"` // positive grants, negative deducts
	Reason      string    `json:"reason" binding:"required,max=500"`
}

func (in AdjustInput) validate() (reason string, err error) {
	reason = strings.TrimSpace(in.Reason)
	v := map[string]string{}
	if len([]rune(reason)) < 5 {
		v["reason"] = "at least 5 characters"
	}
	if in.Year < 2000 || in.Year > 2200 {
		v["year"] = "implausible year"
	}
	if in.Days < -366 || in.Days > 366 || in.Days*100 != float64(int64(in.Days*100)) {
		v["days"] = "between -366 and 366 with at most 2 decimals"
	}
	if len(v) > 0 {
		return reason, domerr.Validation(v)
	}
	return reason, nil
}

// Adjust is the admin's manual correction: always a new ledger line, never an edit.
func (s *Service) Adjust(ctx context.Context, a domain.Actor, in AdjustInput) (float64, error) {
	cid, err := companyOf(a)
	if err != nil {
		return 0, err
	}
	reason, err := in.validate()
	if err != nil {
		return 0, err
	}
	var bal float64
	err = s.UoW.Do(ctx, a, "employee", func(ctx context.Context, tx Tx) error {
		emp, err := tx.EmployeeForUpdate(ctx, in.EmployeeID)
		if err != nil {
			return err
		}
		typ, err := tx.GetType(ctx, in.LeaveTypeID)
		if err != nil {
			return err
		}
		if !typ.Tracked {
			return domerr.Validation(map[string]string{"leave_type_id": "this leave type has no balance to adjust"})
		}
		cur, err := tx.Balance(ctx, emp.ID, typ.ID, in.Year)
		if err != nil {
			return err
		}
		if cur+in.Days < 0 {
			return domerr.Conflict(fmt.Sprintf("the adjustment would make the balance negative (current %.2f)", cur))
		}
		if err := tx.InsertLedger(ctx, LedgerEntry{CompanyID: emp.CompanyID, EmployeeID: emp.ID, LeaveTypeID: typ.ID, Year: in.Year,
			Txn: TxnAdjust, Qty: in.Days, Note: &reason, CreatedBy: &a.UserID}); err != nil {
			return err
		}
		bal = cur + in.Days
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &cid, Action: "LEAVE_BALANCE_ADJUSTED", EntityType: "employee", EntityID: emp.ID.String(),
			Previous: map[string]any{"balance": cur}, New: map[string]any{"balance": bal, "leave_type": typ.Code, "year": in.Year}, Reason: reason})
	})
	return bal, err
}

package leave

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/backend/internal/audit"
	"github.com/SandeepHemba/HRMS/backend/internal/db"
	"github.com/SandeepHemba/HRMS/backend/internal/events"
	"github.com/SandeepHemba/HRMS/backend/internal/httpx"
	"github.com/SandeepHemba/HRMS/backend/internal/middleware"
	"github.com/SandeepHemba/HRMS/backend/internal/outbox"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/postgres"
	recip "github.com/SandeepHemba/HRMS/backend/internal/recipients"
)

const (
	backdateDays = 30
	horizonDays  = 366
)

type ApplyInput struct {
	LeaveTypeID uuid.UUID `json:"leave_type_id" binding:"required"`
	FromDate    string    `json:"from_date" binding:"required"`
	ToDate      string    `json:"to_date"` // defaults to from_date
	HalfDay     string    `json:"half_day" binding:"omitempty,oneof=NONE FIRST SECOND"`
	Reason      string    `json:"reason" binding:"required,max=500"`
}

type Preview struct {
	LeaveType string   `json:"leave_type"`
	Days      float64  `json:"days"`
	Dates     []string `json:"dates"`
	Tracked   bool     `json:"tracked"`
	Balance   *float64 `json:"balance,omitempty"`
	Remaining *float64 `json:"remaining,omitempty"`
}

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
}

func appView(a db.LeaveApplication) AppView {
	return AppView{ID: a.ID, EmployeeID: a.EmployeeID, LeaveTypeID: a.LeaveTypeID, FromDate: a.FromDate.Format(dateLayout), ToDate: a.ToDate.Format(dateLayout),
		HalfDay: string(a.HalfDay), Days: a.Days, Reason: a.Reason, Status: string(a.Status), DecidedAt: a.DecidedAt, Remarks: a.Remarks, CreatedAt: a.CreatedAt}
}

func (s *Service) employeeOf(ctx context.Context, q *db.Queries, p middleware.Principal) (db.Employee, error) {
	e, err := q.GetEmployeeByUser(ctx, p.UserID)
	if err != nil {
		return db.Employee{}, httpx.Forbidden("your account has no employee profile")
	}
	if e.Status != db.EmployeeStatusACTIVE && e.Status != db.EmployeeStatusONNOTICE {
		return db.Employee{}, httpx.Forbidden("your employment status does not allow leave requests")
	}
	return e, nil
}

func companyToday(ctx context.Context, q *db.Queries, companyID uuid.UUID, now time.Time) (time.Time, error) {
	co, err := q.GetCompanyByID(ctx, companyID)
	if err != nil {
		return time.Time{}, err
	}
	loc, err := time.LoadLocation(co.Timezone)
	if err != nil {
		loc = time.UTC
	}
	return dateOnly(now.In(loc)), nil
}

type planned struct {
	typ     db.LeaveType
	plan    DayPlan
	from    time.Time
	to      time.Time
	half    db.LeaveHalf
	balance float64
}

// plan validates a request against the type's rules, the calendar and the balance.
func (s *Service) plan(ctx context.Context, q *db.Queries, emp db.Employee, in ApplyInput) (*planned, error) {
	v := map[string]string{}
	typ, err := q.GetLeaveType(ctx, in.LeaveTypeID)
	if err != nil || !typ.Active {
		return nil, httpx.Validation(map[string]string{"leave_type_id": "unknown or inactive leave type"})
	}
	if typ.Gender != nil && (emp.Gender == nil || *emp.Gender != *typ.Gender) {
		return nil, httpx.Validation(map[string]string{"leave_type_id": "this leave type is not available to you"})
	}
	from, e1 := time.Parse(dateLayout, in.FromDate)
	if e1 != nil {
		v["from_date"] = "use YYYY-MM-DD"
	}
	to := from
	if in.ToDate != "" {
		var e2 error
		if to, e2 = time.Parse(dateLayout, in.ToDate); e2 != nil {
			v["to_date"] = "use YYYY-MM-DD"
		}
	}
	reason := strings.TrimSpace(in.Reason)
	if n := len([]rune(reason)); n < 3 {
		v["reason"] = "at least 3 characters"
	}
	half := db.LeaveHalfNONE
	if in.HalfDay != "" {
		half = db.LeaveHalf(in.HalfDay)
	}
	if len(v) > 0 {
		return nil, httpx.Validation(v)
	}
	switch {
	case to.Before(from):
		v["to_date"] = "cannot be before from_date"
	case from.Year() != to.Year():
		v["to_date"] = "a request cannot span two calendar years; submit one request per year"
	case half != db.LeaveHalfNONE && !from.Equal(to):
		v["half_day"] = "a half day needs from_date = to_date"
	case half != db.LeaveHalfNONE && !typ.HalfDayAllowed:
		v["half_day"] = "this leave type does not allow half days"
	case from.Before(dateOnly(emp.Doj)):
		v["from_date"] = "before the date of joining"
	}
	today, err := companyToday(ctx, q, emp.CompanyID, s.now())
	if err != nil {
		return nil, err
	}
	if from.Before(today.AddDate(0, 0, -backdateDays)) {
		v["from_date"] = fmt.Sprintf("leave can be back-dated by at most %d days", backdateDays)
	}
	if to.After(today.AddDate(0, 0, horizonDays)) {
		v["to_date"] = "too far in the future"
	}
	if len(v) > 0 {
		return nil, httpx.Validation(v)
	}

	hd, err := q.ListPublicHolidayDates(ctx, db.ListPublicHolidayDatesParams{FromDate: from, ToDate: to, LocationID: emp.LocationID})
	if err != nil {
		return nil, err
	}
	holidays := make(map[time.Time]bool, len(hd))
	for _, d := range hd {
		holidays[dateOnly(d)] = true
	}
	weeklyOff := []int16{0}
	if emp.ShiftID != nil {
		if sh, err := q.GetShift(ctx, *emp.ShiftID); err == nil {
			weeklyOff = sh.WeeklyOff
		}
	}
	plan, err := CountDays(from, to, half, weeklyOff, holidays, typ.CountWeeklyOffs)
	if err != nil {
		return nil, httpx.Validation(map[string]string{"from_date": err.Error()})
	}
	if typ.MaxConsecutiveDays != nil && plan.Days > float64(*typ.MaxConsecutiveDays) {
		return nil, httpx.Validation(map[string]string{"to_date": fmt.Sprintf("%s allows at most %d consecutive days", typ.Name, *typ.MaxConsecutiveDays)})
	}
	pl := &planned{typ: typ, plan: plan, from: from, to: to, half: half}
	if typ.Tracked {
		if pl.balance, err = q.LeaveBalance(ctx, db.LeaveBalanceParams{EmployeeID: emp.ID, LeaveTypeID: typ.ID, Year: int32(from.Year())}); err != nil {
			return nil, err
		}
		if plan.Days > pl.balance {
			return nil, httpx.Validation(map[string]string{"leave_type_id": fmt.Sprintf("insufficient %s balance: %.1f day(s) available, %.1f requested", typ.Name, pl.balance, plan.Days)})
		}
	}
	return pl, nil
}

func (s *Service) Preview(ctx context.Context, p middleware.Principal, in ApplyInput) (*Preview, error) {
	var out Preview
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		emp, err := s.employeeOf(ctx, q, p)
		if err != nil {
			return err
		}
		pl, err := s.plan(ctx, q, emp, in)
		if err != nil {
			return err
		}
		out = Preview{LeaveType: pl.typ.Name, Days: pl.plan.Days, Dates: []string{}, Tracked: pl.typ.Tracked}
		for _, d := range pl.plan.Dates {
			out.Dates = append(out.Dates, d.Format(dateLayout))
		}
		if pl.typ.Tracked {
			bal, rem := pl.balance, pl.balance-pl.plan.Days
			out.Balance, out.Remaining = &bal, &rem
		}
		return nil
	})
	if err != nil {
		return nil, postgres.MapError(err, "leave")
	}
	return &out, nil
}

func leaveEvent(emp db.Employee, typ db.LeaveType, a db.LeaveApplication) events.LeaveEvent {
	name := emp.FirstName
	if emp.LastName != "" {
		name += " " + emp.LastName
	}
	return events.LeaveEvent{CompanyID: emp.CompanyID, EmployeeID: emp.ID, EmpCode: emp.EmpCode, EmployeeName: name, LeaveType: typ.Name,
		FromDate: a.FromDate.Format(dateLayout), ToDate: a.ToDate.Format(dateLayout), Days: a.Days}
}

// Apply files a request. The balance is reserved (ledger DEBIT) immediately so two
// pending requests can never over-commit it; rejection or cancellation credits it back.
func (s *Service) Apply(ctx context.Context, p middleware.Principal, in ApplyInput) (*AppView, error) {
	var out AppView
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		me, err := s.employeeOf(ctx, q, p)
		if err != nil {
			return err
		}
		// Serialise this employee's leave writes: balance check and debit are one atomic step.
		emp, err := q.GetEmployeeForUpdate(ctx, me.ID)
		if err != nil {
			return err
		}
		pl, err := s.plan(ctx, q, emp, in)
		if err != nil {
			return err
		}
		app, err := q.InsertLeaveApp(ctx, db.InsertLeaveAppParams{CompanyID: emp.CompanyID, EmployeeID: emp.ID, LeaveTypeID: pl.typ.ID,
			FromDate: pl.from, ToDate: pl.to, HalfDay: pl.half, Days: pl.plan.Days, Reason: strings.TrimSpace(in.Reason)})
		if err != nil {
			return err
		}
		slots := []int16{1, 2}
		switch pl.half {
		case db.LeaveHalfFIRST:
			slots = []int16{1}
		case db.LeaveHalfSECOND:
			slots = []int16{2}
		}
		for _, d := range pl.plan.Dates {
			for _, sl := range slots {
				if err := q.InsertLeaveDay(ctx, db.InsertLeaveDayParams{CompanyID: emp.CompanyID, ApplicationID: app.ID, EmployeeID: emp.ID, Day: d, Slot: sl}); err != nil {
					if c, ok := postgres.UniqueViolation(err); ok && c == "leave_days_slot_uq" {
						return httpx.Conflict("you already have leave on some of these dates")
					}
					return err
				}
			}
		}
		if pl.typ.Tracked {
			if err := q.InsertLedger(ctx, db.InsertLedgerParams{CompanyID: emp.CompanyID, EmployeeID: emp.ID, LeaveTypeID: pl.typ.ID, Year: int32(pl.from.Year()),
				Txn: db.LeaveTxnDEBIT, Qty: -pl.plan.Days, ApplicationID: &app.ID, Note: ptr("reserved on application")}); err != nil {
				return err
			}
		}
		ev := leaveEvent(emp, pl.typ, app)
		ev.Reason = app.Reason
		ev.To = recip.Resolve(ctx, q, emp, false, true, false)
		if len(ev.To) == 0 {
			ev.To = recip.Resolve(ctx, q, emp, false, false, true)
		}
		if err := outbox.Enqueue(ctx, q, &emp.CompanyID, events.SubjectLeaveRequested, ev); err != nil {
			return err
		}
		out = appView(app)
		return audit.Record(ctx, q, audit.Entry{CompanyID: &emp.CompanyID, Action: "LEAVE_APPLIED", EntityType: "leave_application", EntityID: app.ID.String(), New: out})
	})
	if err != nil {
		return nil, postgres.MapError(err, "leave")
	}
	return &out, nil
}

func ptr[T any](v T) *T { return &v }

// release undoes an application's holds: slots freed, balance credited, LEAVE roll-ups removed.
func release(ctx context.Context, q *db.Queries, app db.LeaveApplication, typ db.LeaveType, actor *uuid.UUID, note string) error {
	days, err := q.DeactivateLeaveDays(ctx, app.ID)
	if err != nil {
		return err
	}
	if typ.Tracked {
		if err := q.InsertLedger(ctx, db.InsertLedgerParams{CompanyID: app.CompanyID, EmployeeID: app.EmployeeID, LeaveTypeID: typ.ID, Year: int32(app.FromDate.Year()),
			Txn: db.LeaveTxnCREDIT, Qty: app.Days, ApplicationID: &app.ID, Note: &note, CreatedBy: actor}); err != nil {
			return err
		}
	}
	done := map[time.Time]bool{}
	for _, d := range days {
		if !done[d] {
			done[d] = true
			if err := q.DeleteLeaveDaily(ctx, db.DeleteLeaveDailyParams{EmployeeID: app.EmployeeID, BusinessDate: d}); err != nil {
				return err
			}
		}
	}
	return nil
}

// Decide approves or rejects. Supervisors decide for direct reports, admins for anyone;
// nobody decides their own request.
func (s *Service) Decide(ctx context.Context, p middleware.Principal, id uuid.UUID, approve bool, remarks string) (*AppView, error) {
	remarks = strings.TrimSpace(remarks)
	if !approve && len([]rune(remarks)) < 3 {
		return nil, httpx.Validation(map[string]string{"remarks": "a reason of at least 3 characters is required to reject"})
	}
	var out AppView
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		app, err := q.GetLeaveAppForUpdate(ctx, id)
		if err != nil {
			return err
		}
		emp, err := q.GetEmployeeForUpdate(ctx, app.EmployeeID)
		if err != nil {
			return err
		}
		if emp.UserID == p.UserID {
			return httpx.Forbidden("you cannot decide your own request")
		}
		if p.Role != string(db.UserRoleCOMPANYADMIN) {
			me, err := q.GetEmployeeByUser(ctx, p.UserID)
			if err != nil || emp.SupervisorID == nil || *emp.SupervisorID != me.ID {
				return pgx.ErrNoRows
			}
		}
		if app.Status != db.LeaveStatusPENDING {
			return httpx.Conflict("this request was already " + strings.ToLower(string(app.Status)))
		}
		typ, err := q.GetLeaveType(ctx, app.LeaveTypeID)
		if err != nil {
			return err
		}
		status := db.LeaveStatusREJECTED
		if approve {
			status = db.LeaveStatusAPPROVED
		}
		var rm *string
		if remarks != "" {
			rm = &remarks
		}
		dec, err := q.DecideLeaveApp(ctx, db.DecideLeaveAppParams{ID: id, Status: status, DecidedBy: &p.UserID, Remarks: rm})
		if err != nil {
			return err
		}
		if approve {
			days, err := q.ListFullLeaveDays(ctx, id)
			if err != nil {
				return err
			}
			for _, d := range days {
				if err := q.UpsertLeaveDaily(ctx, db.UpsertLeaveDailyParams{CompanyID: emp.CompanyID, EmployeeID: emp.ID, BusinessDate: d}); err != nil {
					return err
				}
			}
		} else if err := release(ctx, q, dec, typ, &p.UserID, "released: rejected"); err != nil {
			return err
		}
		ev := leaveEvent(emp, typ, dec)
		ev.Decision, ev.Remarks = string(status), remarks
		ev.To = recip.Resolve(ctx, q, emp, true, false, false)
		if err := outbox.Enqueue(ctx, q, &emp.CompanyID, events.SubjectLeaveDecided, ev); err != nil {
			return err
		}
		out = appView(dec)
		return audit.Record(ctx, q, audit.Entry{CompanyID: &emp.CompanyID, Action: "LEAVE_" + string(status), EntityType: "leave_application", EntityID: id.String(),
			Previous: map[string]any{"status": app.Status}, New: map[string]any{"status": status}, Reason: remarks})
	})
	if err != nil {
		return nil, postgres.MapError(err, "leave request")
	}
	return &out, nil
}

// Cancel lets the owner withdraw a pending request or an approved one that has not
// started; an admin may cancel any live request with a reason.
func (s *Service) Cancel(ctx context.Context, p middleware.Principal, id uuid.UUID, reason string) (*AppView, error) {
	reason = strings.TrimSpace(reason)
	var out AppView
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		app, err := q.GetLeaveAppForUpdate(ctx, id)
		if err != nil {
			return err
		}
		emp, err := q.GetEmployeeForUpdate(ctx, app.EmployeeID)
		if err != nil {
			return err
		}
		admin := p.Role == string(db.UserRoleCOMPANYADMIN)
		owner := emp.UserID == p.UserID
		if !admin && !owner {
			return pgx.ErrNoRows
		}
		if app.Status != db.LeaveStatusPENDING && app.Status != db.LeaveStatusAPPROVED {
			return httpx.Conflict("this request is already " + strings.ToLower(string(app.Status)))
		}
		if admin && !owner && len([]rune(reason)) < 3 {
			return httpx.Validation(map[string]string{"reason": "a reason of at least 3 characters is required"})
		}
		if owner && app.Status == db.LeaveStatusAPPROVED {
			today, err := companyToday(ctx, q, emp.CompanyID, s.now())
			if err != nil {
				return err
			}
			if !app.FromDate.After(today) {
				return httpx.Forbidden("approved leave that has started can only be cancelled by your administrator")
			}
		}
		typ, err := q.GetLeaveType(ctx, app.LeaveTypeID)
		if err != nil {
			return err
		}
		var rm *string
		if reason != "" {
			rm = &reason
		}
		dec, err := q.CancelLeaveApp(ctx, db.CancelLeaveAppParams{ID: id, DecidedBy: &p.UserID, Remarks: rm})
		if err != nil {
			return err
		}
		if err := release(ctx, q, dec, typ, &p.UserID, "released: cancelled"); err != nil {
			return err
		}
		ev := leaveEvent(emp, typ, dec)
		ev.Decision, ev.Remarks = "CANCELLED", reason
		ev.To = recip.Resolve(ctx, q, emp, !owner, true, false)
		if err := outbox.Enqueue(ctx, q, &emp.CompanyID, events.SubjectLeaveDecided, ev); err != nil {
			return err
		}
		out = appView(dec)
		return audit.Record(ctx, q, audit.Entry{CompanyID: &emp.CompanyID, Action: "LEAVE_CANCELLED", EntityType: "leave_application", EntityID: id.String(),
			Previous: map[string]any{"status": app.Status}, New: map[string]any{"status": "CANCELLED"}, Reason: reason})
	})
	if err != nil {
		return nil, postgres.MapError(err, "leave request")
	}
	return &out, nil
}

// ---------------------------------------------------------------------------
// Reads
// ---------------------------------------------------------------------------

type ListParams struct {
	Status     string
	EmployeeID *uuid.UUID
	From, To   time.Time
	Mine       bool
}

func (s *Service) List(ctx context.Context, p middleware.Principal, lp ListParams) ([]AppView, error) {
	args := db.ListLeaveAppsParams{FromDate: lp.From, ToDate: lp.To, EmployeeID: lp.EmployeeID}
	if lp.Status != "" {
		st := db.LeaveStatus(lp.Status)
		if !st.Valid() {
			return nil, httpx.Validation(map[string]string{"status": "unknown status"})
		}
		args.Status = &st
	}
	out := []AppView{}
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		if p.Role != string(db.UserRoleCOMPANYADMIN) {
			me, err := q.GetEmployeeByUser(ctx, p.UserID)
			if err != nil {
				return httpx.Forbidden("your account has no employee profile")
			}
			if p.Role == string(db.UserRoleEMPLOYEE) || lp.Mine {
				args.EmployeeID, args.ScopeSupervisor = &me.ID, nil
			} else {
				args.ScopeSupervisor = &me.ID
			}
		}
		rows, err := q.ListLeaveApps(ctx, args)
		for _, r := range rows {
			v := appView(db.LeaveApplication{ID: r.ID, EmployeeID: r.EmployeeID, LeaveTypeID: r.LeaveTypeID, FromDate: r.FromDate, ToDate: r.ToDate,
				HalfDay: r.HalfDay, Days: r.Days, Reason: r.Reason, Status: r.Status, DecidedAt: r.DecidedAt, Remarks: r.Remarks, CreatedAt: r.CreatedAt})
			v.EmpCode, v.EmployeeName, v.LeaveType = r.EmpCode, r.EmployeeName, r.TypeName
			out = append(out, v)
		}
		return err
	})
	return out, postgres.MapError(err, "leave")
}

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
func (s *Service) Balances(ctx context.Context, p middleware.Principal, employeeID *uuid.UUID, year int) ([]BalanceView, error) {
	out := []BalanceView{}
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		var target uuid.UUID
		if p.Role == string(db.UserRoleCOMPANYADMIN) && employeeID != nil {
			target = *employeeID
			if _, err := q.GetEmployeeByID(ctx, target); err != nil {
				return err
			}
		} else {
			me, err := q.GetEmployeeByUser(ctx, p.UserID)
			if err != nil {
				return httpx.Forbidden("your account has no employee profile")
			}
			target = me.ID
			if employeeID != nil && *employeeID != me.ID {
				t, err := q.GetEmployeeByID(ctx, *employeeID)
				if err != nil || p.Role != string(db.UserRoleSUPERVISOR) || t.SupervisorID == nil || *t.SupervisorID != me.ID {
					return pgx.ErrNoRows
				}
				target = t.ID
			}
		}
		rows, err := q.LeaveBalances(ctx, db.LeaveBalancesParams{EmployeeID: target, Year: int32(year)})
		for _, r := range rows {
			out = append(out, BalanceView{LeaveTypeID: r.LeaveTypeID, Code: r.Code, Name: r.Name, Paid: r.Paid, Tracked: r.Tracked,
				Balance: r.Balance, PendingDays: r.PendingDays, TakenDays: r.TakenDays})
		}
		return err
	})
	return out, postgres.MapError(err, "employee")
}

type AdjustInput struct {
	EmployeeID  uuid.UUID `json:"employee_id" binding:"required"`
	LeaveTypeID uuid.UUID `json:"leave_type_id" binding:"required"`
	Year        int       `json:"year" binding:"required"`
	Days        float64   `json:"days" binding:"required"` // positive grants, negative deducts
	Reason      string    `json:"reason" binding:"required,max=500"`
}

// Adjust is the admin's manual correction: always a new ledger line, never an edit.
func (s *Service) Adjust(ctx context.Context, p middleware.Principal, in AdjustInput) (float64, error) {
	cid, err := companyOf(p)
	if err != nil {
		return 0, err
	}
	reason := strings.TrimSpace(in.Reason)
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
		return 0, httpx.Validation(v)
	}
	var bal float64
	err = s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		emp, err := q.GetEmployeeForUpdate(ctx, in.EmployeeID)
		if err != nil {
			return err
		}
		typ, err := q.GetLeaveType(ctx, in.LeaveTypeID)
		if err != nil {
			return err
		}
		if !typ.Tracked {
			return httpx.Validation(map[string]string{"leave_type_id": "this leave type has no balance to adjust"})
		}
		cur, err := q.LeaveBalance(ctx, db.LeaveBalanceParams{EmployeeID: emp.ID, LeaveTypeID: typ.ID, Year: int32(in.Year)})
		if err != nil {
			return err
		}
		if cur+in.Days < 0 {
			return httpx.Conflict(fmt.Sprintf("the adjustment would make the balance negative (current %.2f)", cur))
		}
		if err := q.InsertLedger(ctx, db.InsertLedgerParams{CompanyID: emp.CompanyID, EmployeeID: emp.ID, LeaveTypeID: typ.ID, Year: int32(in.Year),
			Txn: db.LeaveTxnADJUST, Qty: in.Days, Note: &reason, CreatedBy: &p.UserID}); err != nil {
			return err
		}
		bal = cur + in.Days
		return audit.Record(ctx, q, audit.Entry{CompanyID: &cid, Action: "LEAVE_BALANCE_ADJUSTED", EntityType: "employee", EntityID: emp.ID.String(),
			Previous: map[string]any{"balance": cur}, New: map[string]any{"balance": bal, "leave_type": typ.Code, "year": in.Year}, Reason: reason})
	})
	return bal, postgres.MapError(err, "employee")
}

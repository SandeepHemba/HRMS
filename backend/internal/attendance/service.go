// Package attendance implements web check-in/out sessions, the 24-hour auto-absent
// rule, daily roll-ups and the regularization workflow.
package attendance

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/backend/internal/audit"
	"github.com/SandeepHemba/HRMS/backend/internal/db"
	"github.com/SandeepHemba/HRMS/backend/internal/events"
	"github.com/SandeepHemba/HRMS/backend/internal/httpx"
	"github.com/SandeepHemba/HRMS/backend/internal/middleware"
	"github.com/SandeepHemba/HRMS/backend/internal/org"
	"github.com/SandeepHemba/HRMS/backend/internal/outbox"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/postgres"
)

const (
	dateLayout     = "2006-01-02"
	defaultFullMin = 480
	defaultHalfMin = 240
	regWindowDays  = 14
	maxRangeDays   = 93
)

type Service struct {
	DB  *postgres.DB
	Now func() time.Time // injectable for tests; defaults to time.Now
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func dateOnly(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func companyLoc(co db.Company) *time.Location {
	if l, err := time.LoadLocation(co.Timezone); err == nil {
		return l
	}
	return time.UTC
}

// businessDate implements D11: the attendance date of an overnight shift is the date
// the shift STARTED, so a 01:00 check-in on a 22:00-06:00 shift belongs to yesterday.
func businessDate(now time.Time, loc *time.Location, sh *db.Shift) time.Time {
	l := now.In(loc)
	d := dateOnly(l)
	if sh != nil && sh.IsOvernight != nil && *sh.IsOvernight {
		if l.Hour()*60+l.Minute() < org.ClockMinutes(sh.EndTime) {
			d = d.AddDate(0, 0, -1)
		}
	}
	return d
}

// lateMinutes is the minutes after (shift start + grace); never negative.
func lateMinutes(now time.Time, loc *time.Location, bd time.Time, sh *db.Shift) int {
	if sh == nil {
		return 0
	}
	start := org.ClockMinutes(sh.StartTime)
	st := time.Date(bd.Year(), bd.Month(), bd.Day(), start/60, start%60, 0, 0, loc)
	late := int(now.Sub(st).Minutes()) - int(sh.GraceInMin)
	if late < 0 {
		return 0
	}
	return late
}

func thresholds(sh *db.Shift) (full, half int) {
	if sh == nil {
		return defaultFullMin, defaultHalfMin
	}
	return int(sh.FullDayMin), int(sh.HalfDayMin)
}

func (s *Service) employeeOf(ctx context.Context, q *db.Queries, p middleware.Principal) (db.Employee, error) {
	e, err := q.GetEmployeeByUser(ctx, p.UserID)
	if err != nil {
		return db.Employee{}, httpx.Forbidden("your account has no employee profile")
	}
	if e.Status != db.EmployeeStatusACTIVE && e.Status != db.EmployeeStatusONNOTICE {
		return db.Employee{}, httpx.Forbidden("your employment status does not allow attendance")
	}
	return e, nil
}

func loadShift(ctx context.Context, q *db.Queries, id *uuid.UUID) *db.Shift {
	if id == nil {
		return nil
	}
	sh, err := q.GetShift(ctx, *id)
	if err != nil {
		return nil
	}
	return &sh
}

// recompute rebuilds the att_daily row of one employee-day from its sessions.
func recompute(ctx context.Context, q *db.Queries, companyID, empID uuid.UUID, date time.Time, sh *db.Shift) error {
	sum, err := q.DaySummary(ctx, db.DaySummaryParams{EmployeeID: empID, BusinessDate: date})
	if err != nil {
		return err
	}
	full, half := thresholds(sh)
	var st db.AttDayStatus
	switch {
	case sum.HasOpen:
		st = db.AttDayStatusPRESENT // provisional until check-out; flips to AUTO_ABSENT at the deadline
	case int(sum.WorkedMin) >= full:
		st = db.AttDayStatusPRESENT
	case int(sum.WorkedMin) >= half:
		st = db.AttDayStatusHALFDAY
	case sum.WorkedMin == 0 && sum.HasAutoAbsent:
		st = db.AttDayStatusAUTOABSENT
	default:
		st = db.AttDayStatusABSENT
	}
	var first, last *time.Time
	if sum.FirstIn.Unix() > 0 {
		first = &sum.FirstIn
	}
	if sum.LastOut.Unix() > 0 {
		last = &sum.LastOut
	}
	return q.UpsertAttDaily(ctx, db.UpsertAttDailyParams{CompanyID: companyID, EmployeeID: empID, BusinessDate: date, Status: st,
		FirstIn: first, LastOut: last, WorkedMin: sum.WorkedMin, LateMin: sum.LateMin})
}

// recipients resolves who hears about an employee's attendance event (D3 fallback:
// no employee e-mail => the supervisor's address stands in).
func recipients(ctx context.Context, q *db.Queries, emp db.Employee, toEmployee, toSupervisor, toAdmins bool) []string {
	seen := map[string]bool{}
	var out []string
	add := func(a *string) {
		if a != nil && *a != "" && !seen[*a] {
			seen[*a] = true
			out = append(out, *a)
		}
	}
	var supEmail *string
	if sup, err := q.EmployeeSupervisorUser(ctx, emp.ID); err == nil && sup.Email != "" {
		e := sup.Email
		supEmail = &e
	}
	if toEmployee {
		if emp.Email != nil && *emp.Email != "" {
			add(emp.Email)
		} else {
			add(supEmail)
		}
	}
	if toSupervisor {
		add(supEmail)
	}
	if toAdmins {
		if admins, err := q.ListCompanyAdminEmails(ctx, &emp.CompanyID); err == nil {
			for i := range admins {
				add(&admins[i])
			}
		}
	}
	return out
}

func baseEvent(emp db.Employee, date time.Time) events.AttendanceEvent {
	name := emp.FirstName
	if emp.LastName != "" {
		name += " " + emp.LastName
	}
	return events.AttendanceEvent{CompanyID: emp.CompanyID, EmployeeID: emp.ID, EmpCode: emp.EmpCode, EmployeeName: name,
		BusinessDate: date.Format(dateLayout)}
}

// autoAbsent applies the 24 h rule to one open session (caller holds the row lock).
// Used by both the worker monitor and the check-out path when the monitor is late.
func autoAbsent(ctx context.Context, q *db.Queries, sess db.AttSession) error {
	if err := q.MarkSessionAutoAbsent(ctx, sess.ID); err != nil {
		return err
	}
	if err := q.InsertAutoAbsentLog(ctx, db.InsertAutoAbsentLogParams{CompanyID: sess.CompanyID, EmployeeID: sess.EmployeeID,
		SessionID: sess.ID, BusinessDate: sess.BusinessDate, CheckInAt: sess.CheckInAt, DeadlineAt: sess.DeadlineAt}); err != nil {
		return err
	}
	emp, err := q.GetEmployeeByID(ctx, sess.EmployeeID)
	if err != nil {
		return err
	}
	if err := recompute(ctx, q, sess.CompanyID, sess.EmployeeID, sess.BusinessDate, loadShift(ctx, q, sess.ShiftID)); err != nil {
		return err
	}
	if err := audit.Record(ctx, q, audit.Entry{CompanyID: &sess.CompanyID, Action: "ATTENDANCE_AUTO_ABSENT", EntityType: "att_session",
		EntityID: sess.ID.String(), Previous: map[string]any{"state": "OPEN"}, New: map[string]any{"state": "AUTO_ABSENT", "check_in_at": sess.CheckInAt, "deadline_at": sess.DeadlineAt},
		Reason: "no check-out within the allowed window"}); err != nil {
		return err
	}
	ev := baseEvent(emp, sess.BusinessDate)
	ev.CheckInAt, ev.DeadlineAt = sess.CheckInAt.UTC().Format(time.RFC3339), sess.DeadlineAt.UTC().Format(time.RFC3339)
	ev.To = recipients(ctx, q, emp, true, true, true)
	return outbox.Enqueue(ctx, q, &sess.CompanyID, events.SubjectAttAutoAbsent, ev)
}

// ---------------------------------------------------------------------------
// Check-in / check-out
// ---------------------------------------------------------------------------

type CheckInput struct {
	Lat *float64 `json:"lat"`
	Lng *float64 `json:"lng"`
}

func (in CheckInput) validate() error {
	if (in.Lat == nil) != (in.Lng == nil) {
		return httpx.Validation(map[string]string{"lat": "lat and lng must be given together"})
	}
	if in.Lat != nil && (*in.Lat < -90 || *in.Lat > 90 || *in.Lng < -180 || *in.Lng > 180) {
		return httpx.Validation(map[string]string{"lat": "coordinates out of range"})
	}
	return nil
}

type SessionView struct {
	ID           uuid.UUID  `json:"id"`
	BusinessDate string     `json:"business_date"`
	State        string     `json:"state"`
	CheckInAt    time.Time  `json:"check_in_at"`
	CheckOutAt   *time.Time `json:"check_out_at,omitempty"`
	DeadlineAt   time.Time  `json:"deadline_at"`
	LateMin      int        `json:"late_min"`
	WorkedMin    int        `json:"worked_min"`
}

func sessView(s db.AttSession) SessionView {
	return SessionView{ID: s.ID, BusinessDate: s.BusinessDate.Format(dateLayout), State: string(s.State), CheckInAt: s.CheckInAt,
		CheckOutAt: s.CheckOutAt, DeadlineAt: s.DeadlineAt, LateMin: int(s.LateMin), WorkedMin: int(s.WorkedMin)}
}

func (s *Service) CheckIn(ctx context.Context, p middleware.Principal, in CheckInput, ip *netip.Addr, ua string) (*SessionView, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	var out SessionView
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		emp, err := s.employeeOf(ctx, q, p)
		if err != nil {
			return err
		}
		co, err := q.GetCompanyByID(ctx, emp.CompanyID)
		if err != nil {
			return err
		}
		sh := loadShift(ctx, q, emp.ShiftID)
		now := s.now().UTC()
		loc := companyLoc(co)
		bd := businessDate(now, loc, sh)
		late := lateMinutes(now, loc, bd, sh)

		// D10: coordinates are recorded only where the location asks for them, and
		// are never required.
		var lat, lng *float64
		if in.Lat != nil && emp.LocationID != nil {
			if l, err := q.GetLocation(ctx, *emp.LocationID); err == nil && l.CaptureGps {
				lat, lng = in.Lat, in.Lng
			}
		}
		var uaP *string
		if ua != "" {
			if len(ua) > 400 {
				ua = ua[:400]
			}
			uaP = &ua
		}
		sess, err := q.InsertAttSession(ctx, db.InsertAttSessionParams{CompanyID: emp.CompanyID, EmployeeID: emp.ID, BusinessDate: bd,
			ShiftID: emp.ShiftID, CheckInAt: now,
			DeadlineAt: now.Add(time.Duration(co.AutoAbsentHours) * time.Hour),
			ReminderAt: now.Add(time.Duration(co.CheckoutReminderHours) * time.Hour),
			LateMin:    int32(late), CheckInIp: ip, CheckInUa: uaP, CheckInLat: lat, CheckInLng: lng})
		if err != nil {
			if c, ok := postgres.UniqueViolation(err); ok && c == "att_sessions_one_open_uq" {
				return httpx.Conflict("you are already checked in; check out first")
			}
			return err
		}
		if err := recompute(ctx, q, emp.CompanyID, emp.ID, bd, sh); err != nil {
			return err
		}
		if err := audit.Record(ctx, q, audit.Entry{CompanyID: &emp.CompanyID, Action: "ATTENDANCE_CHECK_IN", EntityType: "att_session",
			EntityID: sess.ID.String(), New: map[string]any{"business_date": bd.Format(dateLayout), "late_min": late}}); err != nil {
			return err
		}
		if late > 0 {
			ev := baseEvent(emp, bd)
			ev.CheckInAt, ev.LateMin = now.Format(time.RFC3339), late
			ev.To = recipients(ctx, q, emp, true, true, false)
			if err := outbox.Enqueue(ctx, q, &emp.CompanyID, events.SubjectAttLate, ev); err != nil {
				return err
			}
		}
		out = sessView(sess)
		return nil
	})
	if err != nil {
		return nil, postgres.MapError(err, "attendance")
	}
	return &out, nil
}

func (s *Service) CheckOut(ctx context.Context, p middleware.Principal, in CheckInput, ip *netip.Addr) (*SessionView, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	var (
		out     SessionView
		expired bool
	)
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		emp, err := s.employeeOf(ctx, q, p)
		if err != nil {
			return err
		}
		sess, err := q.GetOpenSessionForUpdate(ctx, emp.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Conflict("you are not checked in")
		} else if err != nil {
			return err
		}
		now := s.now().UTC()
		if !now.Before(sess.DeadlineAt) {
			// The monitor has not run yet: enforce the rule here, atomically.
			expired = true
			return autoAbsent(ctx, q, sess)
		}
		worked := int(now.Sub(sess.CheckInAt).Minutes())
		var lat, lng *float64
		if in.Lat != nil && sess.CheckInLat != nil { // record only where check-in recorded GPS (location policy)
			lat, lng = in.Lat, in.Lng
		}
		closed, err := q.CloseAttSession(ctx, db.CloseAttSessionParams{ID: sess.ID, CheckOutAt: &now, WorkedMin: int32(worked),
			CheckOutIp: ip, CheckOutLat: lat, CheckOutLng: lng})
		if err != nil {
			return err
		}
		if err := recompute(ctx, q, emp.CompanyID, emp.ID, sess.BusinessDate, loadShift(ctx, q, sess.ShiftID)); err != nil {
			return err
		}
		out = sessView(closed)
		return audit.Record(ctx, q, audit.Entry{CompanyID: &emp.CompanyID, Action: "ATTENDANCE_CHECK_OUT", EntityType: "att_session",
			EntityID: sess.ID.String(), New: map[string]any{"worked_min": worked}})
	})
	if err != nil {
		return nil, postgres.MapError(err, "attendance")
	}
	if expired {
		return nil, httpx.Conflict("your session passed the allowed window and was marked absent; request a regularization")
	}
	return &out, nil
}

type TodayView struct {
	State        string        `json:"state"` // CHECKED_IN | NOT_CHECKED_IN
	BusinessDate string        `json:"business_date"`
	Open         *SessionView  `json:"open_session,omitempty"`
	Sessions     []SessionView `json:"sessions"`
}

func (s *Service) Today(ctx context.Context, p middleware.Principal) (*TodayView, error) {
	out := &TodayView{State: "NOT_CHECKED_IN", Sessions: []SessionView{}}
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		emp, err := s.employeeOf(ctx, q, p)
		if err != nil {
			return err
		}
		co, err := q.GetCompanyByID(ctx, emp.CompanyID)
		if err != nil {
			return err
		}
		bd := businessDate(s.now(), companyLoc(co), loadShift(ctx, q, emp.ShiftID))
		if open, err := q.GetOpenSession(ctx, emp.ID); err == nil {
			v := sessView(open)
			out.Open, out.State, bd = &v, "CHECKED_IN", open.BusinessDate
		}
		out.BusinessDate = bd.Format(dateLayout)
		rows, err := q.ListMySessions(ctx, db.ListMySessionsParams{EmployeeID: emp.ID, BusinessDate: bd})
		for _, r := range rows {
			out.Sessions = append(out.Sessions, sessView(r))
		}
		return err
	})
	if err != nil {
		return nil, postgres.MapError(err, "attendance")
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Reports
// ---------------------------------------------------------------------------

type DayView struct {
	EmployeeID   uuid.UUID  `json:"employee_id"`
	EmpCode      string     `json:"emp_code,omitempty"`
	EmployeeName string     `json:"employee_name,omitempty"`
	BusinessDate string     `json:"business_date"`
	Status       string     `json:"status"`
	FirstIn      *time.Time `json:"first_in,omitempty"`
	LastOut      *time.Time `json:"last_out,omitempty"`
	WorkedMin    int        `json:"worked_min"`
	LateMin      int        `json:"late_min"`
}

// Range parses from/to (YYYY-MM-DD). Defaults: the last 31 days. Max span 93 days.
func Range(from, to string, now time.Time) (time.Time, time.Time, error) {
	t := dateOnly(now)
	f, e := t.AddDate(0, 0, -30), t
	var err error
	if from != "" {
		if f, err = time.Parse(dateLayout, from); err != nil {
			return f, e, httpx.Validation(map[string]string{"from": "use YYYY-MM-DD"})
		}
	}
	if to != "" {
		if e, err = time.Parse(dateLayout, to); err != nil {
			return f, e, httpx.Validation(map[string]string{"to": "use YYYY-MM-DD"})
		}
	}
	if e.Before(f) || e.Sub(f) > maxRangeDays*24*time.Hour {
		return f, e, httpx.Validation(map[string]string{"to": fmt.Sprintf("range must be 0-%d days", maxRangeDays)})
	}
	return f, e, nil
}

func (s *Service) MyDaily(ctx context.Context, p middleware.Principal, from, to time.Time) ([]DayView, error) {
	out := []DayView{}
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		emp, err := s.employeeOf(ctx, q, p)
		if err != nil {
			return err
		}
		rows, err := q.ListMyDaily(ctx, db.ListMyDailyParams{EmployeeID: emp.ID, FromDate: from, ToDate: to})
		for _, r := range rows {
			out = append(out, DayView{EmployeeID: r.EmployeeID, BusinessDate: r.BusinessDate.Format(dateLayout), Status: string(r.Status),
				FirstIn: r.FirstIn, LastOut: r.LastOut, WorkedMin: int(r.WorkedMin), LateMin: int(r.LateMin)})
		}
		return err
	})
	return out, postgres.MapError(err, "attendance")
}

// scope returns the supervisor employee id that bounds a read, or nil for admins.
func (s *Service) scope(ctx context.Context, q *db.Queries, p middleware.Principal) (*uuid.UUID, error) {
	if p.Role == string(db.UserRoleCOMPANYADMIN) {
		return nil, nil
	}
	e, err := q.GetEmployeeByUser(ctx, p.UserID)
	if err != nil {
		return nil, httpx.Forbidden("your account has no employee profile")
	}
	return &e.ID, nil
}

func (s *Service) TeamDaily(ctx context.Context, p middleware.Principal, from, to time.Time, employeeID *uuid.UUID) ([]DayView, error) {
	out := []DayView{}
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		sc, err := s.scope(ctx, q, p)
		if err != nil {
			return err
		}
		rows, err := q.ListTeamDaily(ctx, db.ListTeamDailyParams{FromDate: from, ToDate: to, ScopeSupervisor: sc, EmployeeID: employeeID})
		for _, r := range rows {
			out = append(out, DayView{EmployeeID: r.EmployeeID, EmpCode: r.EmpCode, EmployeeName: r.EmployeeName, BusinessDate: r.BusinessDate.Format(dateLayout),
				Status: string(r.Status), FirstIn: r.FirstIn, LastOut: r.LastOut, WorkedMin: int(r.WorkedMin), LateMin: int(r.LateMin)})
		}
		return err
	})
	return out, postgres.MapError(err, "attendance")
}

type AutoAbsentView struct {
	EmployeeID       uuid.UUID  `json:"employee_id"`
	EmpCode          string     `json:"emp_code"`
	EmployeeName     string     `json:"employee_name"`
	SessionID        uuid.UUID  `json:"session_id"`
	BusinessDate     string     `json:"business_date"`
	CheckInAt        time.Time  `json:"check_in_at"`
	DeadlineAt       time.Time  `json:"deadline_at"`
	MarkedAt         time.Time  `json:"marked_at"`
	CorrectedAt      *time.Time `json:"corrected_at,omitempty"`
	CorrectionReason *string    `json:"correction_reason,omitempty"`
}

func (s *Service) AutoAbsentLog(ctx context.Context, p middleware.Principal, from, to time.Time) ([]AutoAbsentView, error) {
	out := []AutoAbsentView{}
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		sc, err := s.scope(ctx, q, p)
		if err != nil {
			return err
		}
		rows, err := q.ListAutoAbsentLog(ctx, db.ListAutoAbsentLogParams{FromDate: from, ToDate: to, ScopeSupervisor: sc})
		for _, r := range rows {
			out = append(out, AutoAbsentView{EmployeeID: r.EmployeeID, EmpCode: r.EmpCode, EmployeeName: r.EmployeeName, SessionID: r.SessionID,
				BusinessDate: r.BusinessDate.Format(dateLayout), CheckInAt: r.CheckInAt, DeadlineAt: r.DeadlineAt, MarkedAt: r.MarkedAt,
				CorrectedAt: r.CorrectedAt, CorrectionReason: r.CorrectionReason})
		}
		return err
	})
	return out, postgres.MapError(err, "attendance")
}

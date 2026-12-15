package attendance

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/events"
)

const (
	// DateLayout is the wire format of business dates.
	DateLayout     = "2006-01-02"
	defaultFullMin = 480
	defaultHalfMin = 240
	regWindowDays  = 14
	maxRangeDays   = 93
)

// Service implements attendance. Clock is injectable for tests; nil = wall clock.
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

// ---------------------------------------------------------------------------
// Pure rules
// ---------------------------------------------------------------------------

func dateOnly(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func companyLoc(co Company) *time.Location {
	if l, err := time.LoadLocation(co.Timezone); err == nil {
		return l
	}
	return time.UTC
}

// businessDate implements D11: the attendance date of an overnight shift is the date
// the shift STARTED, so a 01:00 check-in on a 22:00-06:00 shift belongs to yesterday.
func businessDate(now time.Time, loc *time.Location, sh *Shift) time.Time {
	l := now.In(loc)
	d := dateOnly(l)
	if sh != nil && sh.Overnight {
		if l.Hour()*60+l.Minute() < sh.EndMin {
			d = d.AddDate(0, 0, -1)
		}
	}
	return d
}

// lateMinutes is the minutes after (shift start + grace); never negative.
func lateMinutes(now time.Time, loc *time.Location, bd time.Time, sh *Shift) int {
	if sh == nil {
		return 0
	}
	st := time.Date(bd.Year(), bd.Month(), bd.Day(), sh.StartMin/60, sh.StartMin%60, 0, 0, loc)
	late := int(now.Sub(st).Minutes()) - sh.GraceInMin
	if late < 0 {
		return 0
	}
	return late
}

func thresholds(sh *Shift) (full, half int) {
	if sh == nil {
		return defaultFullMin, defaultHalfMin
	}
	return sh.FullDayMin, sh.HalfDayMin
}

// dayStatus classifies a day from its worked minutes (before the leave override).
func dayStatus(sum DaySummary, full, half int) string {
	switch {
	case sum.HasOpen:
		return DayPresent // provisional until check-out; flips to AUTO_ABSENT at the deadline
	case sum.WorkedMin >= full:
		return DayPresent
	case sum.WorkedMin >= half:
		return DayHalfDay
	case sum.WorkedMin == 0 && sum.HasAutoAbsent:
		return DayAutoAbsent
	default:
		return DayAbsent
	}
}

// ---------------------------------------------------------------------------
// Helpers over a transaction
// ---------------------------------------------------------------------------

func (s *Service) employeeOf(ctx context.Context, tx Tx, a domain.Actor) (Employee, error) {
	e, err := tx.EmployeeByUser(ctx, a.UserID)
	if err != nil {
		return Employee{}, errNoProfile()
	}
	if e.Status != StatusActive && e.Status != StatusOnNotice {
		return Employee{}, domerr.Forbidden("your employment status does not allow attendance")
	}
	return e, nil
}

func loadShift(ctx context.Context, tx Tx, id *uuid.UUID) *Shift {
	if id == nil {
		return nil
	}
	sh, err := tx.Shift(ctx, *id)
	if err != nil {
		return nil
	}
	return &sh
}

// manualSource hides the default source so punch-derived rows serialize exactly as before.
func manualSource(s string) string {
	if s == SourcePunch {
		return ""
	}
	return s
}

// recompute rebuilds the daily row of one employee-day from its sessions. A day that a
// supervisor, admin or client file has verified is never rewritten here: UpsertDaily only
// replaces rows whose source is EMPLOYEE_PUNCH.
func recompute(ctx context.Context, tx Tx, companyID, empID uuid.UUID, date time.Time, sh *Shift) error {
	sum, err := tx.DaySummary(ctx, empID, date)
	if err != nil {
		return err
	}
	full, half := thresholds(sh)
	st := dayStatus(sum, full, half)
	if (st == DayAbsent || st == DayAutoAbsent) && sum.WorkedMin == 0 {
		if n, err := tx.CountLeaveSlots(ctx, empID, date); err == nil && n >= 2 {
			st = DayLeave // approved full-day leave outranks absence
		}
	}
	var first, last *time.Time
	if sum.FirstIn.Unix() > 0 {
		first = &sum.FirstIn
	}
	if sum.LastOut.Unix() > 0 {
		last = &sum.LastOut
	}
	return tx.UpsertDaily(ctx, DailyRecord{CompanyID: companyID, EmployeeID: empID, BusinessDate: date, Status: st,
		FirstIn: first, LastOut: last, WorkedMin: sum.WorkedMin, LateMin: sum.LateMin})
}

func baseEvent(emp Employee, date time.Time) events.AttendanceEvent {
	name := emp.FirstName
	if emp.LastName != "" {
		name += " " + emp.LastName
	}
	return events.AttendanceEvent{CompanyID: emp.CompanyID, EmployeeID: emp.ID, EmpCode: emp.EmpCode, EmployeeName: name,
		BusinessDate: date.Format(DateLayout)}
}

// autoAbsent applies the 24 h rule to one open session (caller holds the row lock).
// Used by both the monitor and the check-out path when the monitor is late.
func autoAbsent(ctx context.Context, tx Tx, sess Session) error {
	if err := tx.MarkSessionAutoAbsent(ctx, sess.ID); err != nil {
		return err
	}
	if err := tx.LogAutoAbsent(ctx, sess); err != nil {
		return err
	}
	emp, err := tx.EmployeeByID(ctx, sess.EmployeeID)
	if err != nil {
		return err
	}
	if err := recompute(ctx, tx, sess.CompanyID, sess.EmployeeID, sess.BusinessDate, loadShift(ctx, tx, sess.ShiftID)); err != nil {
		return err
	}
	if err := tx.Audit(ctx, domain.AuditEntry{CompanyID: &sess.CompanyID, Action: "ATTENDANCE_AUTO_ABSENT", EntityType: "att_session",
		EntityID: sess.ID.String(), Previous: map[string]any{"state": "OPEN"}, New: map[string]any{"state": "AUTO_ABSENT", "check_in_at": sess.CheckInAt, "deadline_at": sess.DeadlineAt},
		Reason: "no check-out within the allowed window"}); err != nil {
		return err
	}
	ev := baseEvent(emp, sess.BusinessDate)
	ev.CheckInAt, ev.DeadlineAt = sess.CheckInAt.UTC().Format(time.RFC3339), sess.DeadlineAt.UTC().Format(time.RFC3339)
	ev.To = tx.Recipients(ctx, emp, true, true, true)
	return tx.Publish(ctx, sess.CompanyID, events.SubjectAttAutoAbsent, ev)
}

// ---------------------------------------------------------------------------
// Check-in / check-out
// ---------------------------------------------------------------------------

// CheckInput carries the optional coordinates of a check-in/out.
type CheckInput struct {
	Lat *float64 `json:"lat"`
	Lng *float64 `json:"lng"`
}

func (in CheckInput) validate() error {
	if (in.Lat == nil) != (in.Lng == nil) {
		return domerr.Validation(map[string]string{"lat": "lat and lng must be given together"})
	}
	if in.Lat != nil && (*in.Lat < -90 || *in.Lat > 90 || *in.Lng < -180 || *in.Lng > 180) {
		return domerr.Validation(map[string]string{"lat": "coordinates out of range"})
	}
	return nil
}

// SessionView is the API shape of a session.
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

func sessView(s Session) SessionView {
	return SessionView{ID: s.ID, BusinessDate: s.BusinessDate.Format(DateLayout), State: s.State, CheckInAt: s.CheckInAt,
		CheckOutAt: s.CheckOutAt, DeadlineAt: s.DeadlineAt, LateMin: s.LateMin, WorkedMin: s.WorkedMin}
}

// CheckIn opens a session for the caller.
func (s *Service) CheckIn(ctx context.Context, a domain.Actor, in CheckInput, ip *netip.Addr, ua string) (*SessionView, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	var out SessionView
	err := s.UoW.Do(ctx, a, "attendance", func(ctx context.Context, tx Tx) error {
		emp, err := s.employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		co, err := tx.Company(ctx, emp.CompanyID)
		if err != nil {
			return err
		}
		sh := loadShift(ctx, tx, emp.ShiftID)
		now := s.Now().UTC()
		loc := companyLoc(co)
		bd := businessDate(now, loc, sh)
		late := lateMinutes(now, loc, bd, sh)

		// D10: coordinates are recorded only where the location asks for them, and
		// are never required.
		var lat, lng *float64
		if in.Lat != nil && emp.LocationID != nil {
			if capture, err := tx.CapturesGPS(ctx, *emp.LocationID); err == nil && capture {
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
		sess, err := tx.InsertSession(ctx, NewSession{CompanyID: emp.CompanyID, EmployeeID: emp.ID, BusinessDate: bd,
			ShiftID: emp.ShiftID, CheckInAt: now,
			DeadlineAt: now.Add(time.Duration(co.AutoAbsentHours) * time.Hour),
			ReminderAt: now.Add(time.Duration(co.CheckoutReminderHours) * time.Hour),
			LateMin:    late, IP: ip, UserAgent: uaP, Lat: lat, Lng: lng})
		if err != nil {
			return err
		}
		if err := recompute(ctx, tx, emp.CompanyID, emp.ID, bd, sh); err != nil {
			return err
		}
		if err := tx.Audit(ctx, domain.AuditEntry{CompanyID: &emp.CompanyID, Action: "ATTENDANCE_CHECK_IN", EntityType: "att_session",
			EntityID: sess.ID.String(), New: map[string]any{"business_date": bd.Format(DateLayout), "late_min": late}}); err != nil {
			return err
		}
		if late > 0 {
			ev := baseEvent(emp, bd)
			ev.CheckInAt, ev.LateMin = now.Format(time.RFC3339), late
			ev.To = tx.Recipients(ctx, emp, true, true, false)
			if err := tx.Publish(ctx, emp.CompanyID, events.SubjectAttLate, ev); err != nil {
				return err
			}
		}
		out = sessView(sess)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// CheckOut closes the caller's open session, or marks it auto-absent when the window passed.
func (s *Service) CheckOut(ctx context.Context, a domain.Actor, in CheckInput, ip *netip.Addr) (*SessionView, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	var (
		out     SessionView
		expired bool
	)
	err := s.UoW.Do(ctx, a, "attendance", func(ctx context.Context, tx Tx) error {
		emp, err := s.employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		sess, err := tx.OpenSessionForUpdate(ctx, emp.ID)
		if errors.Is(err, domain.ErrNoRows) {
			return domerr.Conflict("you are not checked in")
		} else if err != nil {
			return err
		}
		now := s.Now().UTC()
		if !now.Before(sess.DeadlineAt) {
			// The monitor has not run yet: enforce the rule here, atomically.
			expired = true
			return autoAbsent(ctx, tx, sess)
		}
		worked := int(now.Sub(sess.CheckInAt).Minutes())
		var lat, lng *float64
		if in.Lat != nil && sess.CheckInLat != nil { // record only where check-in recorded GPS (location policy)
			lat, lng = in.Lat, in.Lng
		}
		closed, err := tx.CloseSession(ctx, SessionClose{ID: sess.ID, At: now, WorkedMin: worked, IP: ip, Lat: lat, Lng: lng})
		if err != nil {
			return err
		}
		if err := recompute(ctx, tx, emp.CompanyID, emp.ID, sess.BusinessDate, loadShift(ctx, tx, sess.ShiftID)); err != nil {
			return err
		}
		out = sessView(closed)
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &emp.CompanyID, Action: "ATTENDANCE_CHECK_OUT", EntityType: "att_session",
			EntityID: sess.ID.String(), New: map[string]any{"worked_min": worked}})
	})
	if err != nil {
		return nil, err
	}
	if expired {
		return nil, domerr.Conflict("your session passed the allowed window and was marked absent; request a regularization")
	}
	return &out, nil
}

// TodayView is the caller's current attendance state.
type TodayView struct {
	State        string        `json:"state"` // CHECKED_IN | NOT_CHECKED_IN
	BusinessDate string        `json:"business_date"`
	Open         *SessionView  `json:"open_session,omitempty"`
	Sessions     []SessionView `json:"sessions"`
}

// Today returns the caller's sessions for the current business date.
func (s *Service) Today(ctx context.Context, a domain.Actor) (*TodayView, error) {
	out := &TodayView{State: "NOT_CHECKED_IN", Sessions: []SessionView{}}
	err := s.UoW.Do(ctx, a, "attendance", func(ctx context.Context, tx Tx) error {
		emp, err := s.employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		co, err := tx.Company(ctx, emp.CompanyID)
		if err != nil {
			return err
		}
		bd := businessDate(s.Now(), companyLoc(co), loadShift(ctx, tx, emp.ShiftID))
		if open, err := tx.OpenSession(ctx, emp.ID); err == nil {
			v := sessView(open)
			out.Open, out.State, bd = &v, "CHECKED_IN", open.BusinessDate
		}
		out.BusinessDate = bd.Format(DateLayout)
		rows, err := tx.SessionsOn(ctx, emp.ID, bd)
		for _, r := range rows {
			out.Sessions = append(out.Sessions, sessView(r))
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Reports
// ---------------------------------------------------------------------------

// DayView is one row of a daily report.
type DayView struct {
	EmployeeID   uuid.UUID  `json:"employee_id"`
	EmpCode      string     `json:"emp_code,omitempty"`
	EmployeeName string     `json:"employee_name,omitempty"`
	ProjectCode  *string    `json:"project_code,omitempty"`
	BusinessDate string     `json:"business_date"`
	Status       string     `json:"status"`
	FirstIn      *time.Time `json:"first_in,omitempty"`
	LastOut      *time.Time `json:"last_out,omitempty"`
	WorkedMin    int        `json:"worked_min"`
	LateMin      int        `json:"late_min"`
	// Additive provenance fields (omitted for punch-derived days, so existing clients are unaffected).
	Source           string     `json:"source,omitempty"`
	VerifiedBy       *uuid.UUID `json:"verified_by,omitempty"`
	VerifiedAt       *time.Time `json:"verified_at,omitempty"`
	VerificationNote string     `json:"verification_note,omitempty"`
	ClientReference  string     `json:"client_reference,omitempty"`
	// Payable overtime: only time worked inside an approved slot; 0 without one.
	ApprovedOTMin int `json:"approved_ot_minutes"`
}

// Range parses from/to (YYYY-MM-DD). Defaults: the last 31 days. Max span 93 days.
func Range(from, to string, now time.Time) (time.Time, time.Time, error) {
	t := dateOnly(now)
	f, e := t.AddDate(0, 0, -30), t
	var err error
	if from != "" {
		if f, err = time.Parse(DateLayout, from); err != nil {
			return f, e, domerr.Validation(map[string]string{"from": "use YYYY-MM-DD"})
		}
	}
	if to != "" {
		if e, err = time.Parse(DateLayout, to); err != nil {
			return f, e, domerr.Validation(map[string]string{"to": "use YYYY-MM-DD"})
		}
	}
	if e.Before(f) || e.Sub(f) > maxRangeDays*24*time.Hour {
		return f, e, domerr.Validation(map[string]string{"to": fmt.Sprintf("range must be 0-%d days", maxRangeDays)})
	}
	return f, e, nil
}

func dayView(r DailyRecord) DayView {
	return DayView{EmployeeID: r.EmployeeID, EmpCode: r.EmpCode, EmployeeName: r.EmployeeName, ProjectCode: r.ProjectCode, BusinessDate: r.BusinessDate.Format(DateLayout),
		Status: r.Status, FirstIn: r.FirstIn, LastOut: r.LastOut, WorkedMin: r.WorkedMin, LateMin: r.LateMin,
		Source: manualSource(r.Source), VerifiedBy: r.VerifiedBy, VerifiedAt: r.VerifiedAt, VerificationNote: r.VerificationNote, ClientReference: r.ClientReference, ApprovedOTMin: r.ApprovedOTMin}
}

// MyDaily returns the caller's daily roll-up for a range.
func (s *Service) MyDaily(ctx context.Context, a domain.Actor, from, to time.Time) ([]DayView, error) {
	out := []DayView{}
	err := s.UoW.Do(ctx, a, "attendance", func(ctx context.Context, tx Tx) error {
		emp, err := s.employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		rows, err := tx.DailyRange(ctx, emp.ID, from, to)
		for _, r := range rows {
			out = append(out, dayView(r))
		}
		return err
	})
	return out, err
}

// scope returns the supervisor employee id that bounds a read, or nil for admins.
func (s *Service) scope(ctx context.Context, tx Tx, a domain.Actor) (*uuid.UUID, error) {
	if a.Role == RoleCompanyAdmin {
		return nil, nil
	}
	e, err := tx.EmployeeByUser(ctx, a.UserID)
	if err != nil {
		return nil, errNoProfile()
	}
	return &e.ID, nil
}

// TeamDaily returns the daily roll-up of the caller's team (everyone, for admins).
func (s *Service) TeamDaily(ctx context.Context, a domain.Actor, from, to time.Time, employeeID, projectID *uuid.UUID) ([]DayView, error) {
	out := []DayView{}
	err := s.UoW.Do(ctx, a, "attendance", func(ctx context.Context, tx Tx) error {
		sc, err := s.scope(ctx, tx, a)
		if err != nil {
			return err
		}
		rows, err := tx.TeamDaily(ctx, TeamFilter{From: from, To: to, ScopeSupervisor: sc, EmployeeID: employeeID, ProjectID: projectID})
		for _, r := range rows {
			out = append(out, dayView(r))
		}
		return err
	})
	return out, err
}

// AutoAbsentView is one row of the auto-absent log.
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

// AutoAbsentLog lists the auto-absent markings visible to the caller.
func (s *Service) AutoAbsentLog(ctx context.Context, a domain.Actor, from, to time.Time) ([]AutoAbsentView, error) {
	out := []AutoAbsentView{}
	err := s.UoW.Do(ctx, a, "attendance", func(ctx context.Context, tx Tx) error {
		sc, err := s.scope(ctx, tx, a)
		if err != nil {
			return err
		}
		rows, err := tx.AutoAbsentLog(ctx, from, to, sc)
		for _, r := range rows {
			out = append(out, AutoAbsentView{EmployeeID: r.EmployeeID, EmpCode: r.EmpCode, EmployeeName: r.EmployeeName, SessionID: r.SessionID,
				BusinessDate: r.BusinessDate.Format(DateLayout), CheckInAt: r.CheckInAt, DeadlineAt: r.DeadlineAt, MarkedAt: r.MarkedAt,
				CorrectedAt: r.CorrectedAt, CorrectionReason: r.CorrectionReason})
		}
		return err
	})
	return out, err
}

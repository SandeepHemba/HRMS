package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/domain/attendance"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/domain"
	pg "github.com/SandeepHemba/HRMS/shared/platform/postgres"
	"github.com/SandeepHemba/HRMS/shared/timeutil"
)

// AttendanceUnitOfWork implements attendance.UnitOfWork.
type AttendanceUnitOfWork struct{ Store *Store }

var _ attendance.UnitOfWork = (*AttendanceUnitOfWork)(nil)

// Do runs fn in a tenant-scoped transaction.
func (u *AttendanceUnitOfWork) Do(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx attendance.Tx) error) error {
	return u.Store.runTx(ctx, a, what, func(ctx context.Context, tx pgx.Tx, q *db.Queries) error { return fn(ctx, &attTx{q: q, tx: tx}) })
}

// System runs fn in a system transaction as the SYSTEM actor.
func (u *AttendanceUnitOfWork) System(ctx context.Context, fn func(ctx context.Context, tx attendance.Tx) error) error {
	return u.Store.system(ctx, func(ctx context.Context, q *db.Queries) error { return fn(ctx, &attTx{q: q}) })
}

// attTx.tx is nil in the background monitor's system transaction, which only uses the generated queries.
type attTx struct {
	q  *db.Queries
	tx pgx.Tx
}

var _ attendance.Tx = (*attTx)(nil)

func attEmployee(e db.Employee) attendance.Employee {
	return attendance.Employee{ID: e.ID, CompanyID: e.CompanyID, UserID: e.UserID, EmpCode: e.EmpCode, FirstName: e.FirstName, LastName: e.LastName,
		Email: e.Email, Status: string(e.Status), ShiftID: e.ShiftID, LocationID: e.LocationID, SupervisorID: e.SupervisorID, DOJ: e.Doj}
}

func attSession(s db.AttSession) attendance.Session {
	return attendance.Session{ID: s.ID, CompanyID: s.CompanyID, EmployeeID: s.EmployeeID, BusinessDate: s.BusinessDate, ShiftID: s.ShiftID,
		State: string(s.State), CheckInAt: s.CheckInAt, CheckOutAt: s.CheckOutAt, DeadlineAt: s.DeadlineAt, LateMin: int(s.LateMin),
		WorkedMin: int(s.WorkedMin), CheckInLat: s.CheckInLat}
}

func attSessions(rows []db.AttSession) []attendance.Session {
	out := make([]attendance.Session, 0, len(rows))
	for _, r := range rows {
		out = append(out, attSession(r))
	}
	return out
}

func regOf(r db.AttRegularization) attendance.Regularization {
	return attendance.Regularization{ID: r.ID, EmployeeID: r.EmployeeID, BusinessDate: r.BusinessDate, ReqIn: r.ReqIn, ReqOut: r.ReqOut,
		Reason: r.Reason, Status: string(r.Status), DecidedAt: r.DecidedAt, Remarks: r.Remarks, CreatedAt: r.CreatedAt}
}

// ---- Employees, company, shift, location ------------------------------------

func (t *attTx) EmployeeByUser(ctx context.Context, userID uuid.UUID) (attendance.Employee, error) {
	e, err := t.q.GetEmployeeByUser(ctx, userID)
	return attEmployee(e), nr(err)
}

func (t *attTx) EmployeeByCode(ctx context.Context, code string) (attendance.Employee, error) {
	e, err := t.q.GetEmployeeByCode(ctx, code)
	return attEmployee(e), nr(err)
}

func (t *attTx) EmployeeByID(ctx context.Context, id uuid.UUID) (attendance.Employee, error) {
	e, err := t.q.GetEmployeeByID(ctx, id)
	return attEmployee(e), nr(err)
}

func (t *attTx) Company(ctx context.Context, id uuid.UUID) (attendance.Company, error) {
	c, err := t.q.GetCompanyByID(ctx, id)
	return attendance.Company{ID: c.ID, Timezone: c.Timezone, AutoAbsentHours: int(c.AutoAbsentHours),
		CheckoutReminderHours: int(c.CheckoutReminderHours)}, nr(err)
}

func (t *attTx) Shift(ctx context.Context, id uuid.UUID) (attendance.Shift, error) {
	s, err := t.q.GetShift(ctx, id)
	return attendance.Shift{ID: s.ID, StartMin: timeutil.ClockMinutes(s.StartTime), EndMin: timeutil.ClockMinutes(s.EndTime),
		Overnight: s.IsOvernight != nil && *s.IsOvernight, GraceInMin: int(s.GraceInMin), HalfDayMin: int(s.HalfDayMin),
		FullDayMin: int(s.FullDayMin)}, nr(err)
}

func (t *attTx) CapturesGPS(ctx context.Context, locationID uuid.UUID) (bool, error) {
	l, err := t.q.GetLocation(ctx, locationID)
	return l.CaptureGps, nr(err)
}

// ---- Sessions -----------------------------------------------------------------

func (t *attTx) InsertSession(ctx context.Context, s attendance.NewSession) (attendance.Session, error) {
	row, err := t.q.InsertAttSession(ctx, db.InsertAttSessionParams{CompanyID: s.CompanyID, EmployeeID: s.EmployeeID, BusinessDate: s.BusinessDate,
		ShiftID: s.ShiftID, CheckInAt: s.CheckInAt, DeadlineAt: s.DeadlineAt, ReminderAt: s.ReminderAt, LateMin: int32(s.LateMin),
		CheckInIp: s.IP, CheckInUa: s.UserAgent, CheckInLat: s.Lat, CheckInLng: s.Lng})
	if err != nil {
		if c, ok := pg.UniqueViolation(err); ok && c == "att_sessions_one_open_uq" {
			return attendance.Session{}, attendance.ErrAlreadyCheckedIn()
		}
		return attendance.Session{}, err
	}
	return attSession(row), nil
}

func (t *attTx) OpenSession(ctx context.Context, employeeID uuid.UUID) (attendance.Session, error) {
	s, err := t.q.GetOpenSession(ctx, employeeID)
	return attSession(s), nr(err)
}

func (t *attTx) OpenSessionForUpdate(ctx context.Context, employeeID uuid.UUID) (attendance.Session, error) {
	s, err := t.q.GetOpenSessionForUpdate(ctx, employeeID)
	return attSession(s), nr(err)
}

func (t *attTx) CloseSession(ctx context.Context, c attendance.SessionClose) (attendance.Session, error) {
	at := c.At
	s, err := t.q.CloseAttSession(ctx, db.CloseAttSessionParams{ID: c.ID, CheckOutAt: &at, WorkedMin: int32(c.WorkedMin),
		CheckOutIp: c.IP, CheckOutLat: c.Lat, CheckOutLng: c.Lng})
	return attSession(s), nr(err)
}

func (t *attTx) MarkSessionAutoAbsent(ctx context.Context, id uuid.UUID) error {
	return nr(t.q.MarkSessionAutoAbsent(ctx, id))
}

func (t *attTx) LogAutoAbsent(ctx context.Context, s attendance.Session) error {
	return t.q.InsertAutoAbsentLog(ctx, db.InsertAutoAbsentLogParams{CompanyID: s.CompanyID, EmployeeID: s.EmployeeID, SessionID: s.ID,
		BusinessDate: s.BusinessDate, CheckInAt: s.CheckInAt, DeadlineAt: s.DeadlineAt})
}

func (t *attTx) SessionsOn(ctx context.Context, employeeID uuid.UUID, date time.Time) ([]attendance.Session, error) {
	rows, err := t.q.ListMySessions(ctx, db.ListMySessionsParams{EmployeeID: employeeID, BusinessDate: date})
	return attSessions(rows), err
}

func (t *attTx) CountOverlapping(ctx context.Context, employeeID uuid.UUID, in, out time.Time) (int, error) {
	n, err := t.q.CountOverlappingSessions(ctx, db.CountOverlappingSessionsParams{EmployeeID: employeeID, ReqIn: &in, ReqOut: out})
	return int(n), err
}

// ---- Daily roll-up and reports ---------------------------------------------------

func (t *attTx) DaySummary(ctx context.Context, employeeID uuid.UUID, date time.Time) (attendance.DaySummary, error) {
	s, err := t.q.DaySummary(ctx, db.DaySummaryParams{EmployeeID: employeeID, BusinessDate: date})
	return attendance.DaySummary{WorkedMin: int(s.WorkedMin), FirstIn: s.FirstIn, LastOut: s.LastOut, LateMin: int(s.LateMin),
		HasAutoAbsent: s.HasAutoAbsent, HasOpen: s.HasOpen}, nr(err)
}

func (t *attTx) CountLeaveSlots(ctx context.Context, employeeID uuid.UUID, date time.Time) (int, error) {
	n, err := t.q.CountLeaveSlots(ctx, db.CountLeaveSlotsParams{EmployeeID: employeeID, Day: date})
	return int(n), err
}

func (t *attTx) UpsertDaily(ctx context.Context, d attendance.DailyRecord) error {
	return t.q.UpsertAttDaily(ctx, db.UpsertAttDailyParams{CompanyID: d.CompanyID, EmployeeID: d.EmployeeID, BusinessDate: d.BusinessDate,
		Status: db.AttDayStatus(d.Status), FirstIn: d.FirstIn, LastOut: d.LastOut, WorkedMin: int32(d.WorkedMin), LateMin: int32(d.LateMin)})
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func optStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (t *attTx) DailyOn(ctx context.Context, employeeID uuid.UUID, date time.Time) (attendance.DailyRecord, error) {
	r, err := t.q.GetAttDaily(ctx, db.GetAttDailyParams{EmployeeID: employeeID, BusinessDate: date})
	if err != nil {
		return attendance.DailyRecord{}, nr(err)
	}
	return attendance.DailyRecord{CompanyID: r.CompanyID, EmployeeID: r.EmployeeID, BusinessDate: r.BusinessDate, Status: string(r.Status),
		FirstIn: r.FirstIn, LastOut: r.LastOut, WorkedMin: int(r.WorkedMin), LateMin: int(r.LateMin), Source: string(r.Source),
		VerifiedBy: r.VerifiedBy, VerifiedAt: r.VerifiedAt, VerificationNote: deref(r.VerificationNote), ClientReference: deref(r.ClientReference)}, nil
}

func (t *attTx) SaveManualDaily(ctx context.Context, m attendance.ManualDay, workedMin int) error {
	by := m.ActorID
	note := m.Reason
	return t.q.UpsertManualAttDaily(ctx, db.UpsertManualAttDailyParams{CompanyID: m.CompanyID, EmployeeID: m.EmployeeID, BusinessDate: m.BusinessDate,
		Status: db.AttDayStatus(m.Status), FirstIn: m.In, LastOut: m.Out, WorkedMin: int32(workedMin), Source: db.AttSource(m.Source),
		VerifiedBy: &by, VerificationNote: &note, ClientReference: optStr(m.ClientReference)})
}

func (t *attTx) MarkVerified(ctx context.Context, employeeID uuid.UUID, date time.Time, by uuid.UUID, note string) error {
	return t.q.MarkAttDailyVerified(ctx, db.MarkAttDailyVerifiedParams{VerifiedBy: &by, VerificationNote: optStr(note), EmployeeID: employeeID, BusinessDate: date})
}

func (t *attTx) InsertDailyHistory(ctx context.Context, h attendance.DailyHistoryEntry) error {
	p := db.InsertAttDailyHistoryParams{CompanyID: h.CompanyID, EmployeeID: h.EmployeeID, BusinessDate: h.BusinessDate, Action: h.Action,
		NewStatus: db.AttDayStatus(h.NewStatus), NewSource: db.AttSource(h.NewSource), OldFirstIn: h.OldFirstIn, OldLastOut: h.OldLastOut,
		NewFirstIn: h.NewFirstIn, NewLastOut: h.NewLastOut, Reason: h.Reason, ClientReference: optStr(h.ClientReference), ActorID: h.ActorID}
	if h.OldStatus != "" {
		st, src := db.AttDayStatus(h.OldStatus), db.AttSource(h.OldSource)
		p.OldStatus, p.OldSource = &st, &src
	}
	return t.q.InsertAttDailyHistory(ctx, p)
}

func (t *attTx) DailyHistory(ctx context.Context, employeeID uuid.UUID, from, to time.Time) ([]attendance.DailyHistoryEntry, error) {
	rows, err := t.q.ListAttDailyHistory(ctx, db.ListAttDailyHistoryParams{EmployeeID: employeeID, FromDate: from, ToDate: to})
	var out []attendance.DailyHistoryEntry
	for _, r := range rows {
		e := attendance.DailyHistoryEntry{ID: r.ID, CompanyID: r.CompanyID, EmployeeID: r.EmployeeID, BusinessDate: r.BusinessDate, Action: r.Action,
			NewStatus: string(r.NewStatus), NewSource: string(r.NewSource), OldFirstIn: r.OldFirstIn, OldLastOut: r.OldLastOut, NewFirstIn: r.NewFirstIn,
			NewLastOut: r.NewLastOut, Reason: r.Reason, ClientReference: deref(r.ClientReference), ActorID: r.ActorID, CreatedAt: r.CreatedAt}
		if r.OldStatus != nil {
			e.OldStatus = string(*r.OldStatus)
		}
		if r.OldSource != nil {
			e.OldSource = string(*r.OldSource)
		}
		out = append(out, e)
	}
	return out, err
}

func (t *attTx) DailyRange(ctx context.Context, employeeID uuid.UUID, from, to time.Time) ([]attendance.DailyRecord, error) {
	rows, err := t.q.ListMyDaily(ctx, db.ListMyDailyParams{EmployeeID: employeeID, FromDate: from, ToDate: to})
	var out []attendance.DailyRecord
	for _, r := range rows {
		out = append(out, attendance.DailyRecord{EmployeeID: r.EmployeeID, BusinessDate: r.BusinessDate, Status: string(r.Status),
			FirstIn: r.FirstIn, LastOut: r.LastOut, WorkedMin: int(r.WorkedMin), LateMin: int(r.LateMin),
			Source: string(r.Source), VerifiedBy: r.VerifiedBy, VerifiedAt: r.VerifiedAt, VerificationNote: deref(r.VerificationNote),
			ClientReference: deref(r.ClientReference)})
	}
	if err == nil {
		err = t.fillOT(ctx, out, from, to, &employeeID)
	}
	return out, err
}

func (t *attTx) TeamDaily(ctx context.Context, f attendance.TeamFilter) ([]attendance.DailyRecord, error) {
	rows, err := t.q.ListTeamDaily(ctx, db.ListTeamDailyParams{FromDate: f.From, ToDate: f.To, ScopeSupervisor: f.ScopeSupervisor, EmployeeID: f.EmployeeID, ProjectID: f.ProjectID})
	var out []attendance.DailyRecord
	for _, r := range rows {
		out = append(out, attendance.DailyRecord{EmployeeID: r.EmployeeID, EmpCode: r.EmpCode, EmployeeName: r.EmployeeName, ProjectCode: r.ProjectCode, BusinessDate: r.BusinessDate,
			Status: string(r.Status), FirstIn: r.FirstIn, LastOut: r.LastOut, WorkedMin: int(r.WorkedMin), LateMin: int(r.LateMin),
			Source: string(r.Source), VerifiedBy: r.VerifiedBy, VerifiedAt: r.VerifiedAt, VerificationNote: deref(r.VerificationNote),
			ClientReference: deref(r.ClientReference)})
	}
	if err == nil {
		err = t.fillOT(ctx, out, f.From, f.To, f.EmployeeID)
	}
	return out, err
}

func (t *attTx) AutoAbsentLog(ctx context.Context, from, to time.Time, scopeSupervisor *uuid.UUID) ([]attendance.AutoAbsentEntry, error) {
	rows, err := t.q.ListAutoAbsentLog(ctx, db.ListAutoAbsentLogParams{FromDate: from, ToDate: to, ScopeSupervisor: scopeSupervisor})
	var out []attendance.AutoAbsentEntry
	for _, r := range rows {
		out = append(out, attendance.AutoAbsentEntry{EmployeeID: r.EmployeeID, EmpCode: r.EmpCode, EmployeeName: r.EmployeeName, SessionID: r.SessionID,
			BusinessDate: r.BusinessDate, CheckInAt: r.CheckInAt, DeadlineAt: r.DeadlineAt, MarkedAt: r.MarkedAt, CorrectedAt: r.CorrectedAt,
			CorrectionReason: r.CorrectionReason})
	}
	return out, err
}

// ---- Regularizations --------------------------------------------------------------

func (t *attTx) InsertRegularization(ctx context.Context, r attendance.NewRegularization) (attendance.Regularization, error) {
	row, err := t.q.InsertRegularization(ctx, db.InsertRegularizationParams{CompanyID: r.CompanyID, EmployeeID: r.EmployeeID, BusinessDate: r.BusinessDate,
		ReqIn: r.ReqIn, ReqOut: r.ReqOut, Reason: r.Reason})
	if err != nil {
		if c, ok := pg.UniqueViolation(err); ok && c == "att_reg_one_pending_uq" {
			return attendance.Regularization{}, attendance.ErrRegularizationPending()
		}
		return attendance.Regularization{}, err
	}
	return regOf(row), nil
}

func (t *attTx) RegularizationForUpdate(ctx context.Context, id uuid.UUID) (attendance.Regularization, error) {
	r, err := t.q.GetRegularizationForUpdate(ctx, id)
	return regOf(r), nr(err)
}

func (t *attTx) CancelRegularization(ctx context.Context, id uuid.UUID) (attendance.Regularization, error) {
	r, err := t.q.CancelRegularization(ctx, id)
	return regOf(r), nr(err)
}

func (t *attTx) DecideRegularization(ctx context.Context, id uuid.UUID, status string, decidedBy uuid.UUID, remarks string) (attendance.Regularization, error) {
	r, err := t.q.DecideRegularization(ctx, db.DecideRegularizationParams{ID: id, Status: db.RegStatus(status), DecidedBy: &decidedBy, Remarks: strPtr(remarks)})
	return regOf(r), nr(err)
}

func (t *attTx) InsertRegularizedSession(ctx context.Context, s attendance.RegularizedSession) error {
	out := s.Out
	_, err := t.q.InsertRegularizedSession(ctx, db.InsertRegularizedSessionParams{CompanyID: s.CompanyID, EmployeeID: s.EmployeeID,
		BusinessDate: s.BusinessDate, ShiftID: s.ShiftID, CheckInAt: s.In, CheckOutAt: &out, WorkedMin: int32(s.WorkedMin)})
	return err
}

func (t *attTx) CorrectAutoAbsent(ctx context.Context, correctedBy uuid.UUID, reason string, employeeID uuid.UUID, date time.Time) error {
	return t.q.CorrectAutoAbsentLog(ctx, db.CorrectAutoAbsentLogParams{CorrectedBy: &correctedBy, Reason: &reason, EmployeeID: employeeID, BusinessDate: date})
}

func (t *attTx) ListRegularizations(ctx context.Context, f attendance.RegFilter) ([]attendance.Regularization, error) {
	args := db.ListRegularizationsParams{EmployeeID: f.EmployeeID, ScopeSupervisor: f.ScopeSupervisor}
	if f.Status != "" {
		st := db.RegStatus(f.Status)
		args.Status = &st
	}
	rows, err := t.q.ListRegularizations(ctx, args)
	var out []attendance.Regularization
	for _, r := range rows {
		reg := regOf(db.AttRegularization{ID: r.ID, EmployeeID: r.EmployeeID, BusinessDate: r.BusinessDate, ReqIn: r.ReqIn, ReqOut: r.ReqOut,
			Reason: r.Reason, Status: r.Status, DecidedAt: r.DecidedAt, Remarks: r.Remarks, CreatedAt: r.CreatedAt})
		reg.EmpCode, reg.EmployeeName = r.EmpCode, r.EmployeeName
		out = append(out, reg)
	}
	return out, err
}

// ---- Monitor ------------------------------------------------------------------------

func (t *attTx) ClaimReminderSessions(ctx context.Context, limit int) ([]attendance.Session, error) {
	rows, err := t.q.ClaimReminderSessions(ctx, int32(limit))
	return attSessions(rows), err
}

func (t *attTx) MarkReminderSent(ctx context.Context, id uuid.UUID) error {
	return t.q.MarkReminderSent(ctx, id)
}

func (t *attTx) ClaimExpiredSessions(ctx context.Context, limit int) ([]attendance.Session, error) {
	rows, err := t.q.ClaimExpiredSessions(ctx, int32(limit))
	return attSessions(rows), err
}

// ---- Notifications and audit ---------------------------------------------------------

func (t *attTx) Recipients(ctx context.Context, e attendance.Employee, toEmployee, toSupervisor, toAdmins bool) []string {
	return recipients(ctx, t.q, e.ID, e.CompanyID, e.Email, toEmployee, toSupervisor, toAdmins)
}

func (t *attTx) Publish(ctx context.Context, companyID uuid.UUID, subject string, payload any) error {
	return publish(ctx, t.q, companyID, subject, payload)
}

func (t *attTx) Audit(ctx context.Context, e domain.AuditEntry) error { return auditWith(ctx, t.q, e) }

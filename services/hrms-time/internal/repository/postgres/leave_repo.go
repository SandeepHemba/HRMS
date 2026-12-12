package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/domain/leave"
	"github.com/SandeepHemba/HRMS/shared/audit"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/domain"
	pg "github.com/SandeepHemba/HRMS/shared/platform/postgres"
)

// LeaveUnitOfWork implements leave.UnitOfWork.
type LeaveUnitOfWork struct{ Store *Store }

var _ leave.UnitOfWork = (*LeaveUnitOfWork)(nil)

// Do runs fn in a tenant-scoped transaction.
func (u *LeaveUnitOfWork) Do(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx leave.Tx) error) error {
	return u.Store.runTx(ctx, a, what, func(ctx context.Context, tx pgx.Tx, q *db.Queries) error { return fn(ctx, &leaveTx{q: q, tx: tx}) })
}

// System runs fn in a system transaction as the SYSTEM actor.
func (u *LeaveUnitOfWork) System(ctx context.Context, fn func(ctx context.Context, tx leave.Tx) error) error {
	return u.Store.DB.WithSystemTx(ctx, func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
		return fn(audit.WithMeta(ctx, audit.System("")), &leaveTx{q: q, tx: tx})
	})
}

type leaveTx struct {
	q  *db.Queries
	tx pgx.Tx
}

var _ leave.Tx = (*leaveTx)(nil)

func leaveEmployee(e db.Employee) leave.Employee {
	return leave.Employee{ID: e.ID, CompanyID: e.CompanyID, UserID: e.UserID, EmpCode: e.EmpCode, FirstName: e.FirstName, LastName: e.LastName,
		Email: e.Email, Gender: genderPtr(e.Gender), Status: string(e.Status), ShiftID: e.ShiftID, LocationID: e.LocationID,
		SupervisorID: e.SupervisorID, DOJ: e.Doj}
}

func leaveType(t db.LeaveType) leave.Type {
	return leave.Type{ID: t.ID, Active: t.Active, TypeSpec: leave.TypeSpec{Code: t.Code, Name: t.Name, Paid: t.Paid, Tracked: t.Tracked,
		Accrual: string(t.Accrual), AnnualDays: t.AnnualDays, CarryForwardMax: t.CarryForwardMax, HalfDayAllowed: t.HalfDayAllowed,
		Gender: genderPtr(t.Gender), MaxConsecutiveDays: t.MaxConsecutiveDays, CountWeeklyOffs: t.CountWeeklyOffs}}
}

func genderOf(g *string) *db.Gender {
	if g == nil {
		return nil
	}
	v := db.Gender(*g)
	return &v
}

func application(a db.LeaveApplication) leave.Application {
	return leave.Application{ID: a.ID, CompanyID: a.CompanyID, EmployeeID: a.EmployeeID, LeaveTypeID: a.LeaveTypeID, From: a.FromDate, To: a.ToDate,
		Half: string(a.HalfDay), Days: a.Days, Reason: a.Reason, Status: string(a.Status), DecidedAt: a.DecidedAt, Remarks: a.Remarks, CreatedAt: a.CreatedAt}
}

// ---- Employees, company, shift -------------------------------------------------

func (t *leaveTx) EmployeeByUser(ctx context.Context, userID uuid.UUID) (leave.Employee, error) {
	e, err := t.q.GetEmployeeByUser(ctx, userID)
	return leaveEmployee(e), nr(err)
}

func (t *leaveTx) EmployeeByID(ctx context.Context, id uuid.UUID) (leave.Employee, error) {
	e, err := t.q.GetEmployeeByID(ctx, id)
	return leaveEmployee(e), nr(err)
}

func (t *leaveTx) EmployeeForUpdate(ctx context.Context, id uuid.UUID) (leave.Employee, error) {
	e, err := t.q.GetEmployeeForUpdate(ctx, id)
	return leaveEmployee(e), nr(err)
}

func (t *leaveTx) CompanyTimezone(ctx context.Context, companyID uuid.UUID) (string, error) {
	c, err := t.q.GetCompanyByID(ctx, companyID)
	return c.Timezone, nr(err)
}

func (t *leaveTx) WeeklyOff(ctx context.Context, shiftID uuid.UUID) ([]int16, error) {
	s, err := t.q.GetShift(ctx, shiftID)
	return s.WeeklyOff, nr(err)
}

// ---- Leave types ----------------------------------------------------------------

func (t *leaveTx) ListTypes(ctx context.Context) ([]leave.Type, error) {
	rows, err := t.q.ListLeaveTypes(ctx)
	var out []leave.Type
	for _, r := range rows {
		out = append(out, leaveType(r))
	}
	return out, err
}

func (t *leaveTx) GetType(ctx context.Context, id uuid.UUID) (leave.Type, error) {
	r, err := t.q.GetLeaveType(ctx, id)
	return leaveType(r), nr(err)
}

func (t *leaveTx) CreateType(ctx context.Context, companyID uuid.UUID, s leave.TypeSpec) (leave.Type, error) {
	r, err := t.q.CreateLeaveType(ctx, db.CreateLeaveTypeParams{CompanyID: companyID, Code: s.Code, Name: s.Name, Paid: s.Paid, Tracked: s.Tracked,
		Accrual: db.LeaveAccrual(s.Accrual), AnnualDays: s.AnnualDays, CarryForwardMax: s.CarryForwardMax, HalfDayAllowed: s.HalfDayAllowed,
		Gender: genderOf(s.Gender), MaxConsecutiveDays: s.MaxConsecutiveDays, CountWeeklyOffs: s.CountWeeklyOffs})
	return leaveType(r), nr(err)
}

func (t *leaveTx) UpdateType(ctx context.Context, id uuid.UUID, s leave.TypeSpec, active bool) (leave.Type, error) {
	r, err := t.q.UpdateLeaveType(ctx, db.UpdateLeaveTypeParams{ID: id, Name: s.Name, Paid: s.Paid, Tracked: s.Tracked, Accrual: db.LeaveAccrual(s.Accrual),
		AnnualDays: s.AnnualDays, CarryForwardMax: s.CarryForwardMax, HalfDayAllowed: s.HalfDayAllowed, Gender: genderOf(s.Gender),
		MaxConsecutiveDays: s.MaxConsecutiveDays, CountWeeklyOffs: s.CountWeeklyOffs, Active: active})
	return leaveType(r), nr(err)
}

// ---- Holidays ----------------------------------------------------------------------

func (t *leaveTx) ListHolidays(ctx context.Context, from, to time.Time) ([]leave.Holiday, error) {
	rows, err := t.q.ListHolidays(ctx, db.ListHolidaysParams{FromDate: from, ToDate: to})
	var out []leave.Holiday
	for _, r := range rows {
		out = append(out, leave.Holiday{ID: r.ID, Date: r.HolidayDate, Name: r.Name, Kind: string(r.Kind), LocationID: r.LocationID, LocationName: r.LocationName})
	}
	return out, err
}

func (t *leaveTx) PublicHolidayDates(ctx context.Context, from, to time.Time, locationID *uuid.UUID) ([]time.Time, error) {
	return t.q.ListPublicHolidayDates(ctx, db.ListPublicHolidayDatesParams{FromDate: from, ToDate: to, LocationID: locationID})
}

func holiday(h db.Holiday) leave.Holiday {
	return leave.Holiday{ID: h.ID, Date: h.HolidayDate, Name: h.Name, Kind: string(h.Kind), LocationID: h.LocationID}
}

func (t *leaveTx) CreateHoliday(ctx context.Context, companyID uuid.UUID, date time.Time, name, kind string, locationID *uuid.UUID) (leave.Holiday, error) {
	h, err := t.q.CreateHoliday(ctx, db.CreateHolidayParams{CompanyID: companyID, HolidayDate: date, Name: name, Kind: db.HolidayKind(kind), LocationID: locationID})
	return holiday(h), nr(err)
}

func (t *leaveTx) DeleteHoliday(ctx context.Context, id uuid.UUID) (leave.Holiday, error) {
	h, err := t.q.DeleteHoliday(ctx, id)
	return holiday(h), nr(err)
}

// ---- Ledger -----------------------------------------------------------------------

func (t *leaveTx) Balance(ctx context.Context, employeeID, typeID uuid.UUID, year int) (float64, error) {
	return t.q.LeaveBalance(ctx, db.LeaveBalanceParams{EmployeeID: employeeID, LeaveTypeID: typeID, Year: int32(year)})
}

func (t *leaveTx) Balances(ctx context.Context, employeeID uuid.UUID, year int) ([]leave.BalanceRow, error) {
	rows, err := t.q.LeaveBalances(ctx, db.LeaveBalancesParams{EmployeeID: employeeID, Year: int32(year)})
	var out []leave.BalanceRow
	for _, r := range rows {
		out = append(out, leave.BalanceRow{LeaveTypeID: r.LeaveTypeID, Code: r.Code, Name: r.Name, Paid: r.Paid, Tracked: r.Tracked,
			Balance: r.Balance, PendingDays: r.PendingDays, TakenDays: r.TakenDays})
	}
	return out, err
}

func (t *leaveTx) InsertLedger(ctx context.Context, e leave.LedgerEntry) error {
	return t.q.InsertLedger(ctx, db.InsertLedgerParams{CompanyID: e.CompanyID, EmployeeID: e.EmployeeID, LeaveTypeID: e.LeaveTypeID, Year: int32(e.Year),
		Txn: db.LeaveTxn(e.Txn), Period: int16(e.Period), Qty: e.Qty, ApplicationID: e.ApplicationID, Note: e.Note, CreatedBy: e.CreatedBy})
}

func (t *leaveTx) InsertLedgerOnce(ctx context.Context, e leave.LedgerEntry) (int, error) {
	n, err := t.q.InsertLedgerOnce(ctx, db.InsertLedgerOnceParams{CompanyID: e.CompanyID, EmployeeID: e.EmployeeID, LeaveTypeID: e.LeaveTypeID,
		Year: int32(e.Year), Txn: db.LeaveTxn(e.Txn), Period: int16(e.Period), Qty: e.Qty, Note: e.Note})
	return int(n), err
}

// ---- Applications ------------------------------------------------------------------

func (t *leaveTx) InsertApplication(ctx context.Context, a leave.NewApplication) (leave.Application, error) {
	r, err := t.q.InsertLeaveApp(ctx, db.InsertLeaveAppParams{CompanyID: a.CompanyID, EmployeeID: a.EmployeeID, LeaveTypeID: a.LeaveTypeID,
		FromDate: a.From, ToDate: a.To, HalfDay: db.LeaveHalf(a.Half), Days: a.Days, Reason: a.Reason})
	return application(r), nr(err)
}

func (t *leaveTx) InsertDay(ctx context.Context, companyID, applicationID, employeeID uuid.UUID, day time.Time, slot int) error {
	err := t.q.InsertLeaveDay(ctx, db.InsertLeaveDayParams{CompanyID: companyID, ApplicationID: applicationID, EmployeeID: employeeID, Day: day, Slot: int16(slot)})
	if err != nil {
		if c, ok := pg.UniqueViolation(err); ok && c == "leave_days_slot_uq" {
			return leave.ErrSlotTaken()
		}
	}
	return err
}

func (t *leaveTx) ApplicationForUpdate(ctx context.Context, id uuid.UUID) (leave.Application, error) {
	r, err := t.q.GetLeaveAppForUpdate(ctx, id)
	return application(r), nr(err)
}

func (t *leaveTx) Decide(ctx context.Context, id uuid.UUID, status string, decidedBy uuid.UUID, remarks string) (leave.Application, error) {
	r, err := t.q.DecideLeaveApp(ctx, db.DecideLeaveAppParams{ID: id, Status: db.LeaveStatus(status), DecidedBy: &decidedBy, Remarks: strPtr(remarks)})
	return application(r), nr(err)
}

func (t *leaveTx) Cancel(ctx context.Context, id uuid.UUID, decidedBy uuid.UUID, remarks string) (leave.Application, error) {
	r, err := t.q.CancelLeaveApp(ctx, db.CancelLeaveAppParams{ID: id, DecidedBy: &decidedBy, Remarks: strPtr(remarks)})
	return application(r), nr(err)
}

func (t *leaveTx) ListApplications(ctx context.Context, f leave.AppFilter) ([]leave.Application, error) {
	args := db.ListLeaveAppsParams{FromDate: f.From, ToDate: f.To, EmployeeID: f.EmployeeID, ScopeSupervisor: f.ScopeSupervisor}
	if f.Status != "" {
		st := db.LeaveStatus(f.Status)
		args.Status = &st
	}
	rows, err := t.q.ListLeaveApps(ctx, args)
	var out []leave.Application
	for _, r := range rows {
		a := application(db.LeaveApplication{ID: r.ID, EmployeeID: r.EmployeeID, LeaveTypeID: r.LeaveTypeID, FromDate: r.FromDate, ToDate: r.ToDate,
			HalfDay: r.HalfDay, Days: r.Days, Reason: r.Reason, Status: r.Status, DecidedAt: r.DecidedAt, Remarks: r.Remarks, CreatedAt: r.CreatedAt})
		a.EmpCode, a.EmployeeName, a.TypeName = r.EmpCode, r.EmployeeName, r.TypeName
		out = append(out, a)
	}
	if err != nil || len(out) == 0 {
		return out, err
	}
	return out, t.actors(ctx, out)
}

func (t *leaveTx) FullDays(ctx context.Context, applicationID uuid.UUID) ([]time.Time, error) {
	return t.q.ListFullLeaveDays(ctx, applicationID)
}

func (t *leaveTx) DeactivateDays(ctx context.Context, applicationID uuid.UUID) ([]time.Time, error) {
	return t.q.DeactivateLeaveDays(ctx, applicationID)
}

func (t *leaveTx) UpsertDaily(ctx context.Context, companyID, employeeID uuid.UUID, date time.Time) error {
	return t.q.UpsertLeaveDaily(ctx, db.UpsertLeaveDailyParams{CompanyID: companyID, EmployeeID: employeeID, BusinessDate: date})
}

func (t *leaveTx) DeleteDaily(ctx context.Context, employeeID uuid.UUID, date time.Time) error {
	return t.q.DeleteLeaveDaily(ctx, db.DeleteLeaveDailyParams{EmployeeID: employeeID, BusinessDate: date})
}

// ---- Accrual ---------------------------------------------------------------------------

func (t *leaveTx) AccrualCandidates(ctx context.Context) ([]leave.AccrualCandidate, error) {
	rows, err := t.q.ListAccrualCandidates(ctx)
	var out []leave.AccrualCandidate
	for _, r := range rows {
		out = append(out, leave.AccrualCandidate{EmployeeID: r.EmployeeID, CompanyID: r.CompanyID, DOJ: r.Doj, Timezone: r.Timezone,
			LeaveTypeID: r.LeaveTypeID, Accrual: string(r.Accrual), AnnualDays: r.AnnualDays, CarryForwardMax: r.CarryForwardMax})
	}
	return out, err
}

// ---- Notifications and audit ---------------------------------------------------------------

func (t *leaveTx) Recipients(ctx context.Context, e leave.Employee, toEmployee, toSupervisor, toAdmins bool) []string {
	return recipients(ctx, t.q, e.ID, e.CompanyID, e.Email, toEmployee, toSupervisor, toAdmins)
}

func (t *leaveTx) Publish(ctx context.Context, companyID uuid.UUID, subject string, payload any) error {
	return publish(ctx, t.q, companyID, subject, payload)
}

func (t *leaveTx) Audit(ctx context.Context, e domain.AuditEntry) error {
	return auditWith(ctx, t.q, e)
}

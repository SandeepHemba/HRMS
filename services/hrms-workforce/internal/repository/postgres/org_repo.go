package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/SandeepHemba/HRMS/services/hrms-workforce/internal/domain/org"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/timeutil"
)

// OrgUnitOfWork implements org.UnitOfWork.
type OrgUnitOfWork struct{ Store *Store }

var _ org.UnitOfWork = (*OrgUnitOfWork)(nil)

// Do runs fn in a tenant-scoped transaction.
func (u *OrgUnitOfWork) Do(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx org.Tx) error) error {
	return u.Store.run(ctx, a, what, func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		return fn(ctx, &orgTx{q: q})
	})
}

type orgTx struct{ q *db.Queries }

func (t *orgTx) Audit(ctx context.Context, e domain.AuditEntry) error { return auditWith(ctx, t.q, e) }

// ---- Departments -----------------------------------------------------------

func deptOf(d db.Department) org.Department {
	return org.Department{ID: d.ID, Code: d.Code, Name: d.Name, ParentID: d.ParentID, Active: d.Active}
}

func (t *orgTx) ListDepartments(ctx context.Context) ([]org.Department, error) {
	rows, err := t.q.ListDepartments(ctx)
	var out []org.Department
	for _, r := range rows {
		out = append(out, deptOf(r))
	}
	return out, err
}

func (t *orgTx) GetDepartment(ctx context.Context, id uuid.UUID) (org.Department, error) {
	d, err := t.q.GetDepartment(ctx, id)
	return deptOf(d), err
}

func (t *orgTx) CreateDepartment(ctx context.Context, cid uuid.UUID, code, name string, parent *uuid.UUID) (org.Department, error) {
	d, err := t.q.CreateDepartment(ctx, db.CreateDepartmentParams{CompanyID: cid, Code: code, Name: name, ParentID: parent})
	return deptOf(d), err
}

func (t *orgTx) UpdateDepartment(ctx context.Context, id uuid.UUID, name string, parent *uuid.UUID, active bool) (org.Department, error) {
	d, err := t.q.UpdateDepartment(ctx, db.UpdateDepartmentParams{ID: id, Name: name, ParentID: parent, Active: active})
	return deptOf(d), err
}

// ---- Designations ----------------------------------------------------------

func desigOf(d db.Designation) org.Designation {
	return org.Designation{ID: d.ID, Code: d.Code, Name: d.Name, IDPrefix: d.IDPrefix, Active: d.Active}
}

func (t *orgTx) ListDesignations(ctx context.Context) ([]org.Designation, error) {
	rows, err := t.q.ListDesignations(ctx)
	var out []org.Designation
	for _, r := range rows {
		out = append(out, desigOf(r))
	}
	return out, err
}

func (t *orgTx) GetDesignation(ctx context.Context, id uuid.UUID) (org.Designation, error) {
	d, err := t.q.GetDesignation(ctx, id)
	return desigOf(d), err
}

func (t *orgTx) CreateDesignation(ctx context.Context, cid uuid.UUID, code, name, prefix string) (org.Designation, error) {
	d, err := t.q.CreateDesignation(ctx, db.CreateDesignationParams{CompanyID: cid, Code: code, Name: name, IDPrefix: prefix})
	return desigOf(d), err
}

func (t *orgTx) UpdateDesignation(ctx context.Context, id uuid.UUID, name, prefix string, active bool) (org.Designation, error) {
	d, err := t.q.UpdateDesignation(ctx, db.UpdateDesignationParams{ID: id, Name: name, IDPrefix: prefix, Active: active})
	return desigOf(d), err
}

// ---- Locations -------------------------------------------------------------

func locOf(l db.Location) org.Location {
	return org.Location{ID: l.ID, Code: l.Code, Name: l.Name, Address: l.Address, CaptureGPS: l.CaptureGps, Active: l.Active}
}

func (t *orgTx) ListLocations(ctx context.Context) ([]org.Location, error) {
	rows, err := t.q.ListLocations(ctx)
	var out []org.Location
	for _, r := range rows {
		out = append(out, locOf(r))
	}
	return out, err
}

func (t *orgTx) GetLocation(ctx context.Context, id uuid.UUID) (org.Location, error) {
	l, err := t.q.GetLocation(ctx, id)
	return locOf(l), err
}

func (t *orgTx) CreateLocation(ctx context.Context, cid uuid.UUID, code, name, address string, gps bool) (org.Location, error) {
	l, err := t.q.CreateLocation(ctx, db.CreateLocationParams{CompanyID: cid, Code: code, Name: name, Address: address, CaptureGps: gps})
	return locOf(l), err
}

func (t *orgTx) UpdateLocation(ctx context.Context, id uuid.UUID, name, address string, gps, active bool) (org.Location, error) {
	l, err := t.q.UpdateLocation(ctx, db.UpdateLocationParams{ID: id, Name: name, Address: address, CaptureGps: gps, Active: active})
	return locOf(l), err
}

// ---- Shifts ----------------------------------------------------------------

func fmtClock(t pgtype.Time) string {
	m := timeutil.ClockMinutes(t)
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}

// parseClock converts a validated "HH:MM" string.
func parseClock(s string) pgtype.Time {
	var h, m int
	fmt.Sscanf(s, "%d:%d", &h, &m)
	return pgtype.Time{Microseconds: int64(h*60+m) * int64(time.Minute/time.Microsecond), Valid: true}
}

func shiftOf(s db.Shift) org.Shift {
	off := make([]int, len(s.WeeklyOff))
	for i, d := range s.WeeklyOff {
		off[i] = int(d)
	}
	return org.Shift{ID: s.ID, Code: s.Code, Name: s.Name, StartTime: fmtClock(s.StartTime), EndTime: fmtClock(s.EndTime),
		IsOvernight: s.IsOvernight != nil && *s.IsOvernight, GraceInMin: int(s.GraceInMin), HalfDayMin: int(s.HalfDayMin),
		FullDayMin: int(s.FullDayMin), WeeklyOff: off, Active: s.Active}
}

func weeklyOff(off []int) []int16 {
	out := make([]int16, len(off))
	for i, d := range off {
		out[i] = int16(d)
	}
	return out
}

func (t *orgTx) ListShifts(ctx context.Context) ([]org.Shift, error) {
	rows, err := t.q.ListShifts(ctx)
	var out []org.Shift
	for _, r := range rows {
		out = append(out, shiftOf(r))
	}
	return out, err
}

func (t *orgTx) GetShift(ctx context.Context, id uuid.UUID) (org.Shift, error) {
	s, err := t.q.GetShift(ctx, id)
	return shiftOf(s), err
}

func (t *orgTx) CreateShift(ctx context.Context, cid uuid.UUID, code, name string, sp org.ShiftSpec) (org.Shift, error) {
	r, err := t.q.CreateShift(ctx, db.CreateShiftParams{CompanyID: cid, Code: code, Name: name, StartTime: parseClock(sp.Start), EndTime: parseClock(sp.End),
		GraceInMin: sp.Grace, HalfDayMin: sp.Half, FullDayMin: sp.Full, WeeklyOff: weeklyOff(sp.WeeklyOff)})
	return shiftOf(r), err
}

func (t *orgTx) UpdateShift(ctx context.Context, id uuid.UUID, name string, sp org.ShiftSpec, active bool) (org.Shift, error) {
	r, err := t.q.UpdateShift(ctx, db.UpdateShiftParams{ID: id, Name: name, StartTime: parseClock(sp.Start), EndTime: parseClock(sp.End),
		GraceInMin: sp.Grace, HalfDayMin: sp.Half, FullDayMin: sp.Full, WeeklyOff: weeklyOff(sp.WeeklyOff), Active: active})
	return shiftOf(r), err
}

// ---- Projects --------------------------------------------------------------

func projectOf(p db.Project, location *string, employees int64) org.Project {
	return org.Project{ID: p.ID, Code: p.Code, Name: p.Name, ClientName: p.ClientName, LocationID: p.LocationID, Location: location,
		StartDate: dateStr(p.StartDate), EndDate: dateStr(p.EndDate), Status: p.Status, EmployeeCount: employees}
}

func dateStr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(time.DateOnly)
	return &s
}

func (t *orgTx) ListProjects(ctx context.Context) ([]org.Project, error) {
	rows, err := t.q.ListProjects(ctx)
	var out []org.Project
	for _, r := range rows {
		out = append(out, projectOf(db.Project{ID: r.ID, CompanyID: r.CompanyID, Code: r.Code, Name: r.Name, ClientName: r.ClientName, LocationID: r.LocationID,
			StartDate: r.StartDate, EndDate: r.EndDate, Status: r.Status}, r.LocationName, r.EmployeeCount))
	}
	return out, err
}

func (t *orgTx) GetProject(ctx context.Context, id uuid.UUID) (org.Project, error) {
	p, err := t.q.GetProject(ctx, id)
	return projectOf(p, nil, 0), err
}

func (t *orgTx) CreateProject(ctx context.Context, cid uuid.UUID, code string, sp org.ProjectSpec) (org.Project, error) {
	p, err := t.q.CreateProject(ctx, db.CreateProjectParams{CompanyID: cid, Code: code, Name: sp.Name, ClientName: sp.ClientName, LocationID: sp.LocationID,
		StartDate: sp.Start, EndDate: sp.End, Status: sp.Status})
	return projectOf(p, nil, 0), err
}

func (t *orgTx) UpdateProject(ctx context.Context, id uuid.UUID, sp org.ProjectSpec) (org.Project, error) {
	p, err := t.q.UpdateProject(ctx, db.UpdateProjectParams{ID: id, Name: sp.Name, ClientName: sp.ClientName, LocationID: sp.LocationID,
		StartDate: sp.Start, EndDate: sp.End, Status: sp.Status})
	return projectOf(p, nil, 0), err
}

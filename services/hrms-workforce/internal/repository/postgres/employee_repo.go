package postgres

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-workforce/internal/domain/employee"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/domain"
)

// EmployeeUnitOfWork implements employee.UnitOfWork.
type EmployeeUnitOfWork struct{ Store *Store }

var _ employee.UnitOfWork = (*EmployeeUnitOfWork)(nil)

// Do runs fn in a tenant-scoped transaction.
func (u *EmployeeUnitOfWork) Do(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx employee.Tx) error) error {
	return u.Store.run(ctx, a, what, func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
		return fn(ctx, &employeeTx{tx: tx, q: q})
	})
}

type employeeTx struct {
	tx pgx.Tx
	q  *db.Queries
}

func (t *employeeTx) Audit(ctx context.Context, e domain.AuditEntry) error {
	return auditWith(ctx, t.q, e)
}

// ---- View mapping ------------------------------------------------------------

const dateLayout = "2006-01-02"

func dstr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(dateLayout)
	return &s
}

func nonEmpty(s *string) *string {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil
	}
	return s
}

func genderStr(g *db.Gender) *string {
	if g == nil {
		return nil
	}
	s := string(*g)
	return &s
}

// row is the common shape of GetEmployeeRowRow / ListEmployeeRowsRow.
type row struct {
	e                                        db.Employee
	role                                     db.UserRole
	account                                  db.UserStatus
	dept, desg, loc, shift, supCode, supName *string
	projCode, projName                       *string
}

func (r row) view() employee.View {
	e := r.e
	return employee.View{ID: e.ID, UserID: e.UserID, EmpCode: e.EmpCode, FirstName: e.FirstName, LastName: e.LastName,
		Gender: genderStr(e.Gender), DOB: dstr(e.Dob), Email: e.Email, Mobile: e.Mobile, Role: string(r.role),
		DepartmentID: e.DepartmentID, Department: r.dept, DesignationID: e.DesignationID, Designation: r.desg,
		LocationID: e.LocationID, Location: r.loc, ProjectID: e.ProjectID, ProjectCode: r.projCode, Project: r.projName, ShiftID: e.ShiftID, Shift: r.shift, SupervisorID: e.SupervisorID,
		SupervisorCode: r.supCode, SupervisorName: nonEmpty(r.supName), DOJ: e.Doj.Format(dateLayout), Status: string(e.Status),
		ExitDate: dstr(e.ExitDate), ExitReason: e.ExitReason, AccountStatus: string(r.account), CreatedAt: e.CreatedAt}
}

func fromGet(g db.GetEmployeeRowRow) row {
	return row{e: db.Employee{ID: g.ID, CompanyID: g.CompanyID, UserID: g.UserID, EmpCode: g.EmpCode, FirstName: g.FirstName, LastName: g.LastName,
		Gender: g.Gender, Dob: g.Dob, Email: g.Email, Mobile: g.Mobile, DepartmentID: g.DepartmentID, DesignationID: g.DesignationID,
		LocationID: g.LocationID, ProjectID: g.ProjectID, ShiftID: g.ShiftID, SupervisorID: g.SupervisorID, Doj: g.Doj, Status: g.Status, ExitDate: g.ExitDate,
		ExitReason: g.ExitReason, CreatedBy: g.CreatedBy, CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt},
		role: g.UserRole, account: g.UserStatus, dept: g.DepartmentName, desg: g.DesignationName, loc: g.LocationName,
		shift: g.ShiftName, supCode: g.SupervisorCode, supName: &g.SupervisorName, projCode: g.ProjectCode, projName: g.ProjectName}
}

func fromList(g db.ListEmployeeRowsRow) row {
	return row{e: db.Employee{ID: g.ID, CompanyID: g.CompanyID, UserID: g.UserID, EmpCode: g.EmpCode, FirstName: g.FirstName, LastName: g.LastName,
		Gender: g.Gender, Dob: g.Dob, Email: g.Email, Mobile: g.Mobile, DepartmentID: g.DepartmentID, DesignationID: g.DesignationID,
		LocationID: g.LocationID, ProjectID: g.ProjectID, ShiftID: g.ShiftID, SupervisorID: g.SupervisorID, Doj: g.Doj, Status: g.Status, ExitDate: g.ExitDate,
		ExitReason: g.ExitReason, CreatedBy: g.CreatedBy, CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt},
		role: g.UserRole, account: g.UserStatus, dept: g.DepartmentName, desg: g.DesignationName, loc: g.LocationName,
		shift: g.ShiftName, supCode: g.SupervisorCode, supName: &g.SupervisorName, projCode: g.ProjectCode, projName: g.ProjectName}
}

func genderOf(g *string) *db.Gender {
	if g == nil {
		return nil
	}
	v := db.Gender(*g)
	return &v
}

// ---- Reference masters -------------------------------------------------------

func (t *employeeTx) Designation(ctx context.Context, id uuid.UUID) (employee.Master, error) {
	d, err := t.q.GetDesignation(ctx, id)
	return employee.Master{Code: d.Code, IDPrefix: d.IDPrefix, Active: d.Active}, err
}

func (t *employeeTx) Department(ctx context.Context, id uuid.UUID) (employee.Master, error) {
	d, err := t.q.GetDepartment(ctx, id)
	return employee.Master{Code: d.Code, Active: d.Active}, err
}

func (t *employeeTx) Location(ctx context.Context, id uuid.UUID) (employee.Master, error) {
	l, err := t.q.GetLocation(ctx, id)
	return employee.Master{Code: l.Code, Active: l.Active}, err
}

func (t *employeeTx) Project(ctx context.Context, id uuid.UUID) (employee.ProjectRef, error) {
	p, err := t.q.GetProject(ctx, id)
	return employee.ProjectRef{Code: p.Code, Status: p.Status}, err
}

func (t *employeeTx) Shift(ctx context.Context, id uuid.UUID) (employee.Master, error) {
	s, err := t.q.GetShift(ctx, id)
	return employee.Master{Code: s.Code, Active: s.Active}, err
}

func (t *employeeTx) Company(ctx context.Context, id uuid.UUID) (employee.Company, error) {
	c, err := t.q.GetCompanyByID(ctx, id)
	return employee.Company{Code: c.Code, IDTemplate: c.EmployeeIDTemplate, ResetYearly: c.EmployeeIDResetYearly}, err
}

func (t *employeeTx) SupervisorOf(ctx context.Context, id uuid.UUID) (*uuid.UUID, error) {
	e, err := t.q.GetEmployeeByID(ctx, id)
	return e.SupervisorID, err
}

func (t *employeeTx) NextSeq(ctx context.Context, cid uuid.UUID, scopeKey string, year int32) (int64, error) {
	return t.q.NextEmployeeSeq(ctx, db.NextEmployeeSeqParams{CompanyID: cid, ScopeKey: scopeKey, Year: year})
}

// ---- Reads -------------------------------------------------------------------

func (t *employeeTx) View(ctx context.Context, id uuid.UUID) (employee.View, error) {
	g, err := t.q.GetEmployeeRow(ctx, id)
	if err != nil {
		return employee.View{}, err
	}
	return fromGet(g).view(), nil
}

func (t *employeeTx) Lock(ctx context.Context, id uuid.UUID) (employee.Record, error) {
	e, err := t.q.GetEmployeeForUpdate(ctx, id)
	return employee.Record{ID: e.ID, UserID: e.UserID, CompanyID: e.CompanyID, Status: string(e.Status), Doj: e.Doj}, err
}

func (t *employeeTx) IDByUser(ctx context.Context, userID uuid.UUID) (uuid.UUID, error) {
	e, err := t.q.GetEmployeeByUser(ctx, userID)
	return e.ID, err
}

func (t *employeeTx) List(ctx context.Context, q employee.ListQuery) ([]employee.View, int64, error) {
	args := db.ListEmployeeRowsParams{DepartmentID: q.DepartmentID, ProjectID: q.ProjectID, SupervisorID: q.SupervisorID, ScopeSupervisor: q.ScopeSupervisor,
		PageSize: int32(q.Size), PageOffset: int32(q.Offset), Q: q.Q}
	if q.Status != nil {
		st := db.EmployeeStatus(*q.Status)
		args.Status = &st
	}
	rows, err := t.q.ListEmployeeRows(ctx, args)
	var total int64
	out := make([]employee.View, 0, len(rows))
	for _, r := range rows {
		total = r.Total
		out = append(out, fromList(r).view())
	}
	return out, total, err
}

func (t *employeeTx) HasDirectReports(ctx context.Context, id uuid.UUID, activeOnly bool) (bool, error) {
	args := db.ListEmployeeRowsParams{SupervisorID: &id, PageSize: 1}
	if activeOnly {
		act := db.EmployeeStatusACTIVE
		args.Status = &act
	}
	rows, err := t.q.ListEmployeeRows(ctx, args)
	return len(rows) > 0, err
}

// ---- Writes ------------------------------------------------------------------

func (t *employeeTx) Create(ctx context.Context, n employee.NewEmployee) (employee.View, error) {
	cid := n.CompanyID
	role := db.UserRoleEMPLOYEE
	if n.Role == employee.RoleSupervisor {
		role = db.UserRoleSUPERVISOR
	}
	code := n.Code
	u, err := t.q.CreateUser(ctx, db.CreateUserParams{CompanyID: &cid, Role: role, Status: db.UserStatusACTIVE, FullName: n.FullName,
		Email: n.Email, Mobile: n.Mobile, EmployeeCode: &code, PasswordHash: n.PasswordHash, MustChangePassword: true})
	if err != nil {
		return employee.View{}, err
	}
	actor := n.CreatedBy
	e, err := t.q.CreateEmployee(ctx, db.CreateEmployeeParams{CompanyID: cid, UserID: u.ID, EmpCode: code, FirstName: n.FirstName,
		LastName: n.LastName, Gender: genderOf(n.Gender), Dob: n.DOB, Email: n.Email, Mobile: n.Mobile, DepartmentID: n.DepartmentID,
		DesignationID: n.DesignationID, LocationID: n.LocationID, ProjectID: n.ProjectID, ShiftID: n.ShiftID, SupervisorID: n.SupervisorID,
		Doj: n.Doj, CreatedBy: &actor})
	if err != nil {
		return employee.View{}, err
	}
	return t.View(ctx, e.ID)
}

func (t *employeeTx) Update(ctx context.Context, id uuid.UUID, f employee.Fields) error {
	_, err := t.q.UpdateEmployee(ctx, db.UpdateEmployeeParams{ID: id, FirstName: f.FirstName, LastName: f.LastName,
		Gender: genderOf(f.Gender), Dob: f.DOB, Email: f.Email, Mobile: f.Mobile, DepartmentID: f.DepartmentID,
		DesignationID: f.DesignationID, LocationID: f.LocationID, ProjectID: f.ProjectID, ShiftID: f.ShiftID, SupervisorID: f.SupervisorID})
	return err
}

func (t *employeeTx) UpdateUserProfile(ctx context.Context, userID uuid.UUID, fullName string, email, mobile *string) error {
	return t.q.UpdateUserProfile(ctx, db.UpdateUserProfileParams{ID: userID, FullName: fullName, Email: email, Mobile: mobile})
}

func (t *employeeTx) SetUserRole(ctx context.Context, userID uuid.UUID, role string) error {
	return t.q.SetUserRole(ctx, db.SetUserRoleParams{ID: userID, Role: db.UserRole(role)})
}

func (t *employeeTx) SetExit(ctx context.Context, id uuid.UUID, status string, exit *time.Time, reason *string) error {
	_, err := t.q.SetEmployeeExit(ctx, db.SetEmployeeExitParams{ID: id, Status: db.EmployeeStatus(status), ExitDate: exit, ExitReason: reason})
	return err
}

func (t *employeeTx) SetUserStatus(ctx context.Context, userID uuid.UUID, status string) error {
	return t.q.SetUserStatus(ctx, db.SetUserStatusParams{ID: userID, Status: db.UserStatus(status)})
}

func (t *employeeTx) SetPassword(ctx context.Context, userID uuid.UUID, hash string) error {
	return t.q.SetPassword(ctx, db.SetPasswordParams{ID: userID, PasswordHash: hash, MustChange: true})
}

func (t *employeeTx) RevokeSessions(ctx context.Context, userID uuid.UUID, reason string) ([]string, error) {
	ids, err := t.q.RevokeUserSessions(ctx, db.RevokeUserSessionsParams{UserID: userID, RevokedReason: &reason})
	if err != nil {
		return nil, err
	}
	sids := make([]string, len(ids))
	for i, id := range ids {
		sids[i] = id.String()
	}
	return sids, nil
}

// ---- Bulk import -------------------------------------------------------------

func (t *employeeTx) BulkRefs(ctx context.Context) (*employee.BulkRefs, error) {
	r := employee.NewBulkRefs()
	ds, err := t.q.ListDesignations(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range ds {
		if d.Active {
			r.Desg[strings.ToUpper(d.Code)] = d.ID
		}
	}
	deps, err := t.q.ListDepartments(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range deps {
		if d.Active {
			r.Dept[strings.ToUpper(d.Code)] = d.ID
		}
	}
	ls, err := t.q.ListLocations(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range ls {
		if d.Active {
			r.Loc[strings.ToUpper(d.Code)] = d.ID
		}
	}
	ps, err := t.q.ListProjects(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range ps {
		if d.Status != "COMPLETED" {
			r.Proj[strings.ToUpper(d.Code)] = d.ID
		}
	}
	ss, err := t.q.ListShifts(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range ss {
		if d.Active {
			r.Shift[strings.ToUpper(d.Code)] = d.ID
		}
	}
	rows, err := t.tx.Query(ctx, `SELECT e.emp_code, e.id FROM employees e JOIN users u ON u.id=e.user_id WHERE e.status='ACTIVE' AND u.role='SUPERVISOR'`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var c string
		var id uuid.UUID
		if err := rows.Scan(&c, &id); err != nil {
			rows.Close()
			return nil, err
		}
		r.Sup[strings.ToUpper(c)] = id
	}
	rows.Close()
	rows, err = t.tx.Query(ctx, `SELECT lower(COALESCE(email::text,'')), COALESCE(mobile,'') FROM employees`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e, m string
		if err := rows.Scan(&e, &m); err != nil {
			return nil, err
		}
		if e != "" {
			r.Emails[e] = true
		}
		if m != "" {
			r.Mobiles[m] = true
		}
	}
	return r, rows.Err()
}

func (t *employeeTx) HasServiceRecords(ctx context.Context, id uuid.UUID) (yes bool, err error) {
	err = t.tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM att_daily WHERE employee_id=$1)
		OR EXISTS (SELECT 1 FROM att_sessions WHERE employee_id=$1)
		OR EXISTS (SELECT 1 FROM att_regularizations WHERE employee_id=$1)
		OR EXISTS (SELECT 1 FROM leave_applications WHERE employee_id=$1)
		OR EXISTS (SELECT 1 FROM employee_salary_structures WHERE employee_id=$1)
		OR EXISTS (SELECT 1 FROM payroll_items WHERE employee_id=$1)
		OR EXISTS (SELECT 1 FROM employee_loans WHERE employee_id=$1)
		OR EXISTS (SELECT 1 FROM program_advances WHERE employee_id=$1)`, id).Scan(&yes)
	return
}

func (t *employeeTx) SetJoiningDate(ctx context.Context, id uuid.UUID, doj time.Time) error {
	_, err := t.tx.Exec(ctx, `UPDATE employees SET doj=$2 WHERE id=$1`, id, doj)
	return err
}

// ---- transfer and promotion history ---------------------------------------------

func (t *employeeTx) SetPlacement(ctx context.Context, id uuid.UUID, p employee.Placement) error {
	return t.q.UpdateEmployeePlacement(ctx, db.UpdateEmployeePlacementParams{ID: id, DepartmentID: p.DepartmentID, DesignationID: p.DesignationID,
		LocationID: p.LocationID, ProjectID: p.ProjectID, SupervisorID: p.SupervisorID})
}

func (t *employeeTx) InsertMovement(ctx context.Context, m employee.NewMovement) error {
	by := m.ApprovedBy
	desOld, desNew := m.Old.DesignationID, m.New.DesignationID
	_, err := t.q.InsertEmployeeMovement(ctx, db.InsertEmployeeMovementParams{CompanyID: m.CompanyID, EmployeeID: m.EmployeeID, Type: m.Type, EffectiveDate: m.EffectiveDate,
		OldDepartmentID: m.Old.DepartmentID, NewDepartmentID: m.New.DepartmentID, OldDesignationID: &desOld, NewDesignationID: &desNew,
		OldLocationID: m.Old.LocationID, NewLocationID: m.New.LocationID, OldProjectID: m.Old.ProjectID, NewProjectID: m.New.ProjectID,
		OldSupervisorID: m.Old.SupervisorID, NewSupervisorID: m.New.SupervisorID, Remarks: m.Remarks, Source: m.Source, ApprovedBy: &by})
	return err
}

func (t *employeeTx) Movements(ctx context.Context, employeeID uuid.UUID) ([]employee.Movement, error) {
	rows, err := t.q.ListEmployeeMovements(ctx, employeeID)
	if err != nil {
		return nil, err
	}
	str := func(s *string) *string {
		if s == nil || *s == "" {
			return nil
		}
		return s
	}
	change := func(oldID, newID *uuid.UUID, from, to *string) *employee.Change {
		if (oldID == nil && newID == nil) || (oldID != nil && newID != nil && *oldID == *newID) {
			return nil
		}
		return &employee.Change{From: str(from), To: str(to)}
	}
	out := make([]employee.Movement, 0, len(rows))
	for _, r := range rows {
		m := employee.Movement{ID: r.ID, Type: r.Type, EffectiveDate: r.EffectiveDate.Format(dateLayout), Remarks: r.Remarks, Source: r.Source, ApprovedBy: r.ApprovedByName, CreatedAt: r.CreatedAt}
		m.Department = change(r.OldDepartmentID, r.NewDepartmentID, r.OldDepartment, r.NewDepartment)
		m.Designation = change(r.OldDesignationID, r.NewDesignationID, r.OldDesignation, r.NewDesignation)
		m.Location = change(r.OldLocationID, r.NewLocationID, r.OldLocation, r.NewLocation)
		m.Project = change(r.OldProjectID, r.NewProjectID, r.OldProject, r.NewProject)
		osup, nsup := r.OldSupervisor, r.NewSupervisor
		m.Supervisor = change(r.OldSupervisorID, r.NewSupervisorID, &osup, &nsup)
		out = append(out, m)
	}
	return out, nil
}

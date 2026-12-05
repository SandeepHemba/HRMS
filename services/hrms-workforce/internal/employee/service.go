// Package employee implements the employee master: creation (with login account and
// generated employee ID), updates, lifecycle changes and scoped reads.
package employee

import (
	"context"
	"crypto/rand"
	"github.com/SandeepHemba/HRMS/shared/identity"
	"github.com/SandeepHemba/HRMS/shared/platform/crypto"
	"math/big"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/audit"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
	"github.com/SandeepHemba/HRMS/shared/platform/postgres"
	"github.com/SandeepHemba/HRMS/shared/platform/redis"
)

type Service struct {
	DB    *postgres.DB
	Redis *redis.Client
}

const dateLayout = "2006-01-02"

// Input is the create/update payload. Dates are YYYY-MM-DD.
type Input struct {
	FirstName     string     `json:"first_name" binding:"required,max=80"`
	LastName      string     `json:"last_name" binding:"max=80"`
	Gender        string     `json:"gender" binding:"omitempty,oneof=MALE FEMALE OTHER"`
	DOB           string     `json:"dob"`
	Email         string     `json:"email" binding:"max=254"`
	Mobile        string     `json:"mobile" binding:"max=20"`
	DepartmentID  *uuid.UUID `json:"department_id"`
	DesignationID uuid.UUID  `json:"designation_id" binding:"required"`
	LocationID    *uuid.UUID `json:"location_id"`
	ShiftID       *uuid.UUID `json:"shift_id"`
	SupervisorID  *uuid.UUID `json:"supervisor_id"`
	DOJ           string     `json:"doj"` // required on create
	Role          string     `json:"role" binding:"omitempty,oneof=EMPLOYEE SUPERVISOR"`
}

type View struct {
	ID             uuid.UUID  `json:"id"`
	UserID         uuid.UUID  `json:"user_id"`
	EmpCode        string     `json:"emp_code"`
	FirstName      string     `json:"first_name"`
	LastName       string     `json:"last_name"`
	Gender         *string    `json:"gender,omitempty"`
	DOB            *string    `json:"dob,omitempty"`
	Email          *string    `json:"email,omitempty"`
	Mobile         *string    `json:"mobile,omitempty"`
	Role           string     `json:"role"`
	DepartmentID   *uuid.UUID `json:"department_id,omitempty"`
	Department     *string    `json:"department,omitempty"`
	DesignationID  uuid.UUID  `json:"designation_id"`
	Designation    *string    `json:"designation,omitempty"`
	LocationID     *uuid.UUID `json:"location_id,omitempty"`
	Location       *string    `json:"location,omitempty"`
	ShiftID        *uuid.UUID `json:"shift_id,omitempty"`
	Shift          *string    `json:"shift,omitempty"`
	SupervisorID   *uuid.UUID `json:"supervisor_id,omitempty"`
	SupervisorCode *string    `json:"supervisor_code,omitempty"`
	SupervisorName *string    `json:"supervisor_name,omitempty"`
	DOJ            string     `json:"doj"`
	Status         string     `json:"status"`
	ExitDate       *string    `json:"exit_date,omitempty"`
	ExitReason     *string    `json:"exit_reason,omitempty"`
	AccountStatus  string     `json:"account_status"`
	CreatedAt      time.Time  `json:"created_at"`
}

// Created is returned once from creation / password reset: the temporary password
// is never stored in clear and cannot be retrieved again.
type Created struct {
	View
	TemporaryPassword string `json:"temporary_password"`
}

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
}

func (r row) view() View {
	e := r.e
	v := View{ID: e.ID, UserID: e.UserID, EmpCode: e.EmpCode, FirstName: e.FirstName, LastName: e.LastName,
		Gender: genderStr(e.Gender), DOB: dstr(e.Dob), Email: e.Email, Mobile: e.Mobile, Role: string(r.role),
		DepartmentID: e.DepartmentID, Department: r.dept, DesignationID: e.DesignationID, Designation: r.desg,
		LocationID: e.LocationID, Location: r.loc, ShiftID: e.ShiftID, Shift: r.shift, SupervisorID: e.SupervisorID,
		SupervisorCode: r.supCode, SupervisorName: nonEmpty(r.supName), DOJ: e.Doj.Format(dateLayout), Status: string(e.Status),
		ExitDate: dstr(e.ExitDate), ExitReason: e.ExitReason, AccountStatus: string(r.account), CreatedAt: e.CreatedAt}
	return v
}

func fromGet(g db.GetEmployeeRowRow) row {
	return row{e: db.Employee{ID: g.ID, CompanyID: g.CompanyID, UserID: g.UserID, EmpCode: g.EmpCode, FirstName: g.FirstName, LastName: g.LastName,
		Gender: g.Gender, Dob: g.Dob, Email: g.Email, Mobile: g.Mobile, DepartmentID: g.DepartmentID, DesignationID: g.DesignationID,
		LocationID: g.LocationID, ShiftID: g.ShiftID, SupervisorID: g.SupervisorID, Doj: g.Doj, Status: g.Status, ExitDate: g.ExitDate,
		ExitReason: g.ExitReason, CreatedBy: g.CreatedBy, CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt},
		role: g.UserRole, account: g.UserStatus, dept: g.DepartmentName, desg: g.DesignationName, loc: g.LocationName,
		shift: g.ShiftName, supCode: g.SupervisorCode, supName: &g.SupervisorName}
}

func fromList(g db.ListEmployeeRowsRow) row {
	return row{e: db.Employee{ID: g.ID, CompanyID: g.CompanyID, UserID: g.UserID, EmpCode: g.EmpCode, FirstName: g.FirstName, LastName: g.LastName,
		Gender: g.Gender, Dob: g.Dob, Email: g.Email, Mobile: g.Mobile, DepartmentID: g.DepartmentID, DesignationID: g.DesignationID,
		LocationID: g.LocationID, ShiftID: g.ShiftID, SupervisorID: g.SupervisorID, Doj: g.Doj, Status: g.Status, ExitDate: g.ExitDate,
		ExitReason: g.ExitReason, CreatedBy: g.CreatedBy, CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt},
		role: g.UserRole, account: g.UserStatus, dept: g.DepartmentName, desg: g.DesignationName, loc: g.LocationName,
		shift: g.ShiftName, supCode: g.SupervisorCode, supName: &g.SupervisorName}
}

// ---------------------------------------------------------------------------
// Validation
// ---------------------------------------------------------------------------

type parsed struct {
	in     Input
	gender *db.Gender
	dob    *time.Time
	doj    time.Time
	email  *string
	mobile *string
	role   db.UserRole
}

func parseDate(s string) (time.Time, bool) {
	t, err := time.Parse(dateLayout, strings.TrimSpace(s))
	return t, err == nil
}

func (in Input) parse(requireDOJ bool, current *db.Employee) (*parsed, error) {
	v := map[string]string{}
	p := &parsed{in: in, role: db.UserRoleEMPLOYEE}
	in.FirstName = strings.TrimSpace(in.FirstName)
	if in.FirstName == "" {
		v["first_name"] = "required"
	}
	p.in.FirstName, p.in.LastName = in.FirstName, strings.TrimSpace(in.LastName)
	if in.Gender != "" {
		g := db.Gender(in.Gender)
		p.gender = &g
	}
	if in.DOB != "" {
		d, ok := parseDate(in.DOB)
		switch {
		case !ok:
			v["dob"] = "use YYYY-MM-DD"
		case d.After(time.Now().AddDate(-14, 0, 0)):
			v["dob"] = "employee must be at least 14 years old"
		case d.Year() < 1900:
			v["dob"] = "implausible date"
		default:
			p.dob = &d
		}
	}
	switch {
	case in.DOJ == "" && requireDOJ:
		v["doj"] = "required"
	case in.DOJ == "" && current != nil:
		p.doj = current.Doj
	default:
		d, ok := parseDate(in.DOJ)
		switch {
		case !ok:
			v["doj"] = "use YYYY-MM-DD"
		case d.Year() < 1950 || d.After(time.Now().AddDate(0, 0, 90)):
			v["doj"] = "must be between 1950 and 90 days from today"
		default:
			p.doj = d
		}
	}
	if in.Email != "" {
		e, ok := identity.NormalizeEmail(in.Email)
		if !ok {
			v["email"] = "invalid e-mail address"
		} else {
			p.email = &e
		}
	}
	if in.Mobile != "" {
		m, ok := identity.NormalizeMobile(in.Mobile)
		if !ok {
			v["mobile"] = "invalid Indian mobile number"
		} else {
			p.mobile = &m
		}
	}
	if in.Role == "SUPERVISOR" {
		p.role = db.UserRoleSUPERVISOR
	}
	if len(v) > 0 {
		return nil, httpx.Validation(v)
	}
	return p, nil
}

// checkRefs verifies masters/supervisor exist, are active and (for the supervisor)
// that assigning them cannot create a reporting cycle.
func checkRefs(ctx context.Context, q *db.Queries, p *parsed, self *uuid.UUID) error {
	v := map[string]string{}
	if d, err := q.GetDesignation(ctx, p.in.DesignationID); err != nil || !d.Active {
		v["designation_id"] = "unknown or inactive designation"
	}
	if p.in.DepartmentID != nil {
		if d, err := q.GetDepartment(ctx, *p.in.DepartmentID); err != nil || !d.Active {
			v["department_id"] = "unknown or inactive department"
		}
	}
	if p.in.LocationID != nil {
		if l, err := q.GetLocation(ctx, *p.in.LocationID); err != nil || !l.Active {
			v["location_id"] = "unknown or inactive location"
		}
	}
	if p.in.ShiftID != nil {
		if s, err := q.GetShift(ctx, *p.in.ShiftID); err != nil || !s.Active {
			v["shift_id"] = "unknown or inactive shift"
		}
	}
	if p.in.SupervisorID != nil {
		sup, err := q.GetEmployeeRow(ctx, *p.in.SupervisorID)
		switch {
		case err != nil:
			v["supervisor_id"] = "unknown supervisor"
		case sup.Status != db.EmployeeStatusACTIVE:
			v["supervisor_id"] = "supervisor is not active"
		case sup.UserRole != db.UserRoleSUPERVISOR:
			v["supervisor_id"] = "the chosen employee does not have the SUPERVISOR role"
		case self != nil:
			// walk up from the proposed supervisor: reaching `self` means a cycle
			cur := p.in.SupervisorID
			for i := 0; cur != nil && i < 64; i++ {
				if *cur == *self {
					v["supervisor_id"] = "would create a reporting cycle"
					break
				}
				e, err := q.GetEmployeeByID(ctx, *cur)
				if err != nil {
					break
				}
				cur = e.SupervisorID
			}
		}
	}
	if len(v) > 0 {
		return httpx.Validation(v)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Create
// ---------------------------------------------------------------------------

func (s *Service) Create(ctx context.Context, p middleware.Principal, in Input) (*Created, error) {
	if p.CompanyID == nil {
		return nil, httpx.Forbidden("a company context is required")
	}
	cid := *p.CompanyID
	pr, err := in.parse(true, nil)
	if err != nil {
		return nil, err
	}
	tmp, err := TemporaryPassword()
	if err != nil {
		return nil, httpx.Internal(err)
	}
	hash, err := hashPassword(tmp)
	if err != nil {
		return nil, httpx.Internal(err)
	}

	var out View
	err = s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		if err := checkRefs(ctx, q, pr, nil); err != nil {
			return err
		}
		co, err := q.GetCompanyByID(ctx, cid)
		if err != nil {
			return err
		}
		desg, _ := q.GetDesignation(ctx, pr.in.DesignationID)
		parts := IDParts{Company: co.Code, Designation: desg.IDPrefix, Year: pr.doj.Year()}
		if pr.in.DepartmentID != nil {
			d, _ := q.GetDepartment(ctx, *pr.in.DepartmentID)
			parts.Department = d.Code
		}
		if pr.in.LocationID != nil {
			l, _ := q.GetLocation(ctx, *pr.in.LocationID)
			parts.Location = l.Code
		}
		tpl, err := ParseIDTemplate(co.EmployeeIDTemplate, parts)
		if err != nil {
			return httpx.Validation(map[string]string{"employee_id_template": err.Error()})
		}
		year := int32(0)
		if co.EmployeeIDResetYearly {
			year = int32(pr.doj.Year())
		}
		seq, err := q.NextEmployeeSeq(ctx, db.NextEmployeeSeqParams{CompanyID: cid, ScopeKey: tpl.ScopeKey(), Year: year})
		if err != nil {
			return err
		}
		code := tpl.Render(seq)

		name := strings.TrimSpace(pr.in.FirstName + " " + pr.in.LastName)
		u, err := q.CreateUser(ctx, db.CreateUserParams{CompanyID: &cid, Role: pr.role, Status: db.UserStatusACTIVE, FullName: name,
			Email: pr.email, Mobile: pr.mobile, EmployeeCode: &code, PasswordHash: hash, MustChangePassword: true})
		if err != nil {
			return err
		}
		actor := p.UserID
		e, err := q.CreateEmployee(ctx, db.CreateEmployeeParams{CompanyID: cid, UserID: u.ID, EmpCode: code, FirstName: pr.in.FirstName,
			LastName: pr.in.LastName, Gender: pr.gender, Dob: pr.dob, Email: pr.email, Mobile: pr.mobile, DepartmentID: pr.in.DepartmentID,
			DesignationID: pr.in.DesignationID, LocationID: pr.in.LocationID, ShiftID: pr.in.ShiftID, SupervisorID: pr.in.SupervisorID,
			Doj: pr.doj, CreatedBy: &actor})
		if err != nil {
			return err
		}
		g, err := q.GetEmployeeRow(ctx, e.ID)
		if err != nil {
			return err
		}
		out = fromGet(g).view()
		return audit.Record(ctx, q, audit.Entry{CompanyID: &cid, Action: "EMPLOYEE_CREATED", EntityType: "employee", EntityID: e.ID.String(), New: out})
	})
	if err != nil {
		return nil, postgres.MapError(err, "employee")
	}
	return &Created{View: out, TemporaryPassword: tmp}, nil
}

// ---------------------------------------------------------------------------
// Read
// ---------------------------------------------------------------------------

type ListParams struct {
	Status       string
	DepartmentID *uuid.UUID
	SupervisorID *uuid.UUID
	Q            string
	Page, Size   int
}

type Page struct {
	Items []View `json:"items"`
	Total int64  `json:"total"`
	Page  int    `json:"page"`
	Size  int    `json:"page_size"`
}

// myEmployeeID resolves the caller's employee record (supervisor scoping).
func myEmployeeID(ctx context.Context, q *db.Queries, p middleware.Principal) (uuid.UUID, error) {
	e, err := q.GetEmployeeByUser(ctx, p.UserID)
	if err != nil {
		return uuid.Nil, httpx.Forbidden("your account has no employee profile")
	}
	return e.ID, nil
}

func (s *Service) List(ctx context.Context, p middleware.Principal, lp ListParams) (*Page, error) {
	if lp.Page < 1 {
		lp.Page = 1
	}
	if lp.Size < 1 || lp.Size > httpx.MaxPageSize {
		lp.Size = httpx.DefaultPageSize
	}
	args := db.ListEmployeeRowsParams{DepartmentID: lp.DepartmentID, SupervisorID: lp.SupervisorID,
		PageSize: int32(lp.Size), PageOffset: int32((lp.Page - 1) * lp.Size)}
	if lp.Status != "" {
		st := db.EmployeeStatus(lp.Status)
		if !st.Valid() {
			return nil, httpx.Validation(map[string]string{"status": "unknown status"})
		}
		args.Status = &st
	}
	if q := strings.TrimSpace(lp.Q); q != "" {
		if len(q) > 60 {
			q = q[:60]
		}
		args.Q = &q
	}
	out := &Page{Items: []View{}, Page: lp.Page, Size: lp.Size}
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		if p.Role == string(db.UserRoleSUPERVISOR) {
			me, err := myEmployeeID(ctx, q, p)
			if err != nil {
				return err
			}
			args.ScopeSupervisor = &me
		}
		rows, err := q.ListEmployeeRows(ctx, args)
		for _, r := range rows {
			out.Total = r.Total
			out.Items = append(out.Items, fromList(r).view())
		}
		return err
	})
	return out, postgres.MapError(err, "employee")
}

func (s *Service) Get(ctx context.Context, p middleware.Principal, id uuid.UUID) (*View, error) {
	var out View
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		g, err := q.GetEmployeeRow(ctx, id)
		if err != nil {
			return err
		}
		if p.Role == string(db.UserRoleSUPERVISOR) {
			me, err := myEmployeeID(ctx, q, p)
			if err != nil {
				return err
			}
			if g.ID != me && (g.SupervisorID == nil || *g.SupervisorID != me) {
				return pgx.ErrNoRows // out of scope: indistinguishable from "does not exist"
			}
		}
		out = fromGet(g).view()
		return nil
	})
	if err != nil {
		return nil, postgres.MapError(err, "employee")
	}
	return &out, nil
}

// Me returns the caller's own employee record.
func (s *Service) Me(ctx context.Context, p middleware.Principal) (*View, error) {
	var out View
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		e, err := q.GetEmployeeByUser(ctx, p.UserID)
		if err != nil {
			return err
		}
		g, err := q.GetEmployeeRow(ctx, e.ID)
		out = fromGet(g).view()
		return err
	})
	if err != nil {
		return nil, postgres.MapError(err, "employee profile")
	}
	return &out, nil
}

// ---------------------------------------------------------------------------
// Update
// ---------------------------------------------------------------------------

func (s *Service) Update(ctx context.Context, p middleware.Principal, id uuid.UUID, in Input) (*View, error) {
	var out View
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		cur, err := q.GetEmployeeForUpdate(ctx, id)
		if err != nil {
			return err
		}
		before, err := q.GetEmployeeRow(ctx, id)
		if err != nil {
			return err
		}
		if cur.Status == db.EmployeeStatusEXITED {
			return httpx.Conflict("an exited employee cannot be edited")
		}
		pr, err := in.parse(false, &cur)
		if err != nil {
			return err
		}
		if err := checkRefs(ctx, q, pr, &id); err != nil {
			return err
		}
		role := before.UserRole
		if in.Role != "" {
			role = pr.role
		}
		if role != before.UserRole && before.UserRole == db.UserRoleSUPERVISOR {
			reports, err := q.ListEmployeeRows(ctx, db.ListEmployeeRowsParams{SupervisorID: &id, PageSize: 1})
			if err != nil {
				return err
			}
			if len(reports) > 0 {
				return httpx.Conflict("this supervisor still has direct reports; reassign them first")
			}
		}
		if _, err := q.UpdateEmployee(ctx, db.UpdateEmployeeParams{ID: id, FirstName: pr.in.FirstName, LastName: pr.in.LastName,
			Gender: pr.gender, Dob: pr.dob, Email: pr.email, Mobile: pr.mobile, DepartmentID: pr.in.DepartmentID,
			DesignationID: pr.in.DesignationID, LocationID: pr.in.LocationID, ShiftID: pr.in.ShiftID, SupervisorID: pr.in.SupervisorID}); err != nil {
			return err
		}
		name := strings.TrimSpace(pr.in.FirstName + " " + pr.in.LastName)
		if err := q.UpdateUserProfile(ctx, db.UpdateUserProfileParams{ID: cur.UserID, FullName: name, Email: pr.email, Mobile: pr.mobile}); err != nil {
			return err
		}
		if role != before.UserRole {
			if err := q.SetUserRole(ctx, db.SetUserRoleParams{ID: cur.UserID, Role: role}); err != nil {
				return err
			}
			if err := s.revoke(ctx, q, cur.UserID, "role changed"); err != nil {
				return err
			}
		}
		after, err := q.GetEmployeeRow(ctx, id)
		if err != nil {
			return err
		}
		out = fromGet(after).view()
		return audit.Record(ctx, q, audit.Entry{CompanyID: &cur.CompanyID, Action: "EMPLOYEE_UPDATED", EntityType: "employee", EntityID: id.String(),
			Previous: fromGet(before).view(), New: out})
	})
	if err != nil {
		return nil, postgres.MapError(err, "employee")
	}
	return &out, nil
}

// revoke kills every session of a user, in the DB and in the Redis live-set.
func (s *Service) revoke(ctx context.Context, q *db.Queries, userID uuid.UUID, reason string) error {
	ids, err := q.RevokeUserSessions(ctx, db.RevokeUserSessionsParams{UserID: userID, RevokedReason: &reason})
	if err != nil {
		return err
	}
	sids := make([]string, len(ids))
	for i, id := range ids {
		sids[i] = id.String()
	}
	// Redis is dropped inside the tx callback: if the tx later fails the user merely
	// has to sign in again, which is the safe direction.
	return s.Redis.DropSessions(ctx, sids...)
}

// ---------------------------------------------------------------------------
// Lifecycle
// ---------------------------------------------------------------------------

type StatusInput struct {
	Status   string `json:"status" binding:"required,oneof=ACTIVE ON_NOTICE SUSPENDED EXITED"`
	ExitDate string `json:"exit_date"`
	Reason   string `json:"reason" binding:"max=500"`
}

func (s *Service) SetStatus(ctx context.Context, p middleware.Principal, id uuid.UUID, in StatusInput) (*View, error) {
	target := db.EmployeeStatus(in.Status)
	reason := strings.TrimSpace(in.Reason)
	var exit *time.Time
	if target == db.EmployeeStatusEXITED {
		d, ok := parseDate(in.ExitDate)
		if !ok {
			return nil, httpx.Validation(map[string]string{"exit_date": "required for EXITED (YYYY-MM-DD)"})
		}
		exit = &d
	}
	if target != db.EmployeeStatusACTIVE && len([]rune(reason)) < 5 {
		return nil, httpx.Validation(map[string]string{"reason": "a reason of at least 5 characters is required"})
	}
	var out View
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		cur, err := q.GetEmployeeForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if cur.UserID == p.UserID {
			return httpx.Forbidden("you cannot change your own employment status")
		}
		if cur.Status == db.EmployeeStatusEXITED {
			return httpx.Conflict("an exited employee cannot be changed (re-hire is not supported)")
		}
		if cur.Status == target {
			return httpx.Conflict("employee is already " + string(target))
		}
		if exit != nil && exit.Before(cur.Doj) {
			return httpx.Validation(map[string]string{"exit_date": "cannot be before the date of joining"})
		}
		if target == db.EmployeeStatusEXITED || target == db.EmployeeStatusSUSPENDED {
			act := db.EmployeeStatusACTIVE
			reports, err := q.ListEmployeeRows(ctx, db.ListEmployeeRowsParams{SupervisorID: &id, Status: &act, PageSize: 1})
			if err != nil {
				return err
			}
			if len(reports) > 0 {
				return httpx.Conflict("this employee still has active direct reports; reassign them first")
			}
		}
		var rs *string
		if reason != "" {
			rs = &reason
		}
		if target == db.EmployeeStatusACTIVE {
			rs = nil
		}
		if _, err := q.SetEmployeeExit(ctx, db.SetEmployeeExitParams{ID: id, Status: target, ExitDate: exit, ExitReason: rs}); err != nil {
			return err
		}
		acct := db.UserStatusACTIVE
		if target == db.EmployeeStatusEXITED || target == db.EmployeeStatusSUSPENDED {
			acct = db.UserStatusDISABLED
		}
		if err := q.SetUserStatus(ctx, db.SetUserStatusParams{ID: cur.UserID, Status: acct}); err != nil {
			return err
		}
		if acct == db.UserStatusDISABLED {
			if err := s.revoke(ctx, q, cur.UserID, "employment status: "+string(target)); err != nil {
				return err
			}
		}
		g, err := q.GetEmployeeRow(ctx, id)
		if err != nil {
			return err
		}
		out = fromGet(g).view()
		return audit.Record(ctx, q, audit.Entry{CompanyID: &cur.CompanyID, Action: "EMPLOYEE_STATUS_CHANGED", EntityType: "employee", EntityID: id.String(),
			Previous: map[string]any{"status": cur.Status}, New: map[string]any{"status": target, "exit_date": dstr(exit)}, Reason: reason})
	})
	if err != nil {
		return nil, postgres.MapError(err, "employee")
	}
	return &out, nil
}

// ResetPassword issues a new temporary password (admin action). The user must change
// it at next sign-in and every existing session is revoked.
func (s *Service) ResetPassword(ctx context.Context, p middleware.Principal, id uuid.UUID) (*Created, error) {
	tmp, err := TemporaryPassword()
	if err != nil {
		return nil, httpx.Internal(err)
	}
	hash, err := hashPassword(tmp)
	if err != nil {
		return nil, httpx.Internal(err)
	}
	var out View
	err = s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		cur, err := q.GetEmployeeForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if cur.Status == db.EmployeeStatusEXITED {
			return httpx.Conflict("employee has exited")
		}
		if err := q.SetPassword(ctx, db.SetPasswordParams{ID: cur.UserID, PasswordHash: hash, MustChange: true}); err != nil {
			return err
		}
		if err := s.revoke(ctx, q, cur.UserID, "password reset by admin"); err != nil {
			return err
		}
		g, err := q.GetEmployeeRow(ctx, id)
		if err != nil {
			return err
		}
		out = fromGet(g).view()
		return audit.Record(ctx, q, audit.Entry{CompanyID: &cur.CompanyID, Action: "EMPLOYEE_PASSWORD_RESET", EntityType: "employee", EntityID: id.String()})
	})
	if err != nil {
		return nil, postgres.MapError(err, "employee")
	}
	return &Created{View: out, TemporaryPassword: tmp}, nil
}

// TemporaryPassword returns a random 12-character password that satisfies the
// platform policy (upper, lower, digit) and avoids look-alike characters.
func TemporaryPassword() (string, error) {
	const (
		lower = "abcdefghijkmnpqrstuvwxyz"
		upper = "ABCDEFGHJKLMNPQRSTUVWXYZ"
		digit = "23456789"
		all   = lower + upper + digit
	)
	pick := func(set string) (byte, error) {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(set))))
		if err != nil {
			return 0, err
		}
		return set[n.Int64()], nil
	}
	b := make([]byte, 12)
	for i, set := range []string{lower, upper, digit} {
		c, err := pick(set)
		if err != nil {
			return "", err
		}
		b[i] = c
	}
	for i := 3; i < len(b); i++ {
		c, err := pick(all)
		if err != nil {
			return "", err
		}
		b[i] = c
	}
	// Fisher-Yates so the guaranteed classes are not always first.
	for i := len(b) - 1; i > 0; i-- {
		j, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return "", err
		}
		b[i], b[j.Int64()] = b[j.Int64()], b[i]
	}
	return string(b), nil
}

// hashPassword uses the platform-wide Argon2id cost; identity re-hashes at sign-in if it rises.
func hashPassword(p string) (string, error) {
	return crypto.HashPassword(p, crypto.DefaultPasswordParams)
}

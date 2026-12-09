// Package insight is the pure domain of the role-scoped live dashboards and the global search.
//
// It is read-only. Scoping is a domain rule, not a query detail: administrators see the whole
// company, supervisors only their direct reports, and employees only themselves; the repository
// receives the scope explicitly and runs under the caller's RLS context, so a tenant can never
// see another tenant's rows and a role can never see beyond its own.
package insight

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// Roles that have a dashboard and search.
const (
	RoleAdmin      = "COMPANY_ADMIN"
	RoleSupervisor = "SUPERVISOR"
	RoleEmployee   = "EMPLOYEE"
)

const perKind = 5

// Service holds the insight use cases.
type Service struct {
	UoW   UnitOfWork
	Clock func() time.Time // injectable clock; nil = wall clock
}

func (s *Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock()
	}
	return time.Now()
}

func knownRole(r string) bool { return r == RoleAdmin || r == RoleSupervisor || r == RoleEmployee }

func me(ctx context.Context, tx Tx, a domain.Actor) (uuid.UUID, error) {
	id, err := tx.EmployeeByUser(ctx, a.UserID)
	if errors.Is(err, domain.ErrNoRows) {
		return uuid.Nil, domerr.Forbidden("no employee profile is linked to this account")
	}
	return id, err
}

// Summary builds the dashboard for the caller's role.
func (s *Service) Summary(ctx context.Context, a domain.Actor) (out Summary, err error) {
	if !knownRole(a.Role) {
		return out, domerr.Forbidden("no dashboard for this role")
	}
	err = s.UoW.Do(ctx, a, "dashboard", func(ctx context.Context, tx Tx) error {
		today, err := tx.CompanyToday(ctx, s.now())
		if err != nil {
			return err
		}
		out.Role, out.AsOf = a.Role, today.Format("2006-01-02")
		if a.Role == RoleAdmin {
			return s.admin(ctx, tx, today, &out)
		}
		id, err := me(ctx, tx, a)
		if err != nil {
			return err
		}
		if a.Role == RoleSupervisor {
			return s.supervisor(ctx, tx, id, today, &out)
		}
		return s.employee(ctx, tx, id, today, &out)
	})
	return
}

func (s *Service) admin(ctx context.Context, tx Tx, today time.Time, out *Summary) error {
	h, err := tx.Headcount(ctx)
	if err != nil {
		return err
	}
	out.Headcount = &h
	att, err := tx.Attendance(ctx, nil, today)
	if err != nil {
		return err
	}
	out.Attendance = &att
	ap, err := tx.AdminApprovals(ctx)
	if err != nil {
		return err
	}
	ap.Total = ap.Leaves + ap.Regularizations + ap.Loans + ap.Advances + ap.Expenses + ap.Replacements + ap.OpenTickets
	out.Approvals = &ap
	if out.Payroll, err = tx.LatestPayroll(ctx); err != nil {
		return err
	}
	out.Appraisal, err = tx.ActiveAppraisal(ctx, nil)
	return err
}

func (s *Service) supervisor(ctx context.Context, tx Tx, id uuid.UUID, today time.Time, out *Summary) error {
	att, err := tx.Attendance(ctx, &id, today)
	if err != nil {
		return err
	}
	out.Attendance = &att
	out.TeamSize = &att.TotalWorkforce
	ap, err := tx.TeamApprovals(ctx, id)
	if err != nil {
		return err
	}
	ap.Total = ap.Leaves + ap.Regularizations + ap.Loans + ap.Advances + ap.Expenses
	out.Approvals = &ap
	out.Appraisal, err = tx.ActiveAppraisal(ctx, &id)
	return err
}

func (s *Service) employee(ctx context.Context, tx Tx, id uuid.UUID, today time.Time, out *Summary) error {
	ci := CheckIn{State: "NOT_CHECKED_IN"}
	sess, err := tx.TodaySession(ctx, id, today)
	if err != nil {
		return err
	}
	switch {
	case sess == nil:
		onLeave, err := tx.OnLeave(ctx, id, today)
		if err != nil {
			return err
		}
		if onLeave {
			ci.State = "ON_LEAVE"
		}
	case sess.CheckOutAt != nil:
		ci.CheckInAt, ci.CheckOutAt, ci.WorkedMin, ci.State = sess.CheckInAt, sess.CheckOutAt, sess.WorkedMin, "CHECKED_OUT"
	default:
		ci.CheckInAt, ci.WorkedMin, ci.State = sess.CheckInAt, sess.WorkedMin, "CHECKED_IN"
		if sess.CheckInAt != nil {
			ci.ElapsedSec = int64(s.now().Sub(*sess.CheckInAt).Seconds())
		}
	}
	out.CheckIn = &ci

	if out.LeaveBalances, err = tx.LeaveBalances(ctx, id, today.Year()); err != nil {
		return err
	}
	f, err := tx.EmployeeFigures(ctx, id, s.now())
	if err != nil {
		return err
	}
	out.LoanOutstanding, out.PendingExpenses, out.UrgentAnnouncements, out.OpenTickets = &f.LoanOutstanding, &f.PendingExpenses, &f.UrgentAnnouncements, &f.OpenTickets
	return nil
}

// ---------------------------------------------------------------------------
// Global search
// ---------------------------------------------------------------------------

// likeArg escapes LIKE wildcards in user input and wraps it for a contains match.
func likeArg(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(q) + "%"
}

var employeeModules = []Hit{
	{Type: "MODULE", Title: "My Attendance", Route: "/employee/attendance"}, {Type: "MODULE", Title: "My Leave", Route: "/employee/leave"},
	{Type: "MODULE", Title: "My Payslips", Route: "/employee/payslips"}, {Type: "MODULE", Title: "Annual Statement & Form 16", Route: "/employee/payslips?tab=annual"},
	{Type: "MODULE", Title: "My Salary & Tax", Route: "/employee/salary"}, {Type: "MODULE", Title: "My Uniforms", Route: "/employee/uniforms"},
	{Type: "MODULE", Title: "My Loans & Advances", Route: "/employee/loans"}, {Type: "MODULE", Title: "My Expenses & Travel", Route: "/employee/expenses"},
	{Type: "MODULE", Title: "My Performance", Route: "/employee/performance"}, {Type: "MODULE", Title: "My Insurance", Route: "/employee/insurance"},
	{Type: "MODULE", Title: "My Documents", Route: "/employee/documents"}, {Type: "MODULE", Title: "Announcements", Route: "/employee/announcements"},
	{Type: "MODULE", Title: "Help Desk", Route: "/employee/tickets"}, {Type: "MODULE", Title: "My Profile", Route: "/employee/profile"},
}

// Search returns categorised hits filtered by the caller's role and company.
func (s *Service) Search(ctx context.Context, a domain.Actor, q string) (out SearchResult, err error) {
	q = strings.TrimSpace(q)
	if n := len([]rune(q)); n < 2 || n > 64 {
		return out, domerr.Validation(map[string]string{"q": "type 2 to 64 characters"})
	}
	if !knownRole(a.Role) {
		return out, domerr.Forbidden("search is not available for this role")
	}
	out = SearchResult{Query: q, Results: []Hit{}}
	like := likeArg(q)
	err = s.UoW.Do(ctx, a, "dashboard", func(ctx context.Context, tx Tx) error {
		var id uuid.UUID
		if a.Role != RoleAdmin {
			if id, err = me(ctx, tx, a); err != nil {
				return err
			}
		}
		// Employees: admin = anyone in the company; supervisor = direct reports; employees see none.
		if a.Role != RoleEmployee {
			base, team := "/admin/employees/", (*uuid.UUID)(nil)
			if a.Role == RoleSupervisor {
				base, team = "/supervisor/team/", &id
			}
			rows, err := tx.SearchEmployees(ctx, team, like, perKind)
			if err != nil {
				return err
			}
			for _, r := range rows {
				sub := strings.Trim(strings.Join([]string{r.Code, r.Designation, r.Department}, " · "), " ·")
				if r.Status == "EXITED" {
					sub += " · Exited"
				}
				out.Results = append(out.Results, Hit{Type: "EMPLOYEE", ID: r.ID.String(), Title: r.Name, Subtitle: sub, Route: base + r.ID.String()})
			}
		}
		// HR tickets: admin = all; everyone else only their own (a supervisor cannot open a
		// report's ticket, so search must not reveal its number or subject either).
		var own *uuid.UUID
		route := "/admin/tickets"
		if a.Role != RoleAdmin {
			own, route = &id, "/employee/tickets"
		}
		tickets, err := tx.SearchTickets(ctx, own, like, perKind)
		if err != nil {
			return err
		}
		for _, t := range tickets {
			out.Results = append(out.Results, Hit{Type: "TICKET", ID: t.ID.String(), Title: t.Number + " · " + t.Subject, Subtitle: t.Status, Route: route})
		}
		// Announcements: admin sees every active one; others only what is addressed to them.
		var forEmp *uuid.UUID
		aroute := "/admin/announcements"
		if a.Role != RoleAdmin {
			forEmp, aroute = &id, "/employee/announcements"
		}
		anns, err := tx.SearchAnnouncements(ctx, forEmp, s.now(), like, perKind)
		if err != nil {
			return err
		}
		for _, an := range anns {
			sub := "Announcement"
			if an.Priority == "URGENT" {
				sub = "Urgent announcement"
			}
			out.Results = append(out.Results, Hit{Type: "ANNOUNCEMENT", ID: an.ID.String(), Title: an.Title, Subtitle: sub, Route: aroute})
		}
		if a.Role == RoleEmployee {
			lq := strings.ToLower(q)
			n := 0
			for _, m := range employeeModules {
				if n < perKind && strings.Contains(strings.ToLower(m.Title), lq) {
					out.Results = append(out.Results, m)
					n++
				}
			}
		}
		return nil
	})
	return
}

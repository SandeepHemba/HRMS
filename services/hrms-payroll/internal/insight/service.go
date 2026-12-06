// Package insight serves the role-scoped live dashboards and the global search.
//
// It lives in hrms-payroll because that service already reads the other services' tables inside
// its own tenant transaction (workforce, time, operations); every query here is read-only and runs
// under the caller's RLS context, so a tenant can never see another tenant's rows.
package insight

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
	"github.com/SandeepHemba/HRMS/shared/platform/postgres"
)

type Service struct {
	DB  *postgres.DB
	Now func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

const (
	RoleAdmin      = "COMPANY_ADMIN"
	RoleSupervisor = "SUPERVISOR"
	RoleEmployee   = "EMPLOYEE"
)

type Headcount struct {
	Active   int `json:"active"`
	OnNotice int `json:"on_notice"`
	Exited   int `json:"exited"`
}

type AttendanceToday struct {
	Present        int `json:"present"`
	HalfDay        int `json:"half_day"`
	Late           int `json:"late"`
	Absent         int `json:"absent"`
	AutoAbsent     int `json:"auto_absent"`
	OnLeave        int `json:"on_leave"`
	NotCheckedIn   int `json:"not_checked_in"`
	TotalWorkforce int `json:"total_workforce"`
}

type Approvals struct {
	Leaves          int `json:"leaves"`
	Regularizations int `json:"regularizations"`
	Loans           int `json:"loans"`
	Advances        int `json:"advances"`
	Expenses        int `json:"expenses"`
	Replacements    int `json:"replacements"`
	OpenTickets     int `json:"open_tickets"`
	Total           int `json:"total"`
}

type PayrollSummary struct {
	Month      int    `json:"month"`
	Year       int    `json:"year"`
	Status     string `json:"status"`
	Employees  int    `json:"employees"`
	Gross      int64  `json:"gross_paise"`
	Deductions int64  `json:"deductions_paise"`
	Net        int64  `json:"net_paise"`
}

type Appraisal struct {
	CycleID        uuid.UUID `json:"cycle_id"`
	Cycle          string    `json:"cycle"`
	Total          int       `json:"total"`
	Completed      int       `json:"completed"`
	PendingSelf    int       `json:"pending_self"`
	PendingManager int       `json:"pending_manager"`
}

type CheckIn struct {
	State      string     `json:"state"` // NOT_CHECKED_IN, CHECKED_IN, CHECKED_OUT, ON_LEAVE
	CheckInAt  *time.Time `json:"check_in_at"`
	CheckOutAt *time.Time `json:"check_out_at"`
	WorkedMin  int        `json:"worked_min"`
	ElapsedSec int64      `json:"elapsed_sec"`
}

type LeaveBalance struct {
	Code    string  `json:"code"`
	Name    string  `json:"name"`
	Balance float64 `json:"balance"`
}

type Summary struct {
	Role       string           `json:"role"`
	AsOf       string           `json:"as_of"`
	Headcount  *Headcount       `json:"headcount,omitempty"`
	TeamSize   *int             `json:"team_size,omitempty"`
	Attendance *AttendanceToday `json:"attendance,omitempty"`
	Approvals  *Approvals       `json:"approvals,omitempty"`
	Payroll    *PayrollSummary  `json:"payroll,omitempty"`
	Appraisal  *Appraisal       `json:"appraisal,omitempty"`
	// Employee only.
	CheckIn             *CheckIn       `json:"check_in,omitempty"`
	LeaveBalances       []LeaveBalance `json:"leave_balances,omitempty"`
	LoanOutstanding     *int64         `json:"loan_outstanding_paise,omitempty"`
	PendingExpenses     *int           `json:"pending_expense_claims,omitempty"`
	UrgentAnnouncements *int           `json:"urgent_announcements,omitempty"`
	OpenTickets         *int           `json:"open_tickets,omitempty"`
}

func companyOf(p middleware.Principal) (uuid.UUID, error) {
	if p.CompanyID == nil {
		return uuid.Nil, httpx.Forbidden("a company context is required")
	}
	return *p.CompanyID, nil
}

func (s *Service) tx(ctx context.Context, p middleware.Principal, fn func(ctx context.Context, tx pgx.Tx, cid uuid.UUID) error) error {
	cid, err := companyOf(p)
	if err != nil {
		return err
	}
	return postgres.MapError(s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, tx pgx.Tx, _ *db.Queries) error { return fn(ctx, tx, cid) }), "dashboard")
}

func meOf(ctx context.Context, tx pgx.Tx, p middleware.Principal) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM employees WHERE user_id=$1`, p.UserID).Scan(&id)
	if err == pgx.ErrNoRows {
		return uuid.Nil, httpx.Forbidden("no employee profile is linked to this account")
	}
	return id, err
}

// Summary builds the dashboard for the caller's role.
func (s *Service) Summary(ctx context.Context, p middleware.Principal) (out Summary, err error) {
	if p.Role != RoleAdmin && p.Role != RoleSupervisor && p.Role != RoleEmployee {
		return out, httpx.Forbidden("no dashboard for this role")
	}
	err = s.tx(ctx, p, func(ctx context.Context, tx pgx.Tx, cid uuid.UUID) error {
		var today time.Time
		if err := tx.QueryRow(ctx, `SELECT ($2::timestamptz AT TIME ZONE timezone)::date FROM companies WHERE id=$1`, cid, s.now()).Scan(&today); err != nil {
			return err
		}
		out.Role, out.AsOf = p.Role, today.Format("2006-01-02")
		switch p.Role {
		case RoleAdmin:
			return s.admin(ctx, tx, cid, today, &out)
		case RoleSupervisor:
			me, err := meOf(ctx, tx, p)
			if err != nil {
				return err
			}
			return s.supervisor(ctx, tx, cid, me, today, &out)
		default:
			me, err := meOf(ctx, tx, p)
			if err != nil {
				return err
			}
			return s.employee(ctx, tx, cid, me, today, &out)
		}
	})
	return
}

// attendance counts today's attendance for the employees in scope. team = nil means the whole company.
func attendance(ctx context.Context, tx pgx.Tx, cid uuid.UUID, team *uuid.UUID, today time.Time) (a AttendanceToday, err error) {
	const emp = `SELECT id FROM employees WHERE company_id=$1 AND status IN ('ACTIVE','ON_NOTICE') AND ($3::uuid IS NULL OR supervisor_id=$3)`
	err = tx.QueryRow(ctx, `WITH emp AS (`+emp+`), d AS (SELECT d.employee_id, d.status::text st, d.late_min FROM att_daily d JOIN emp ON emp.id=d.employee_id WHERE d.business_date=$2),
		lv AS (SELECT DISTINCT a.employee_id FROM leave_applications a JOIN emp ON emp.id=a.employee_id WHERE a.company_id=$1 AND a.status='APPROVED' AND $2 BETWEEN a.from_date AND a.to_date)
		SELECT (SELECT count(*) FROM emp),
			count(*) FILTER (WHERE st='PRESENT'), count(*) FILTER (WHERE st='HALF_DAY'), count(*) FILTER (WHERE st IN ('PRESENT','HALF_DAY') AND late_min>0),
			count(*) FILTER (WHERE st='ABSENT'), count(*) FILTER (WHERE st='AUTO_ABSENT'),
			(SELECT count(*) FROM lv),
			(SELECT count(*) FROM emp WHERE id NOT IN (SELECT employee_id FROM d) AND id NOT IN (SELECT employee_id FROM lv))
		FROM d`, cid, today, team).
		Scan(&a.TotalWorkforce, &a.Present, &a.HalfDay, &a.Late, &a.Absent, &a.AutoAbsent, &a.OnLeave, &a.NotCheckedIn)
	return
}

func appraisal(ctx context.Context, tx pgx.Tx, cid uuid.UUID, team *uuid.UUID) (*Appraisal, error) {
	var a Appraisal
	err := tx.QueryRow(ctx, `SELECT c.id, c.name, count(r.id), count(*) FILTER (WHERE r.status='COMPLETED'), count(*) FILTER (WHERE r.status='PENDING_SELF'), count(*) FILTER (WHERE r.status='PENDING_MANAGER')
		FROM review_cycles c JOIN performance_reviews r ON r.cycle_id=c.id AND r.company_id=c.company_id
		WHERE c.company_id=$1 AND c.status='ACTIVE' AND ($2::uuid IS NULL OR r.employee_id IN (SELECT id FROM employees WHERE company_id=$1 AND supervisor_id=$2))
		GROUP BY c.id, c.name, c.period_start ORDER BY c.period_start DESC LIMIT 1`, cid, team).Scan(&a.CycleID, &a.Cycle, &a.Total, &a.Completed, &a.PendingSelf, &a.PendingManager)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return &a, err
}

func (s *Service) admin(ctx context.Context, tx pgx.Tx, cid uuid.UUID, today time.Time, out *Summary) error {
	var h Headcount
	if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status='ACTIVE'), count(*) FILTER (WHERE status='ON_NOTICE'), count(*) FILTER (WHERE status='EXITED') FROM employees WHERE company_id=$1`, cid).
		Scan(&h.Active, &h.OnNotice, &h.Exited); err != nil {
		return err
	}
	out.Headcount = &h
	a, err := attendance(ctx, tx, cid, nil, today)
	if err != nil {
		return err
	}
	out.Attendance = &a
	var ap Approvals
	if err := tx.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM leave_applications WHERE company_id=$1 AND status='PENDING'),
		(SELECT count(*) FROM att_regularizations WHERE company_id=$1 AND status='PENDING'),
		(SELECT count(*) FROM employee_loans WHERE company_id=$1 AND status='PENDING_ADMIN'),
		(SELECT count(*) FROM program_advances WHERE company_id=$1 AND status='PENDING_ADMIN'),
		(SELECT count(*) FROM expense_claims WHERE company_id=$1 AND status='PENDING_ADMIN'),
		(SELECT count(*) FROM inv_replacement_requests WHERE company_id=$1 AND status='PENDING'),
		(SELECT count(*) FROM hr_tickets WHERE company_id=$1 AND status IN ('OPEN','IN_PROGRESS'))`, cid).
		Scan(&ap.Leaves, &ap.Regularizations, &ap.Loans, &ap.Advances, &ap.Expenses, &ap.Replacements, &ap.OpenTickets); err != nil {
		return err
	}
	ap.Total = ap.Leaves + ap.Regularizations + ap.Loans + ap.Advances + ap.Expenses + ap.Replacements + ap.OpenTickets
	out.Approvals = &ap
	var pr PayrollSummary
	switch err := tx.QueryRow(ctx, `SELECT pay_month, pay_year, status, total_employees, total_gross_paise, total_deductions_paise, total_net_paise FROM payroll_runs
		WHERE company_id=$1 ORDER BY pay_year DESC, pay_month DESC LIMIT 1`, cid).Scan(&pr.Month, &pr.Year, &pr.Status, &pr.Employees, &pr.Gross, &pr.Deductions, &pr.Net); err {
	case nil:
		out.Payroll = &pr
	case pgx.ErrNoRows:
	default:
		return err
	}
	out.Appraisal, err = appraisal(ctx, tx, cid, nil)
	return err
}

func (s *Service) supervisor(ctx context.Context, tx pgx.Tx, cid, me uuid.UUID, today time.Time, out *Summary) error {
	a, err := attendance(ctx, tx, cid, &me, today)
	if err != nil {
		return err
	}
	out.Attendance = &a
	out.TeamSize = &a.TotalWorkforce
	var ap Approvals
	const team = `SELECT id FROM employees WHERE company_id=$1 AND supervisor_id=$2`
	if err := tx.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM leave_applications WHERE company_id=$1 AND status='PENDING' AND employee_id IN (`+team+`)),
		(SELECT count(*) FROM att_regularizations WHERE company_id=$1 AND status='PENDING' AND employee_id IN (`+team+`)),
		(SELECT count(*) FROM employee_loans WHERE company_id=$1 AND status='PENDING_SUPERVISOR' AND employee_id IN (`+team+`)),
		(SELECT count(*) FROM program_advances WHERE company_id=$1 AND status='PENDING_SUPERVISOR' AND employee_id IN (`+team+`)),
		(SELECT count(*) FROM expense_claims WHERE company_id=$1 AND status='PENDING_SUPERVISOR' AND employee_id IN (`+team+`))`, cid, me).
		Scan(&ap.Leaves, &ap.Regularizations, &ap.Loans, &ap.Advances, &ap.Expenses); err != nil {
		return err
	}
	ap.Total = ap.Leaves + ap.Regularizations + ap.Loans + ap.Advances + ap.Expenses
	out.Approvals = &ap
	out.Appraisal, err = appraisal(ctx, tx, cid, &me)
	return err
}

func (s *Service) employee(ctx context.Context, tx pgx.Tx, cid, me uuid.UUID, today time.Time, out *Summary) error {
	ci := CheckIn{State: "NOT_CHECKED_IN"}
	err := tx.QueryRow(ctx, `SELECT check_in_at, check_out_at, worked_min FROM att_sessions WHERE company_id=$1 AND employee_id=$2 AND business_date=$3 ORDER BY check_in_at DESC LIMIT 1`, cid, me, today).
		Scan(&ci.CheckInAt, &ci.CheckOutAt, &ci.WorkedMin)
	switch {
	case err == pgx.ErrNoRows:
		var onLeave bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM leave_applications WHERE company_id=$1 AND employee_id=$2 AND status='APPROVED' AND $3 BETWEEN from_date AND to_date)`, cid, me, today).Scan(&onLeave); err != nil {
			return err
		}
		if onLeave {
			ci.State = "ON_LEAVE"
		}
	case err != nil:
		return err
	case ci.CheckOutAt != nil:
		ci.State = "CHECKED_OUT"
	default:
		ci.State = "CHECKED_IN"
		ci.ElapsedSec = int64(s.now().Sub(*ci.CheckInAt).Seconds())
	}
	out.CheckIn = &ci

	rows, err := tx.Query(ctx, `SELECT t.code, t.name, COALESCE((SELECT sum(l.qty) FROM leave_ledger l WHERE l.company_id=$1 AND l.employee_id=$2 AND l.leave_type_id=t.id AND l.year=$3),0)::float8
		FROM leave_types t WHERE t.company_id=$1 AND t.active AND t.tracked ORDER BY t.code`, cid, me, today.Year())
	if err != nil {
		return err
	}
	out.LeaveBalances = []LeaveBalance{}
	for rows.Next() {
		var b LeaveBalance
		if err := rows.Scan(&b.Code, &b.Name, &b.Balance); err != nil {
			rows.Close()
			return err
		}
		out.LeaveBalances = append(out.LeaveBalances, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	var loan int64
	var claims, urgent, tickets int
	if err := tx.QueryRow(ctx, `SELECT
		COALESCE((SELECT sum(outstanding_paise) FROM employee_loans WHERE company_id=$1 AND employee_id=$2 AND status='DISBURSED'),0)::bigint,
		(SELECT count(*) FROM expense_claims WHERE company_id=$1 AND employee_id=$2 AND status IN ('PENDING_SUPERVISOR','PENDING_ADMIN')),
		(SELECT count(*) FROM announcements a WHERE a.company_id=$1 AND a.is_active AND a.priority='URGENT' AND (a.expires_at IS NULL OR a.expires_at > $3)
			AND (a.target_department_id IS NULL OR a.target_department_id = (SELECT department_id FROM employees WHERE id=$2))),
		(SELECT count(*) FROM hr_tickets WHERE company_id=$1 AND employee_id=$2 AND status IN ('OPEN','IN_PROGRESS'))`, cid, me, s.now()).Scan(&loan, &claims, &urgent, &tickets); err != nil {
		return err
	}
	out.LoanOutstanding, out.PendingExpenses, out.UrgentAnnouncements, out.OpenTickets = &loan, &claims, &urgent, &tickets
	return nil
}

// ---------------------------------------------------------------------------
// Global search
// ---------------------------------------------------------------------------

type Hit struct {
	Type     string `json:"type"` // EMPLOYEE, TICKET, ANNOUNCEMENT, MODULE
	ID       string `json:"id,omitempty"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	Route    string `json:"route"`
}

type SearchResult struct {
	Query   string `json:"query"`
	Results []Hit  `json:"results"`
}

const perKind = 5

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
func (s *Service) Search(ctx context.Context, p middleware.Principal, q string) (out SearchResult, err error) {
	q = strings.TrimSpace(q)
	if n := len([]rune(q)); n < 2 || n > 64 {
		return out, httpx.Validation(map[string]string{"q": "type 2 to 64 characters"})
	}
	if p.Role != RoleAdmin && p.Role != RoleSupervisor && p.Role != RoleEmployee {
		return out, httpx.Forbidden("search is not available for this role")
	}
	out = SearchResult{Query: q, Results: []Hit{}}
	like := likeArg(q)
	err = s.tx(ctx, p, func(ctx context.Context, tx pgx.Tx, cid uuid.UUID) error {
		var me uuid.UUID
		if p.Role != RoleAdmin {
			if me, err = meOf(ctx, tx, p); err != nil {
				return err
			}
		}
		collect := func(sql string, args []any, mk func(rows pgx.Rows) (Hit, error)) error {
			rows, err := tx.Query(ctx, sql, args...)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				h, err := mk(rows)
				if err != nil {
					return err
				}
				out.Results = append(out.Results, h)
			}
			return rows.Err()
		}
		// Employees: admin = anyone in the company; supervisor = direct reports; employees see none.
		if p.Role != RoleEmployee {
			base := "/admin/employees/"
			scope := ""
			args := []any{cid, like, perKind}
			if p.Role == RoleSupervisor {
				base, scope = "/supervisor/team/", ` AND e.supervisor_id=$4`
				args = append(args, me)
			}
			if err := collect(`SELECT e.id, e.emp_code, trim(e.first_name||' '||e.last_name), COALESCE(g.name,''), COALESCE(d.name,''), e.status::text
				FROM employees e LEFT JOIN designations g ON g.id=e.designation_id AND g.company_id=e.company_id LEFT JOIN departments d ON d.id=e.department_id AND d.company_id=e.company_id
				WHERE e.company_id=$1`+scope+` AND (e.emp_code ILIKE $2 ESCAPE '\' OR trim(e.first_name||' '||e.last_name) ILIKE $2 ESCAPE '\' OR COALESCE(d.name,'') ILIKE $2 ESCAPE '\' OR COALESCE(g.name,'') ILIKE $2 ESCAPE '\')
				ORDER BY e.emp_code LIMIT $3`, args, func(r pgx.Rows) (Hit, error) {
				var id uuid.UUID
				var code, name, desg, dept, st string
				if err := r.Scan(&id, &code, &name, &desg, &dept, &st); err != nil {
					return Hit{}, err
				}
				sub := strings.Trim(strings.Join([]string{code, desg, dept}, " · "), " ·")
				if st == "EXITED" {
					sub += " · Exited"
				}
				return Hit{Type: "EMPLOYEE", ID: id.String(), Title: name, Subtitle: sub, Route: base + id.String()}, nil
			}); err != nil {
				return err
			}
		}
		// HR tickets: admin = all; supervisor = team's; employee = own.
		tscope, targs := "", []any{cid, like, perKind}
		route := "/admin/tickets"
		switch p.Role {
		case RoleSupervisor:
			tscope, targs = ` AND t.employee_id IN (SELECT id FROM employees WHERE company_id=$1 AND supervisor_id=$4)`, append(targs, me)
			route = "/supervisor/team"
		case RoleEmployee:
			tscope, targs = ` AND t.employee_id=$4`, append(targs, me)
			route = "/employee/tickets"
		}
		if err := collect(`SELECT t.id, t.ticket_number, t.subject, t.status FROM hr_tickets t WHERE t.company_id=$1`+tscope+` AND (t.ticket_number ILIKE $2 ESCAPE '\' OR t.subject ILIKE $2 ESCAPE '\')
			ORDER BY t.created_at DESC LIMIT $3`, targs, func(r pgx.Rows) (Hit, error) {
			var id uuid.UUID
			var num, subj, st string
			if err := r.Scan(&id, &num, &subj, &st); err != nil {
				return Hit{}, err
			}
			return Hit{Type: "TICKET", ID: id.String(), Title: num + " · " + subj, Subtitle: st, Route: route}, nil
		}); err != nil {
			return err
		}
		// Announcements: admin sees every active one; others only what is addressed to them.
		{
			ascope, aargs := ` AND a.is_active`, []any{cid, like, perKind}
			aroute := "/admin/announcements"
			if p.Role != RoleAdmin {
				ascope = ` AND a.is_active AND (a.expires_at IS NULL OR a.expires_at > $4) AND (a.target_department_id IS NULL OR a.target_department_id=(SELECT department_id FROM employees WHERE id=$5))`
				aargs = append(aargs, s.now(), me)
				aroute = "/employee/announcements"
			}
			if err := collect(`SELECT a.id, a.title, a.priority FROM announcements a WHERE a.company_id=$1`+ascope+` AND (a.title ILIKE $2 ESCAPE '\' OR a.body ILIKE $2 ESCAPE '\')
				ORDER BY a.published_at DESC LIMIT $3`, aargs, func(r pgx.Rows) (Hit, error) {
				var id uuid.UUID
				var title, pr string
				if err := r.Scan(&id, &title, &pr); err != nil {
					return Hit{}, err
				}
				sub := "Announcement"
				if pr == "URGENT" {
					sub = "Urgent announcement"
				}
				return Hit{Type: "ANNOUNCEMENT", ID: id.String(), Title: title, Subtitle: sub, Route: aroute}, nil
			}); err != nil {
				return err
			}
		}
		if p.Role == RoleEmployee {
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

package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/insight"
	"github.com/SandeepHemba/HRMS/shared/domain"
)

// InsightUnitOfWork implements insight.UnitOfWork. Insight is read-only and does not seed the
// payroll defaults.
type InsightUnitOfWork struct{ Store *Store }

var _ insight.UnitOfWork = (*InsightUnitOfWork)(nil)

func (u *InsightUnitOfWork) Do(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx insight.Tx) error) error {
	return u.Store.run(ctx, a, what, false, func(ctx context.Context, b base) error { return fn(ctx, &insightTx{b}) })
}

// insightTx implements insight.Tx. The dashboards read sibling services' tables (workforce, time,
// operations, performance) inside the caller's tenant transaction, so RLS scopes every query.
type insightTx struct{ base }

var _ insight.Tx = (*insightTx)(nil)

func (t *insightTx) CompanyToday(ctx context.Context, now time.Time) (today time.Time, err error) {
	err = t.tx.QueryRow(ctx, `SELECT ($2::timestamptz AT TIME ZONE timezone)::date FROM companies WHERE id=$1`, t.cid, now).Scan(&today)
	return
}

func (t *insightTx) Headcount(ctx context.Context) (h insight.Headcount, err error) {
	err = t.tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status='ACTIVE'), count(*) FILTER (WHERE status='ON_NOTICE'), count(*) FILTER (WHERE status='EXITED') FROM employees WHERE company_id=$1`, t.cid).
		Scan(&h.Active, &h.OnNotice, &h.Exited)
	return
}

// Attendance counts today's attendance for the employees in scope. team = nil means the whole company.
func (t *insightTx) Attendance(ctx context.Context, team *uuid.UUID, today time.Time) (a insight.AttendanceToday, err error) {
	const emp = `SELECT id FROM employees WHERE company_id=$1 AND status IN ('ACTIVE','ON_NOTICE') AND ($3::uuid IS NULL OR supervisor_id=$3)`
	err = t.tx.QueryRow(ctx, `WITH emp AS (`+emp+`), d AS (SELECT d.employee_id, d.status::text st, d.late_min FROM att_daily d JOIN emp ON emp.id=d.employee_id WHERE d.business_date=$2),
		lv AS (SELECT DISTINCT a.employee_id FROM leave_applications a JOIN emp ON emp.id=a.employee_id WHERE a.company_id=$1 AND a.status='APPROVED' AND $2 BETWEEN a.from_date AND a.to_date)
		SELECT (SELECT count(*) FROM emp),
			count(*) FILTER (WHERE st='PRESENT'), count(*) FILTER (WHERE st='HALF_DAY'), count(*) FILTER (WHERE st IN ('PRESENT','HALF_DAY') AND late_min>0),
			count(*) FILTER (WHERE st='ABSENT'), count(*) FILTER (WHERE st='AUTO_ABSENT'),
			(SELECT count(*) FROM lv),
			(SELECT count(*) FROM emp WHERE id NOT IN (SELECT employee_id FROM d) AND id NOT IN (SELECT employee_id FROM lv))
		FROM d`, t.cid, today, team).
		Scan(&a.TotalWorkforce, &a.Present, &a.HalfDay, &a.Late, &a.Absent, &a.AutoAbsent, &a.OnLeave, &a.NotCheckedIn)
	return
}

func (t *insightTx) AdminApprovals(ctx context.Context) (ap insight.Approvals, err error) {
	err = t.tx.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM leave_applications WHERE company_id=$1 AND status='PENDING'),
		(SELECT count(*) FROM att_regularizations WHERE company_id=$1 AND status='PENDING'),
		(SELECT count(*) FROM employee_loans WHERE company_id=$1 AND status='PENDING_ADMIN'),
		(SELECT count(*) FROM program_advances WHERE company_id=$1 AND status='PENDING_ADMIN'),
		(SELECT count(*) FROM expense_claims WHERE company_id=$1 AND status='PENDING_ADMIN'),
		(SELECT count(*) FROM inv_replacement_requests WHERE company_id=$1 AND status='PENDING'),
		(SELECT count(*) FROM hr_tickets WHERE company_id=$1 AND status IN ('OPEN','IN_PROGRESS'))`, t.cid).
		Scan(&ap.Leaves, &ap.Regularizations, &ap.Loans, &ap.Advances, &ap.Expenses, &ap.Replacements, &ap.OpenTickets)
	return
}

func (t *insightTx) TeamApprovals(ctx context.Context, supervisor uuid.UUID) (ap insight.Approvals, err error) {
	const team = `SELECT id FROM employees WHERE company_id=$1 AND supervisor_id=$2`
	err = t.tx.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM leave_applications WHERE company_id=$1 AND status='PENDING' AND employee_id IN (`+team+`)),
		(SELECT count(*) FROM att_regularizations WHERE company_id=$1 AND status='PENDING' AND employee_id IN (`+team+`)),
		(SELECT count(*) FROM employee_loans WHERE company_id=$1 AND status='PENDING_SUPERVISOR' AND employee_id IN (`+team+`)),
		(SELECT count(*) FROM program_advances WHERE company_id=$1 AND status='PENDING_SUPERVISOR' AND employee_id IN (`+team+`)),
		(SELECT count(*) FROM expense_claims WHERE company_id=$1 AND status='PENDING_SUPERVISOR' AND employee_id IN (`+team+`))`, t.cid, supervisor).
		Scan(&ap.Leaves, &ap.Regularizations, &ap.Loans, &ap.Advances, &ap.Expenses)
	return
}

func (t *insightTx) LatestPayroll(ctx context.Context) (*insight.PayrollSummary, error) {
	var pr insight.PayrollSummary
	err := t.tx.QueryRow(ctx, `SELECT pay_month, pay_year, status, total_employees, total_gross_paise, total_deductions_paise, total_net_paise FROM payroll_runs
		WHERE company_id=$1 ORDER BY pay_year DESC, pay_month DESC LIMIT 1`, t.cid).Scan(&pr.Month, &pr.Year, &pr.Status, &pr.Employees, &pr.Gross, &pr.Deductions, &pr.Net)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &pr, nil
}

func (t *insightTx) ActiveAppraisal(ctx context.Context, team *uuid.UUID) (*insight.Appraisal, error) {
	var a insight.Appraisal
	err := t.tx.QueryRow(ctx, `SELECT c.id, c.name, count(r.id), count(*) FILTER (WHERE r.status='COMPLETED'), count(*) FILTER (WHERE r.status='PENDING_SELF'), count(*) FILTER (WHERE r.status='PENDING_MANAGER')
		FROM review_cycles c JOIN performance_reviews r ON r.cycle_id=c.id AND r.company_id=c.company_id
		WHERE c.company_id=$1 AND c.status='ACTIVE' AND ($2::uuid IS NULL OR r.employee_id IN (SELECT id FROM employees WHERE company_id=$1 AND supervisor_id=$2))
		GROUP BY c.id, c.name, c.period_start ORDER BY c.period_start DESC LIMIT 1`, t.cid, team).Scan(&a.CycleID, &a.Cycle, &a.Total, &a.Completed, &a.PendingSelf, &a.PendingManager)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (t *insightTx) TodaySession(ctx context.Context, emp uuid.UUID, today time.Time) (*insight.SessionRow, error) {
	var s insight.SessionRow
	err := t.tx.QueryRow(ctx, `SELECT check_in_at, check_out_at, worked_min FROM att_sessions WHERE company_id=$1 AND employee_id=$2 AND business_date=$3 ORDER BY check_in_at DESC LIMIT 1`, t.cid, emp, today).
		Scan(&s.CheckInAt, &s.CheckOutAt, &s.WorkedMin)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (t *insightTx) OnLeave(ctx context.Context, emp uuid.UUID, today time.Time) (on bool, err error) {
	err = t.tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM leave_applications WHERE company_id=$1 AND employee_id=$2 AND status='APPROVED' AND $3 BETWEEN from_date AND to_date)`, t.cid, emp, today).Scan(&on)
	return
}

func (t *insightTx) LeaveBalances(ctx context.Context, emp uuid.UUID, year int) ([]insight.LeaveBalance, error) {
	rows, err := t.tx.Query(ctx, `SELECT t.code, t.name, COALESCE((SELECT sum(l.qty) FROM leave_ledger l WHERE l.company_id=$1 AND l.employee_id=$2 AND l.leave_type_id=t.id AND l.year=$3),0)::float8
		FROM leave_types t WHERE t.company_id=$1 AND t.active AND t.tracked ORDER BY t.code`, t.cid, emp, year)
	return collect(rows, err, func(r pgx.Row) (b insight.LeaveBalance, err error) {
		err = r.Scan(&b.Code, &b.Name, &b.Balance)
		return
	})
}

func (t *insightTx) EmployeeFigures(ctx context.Context, emp uuid.UUID, now time.Time) (f insight.EmployeeFigures, err error) {
	err = t.tx.QueryRow(ctx, `SELECT
		COALESCE((SELECT sum(outstanding_paise) FROM employee_loans WHERE company_id=$1 AND employee_id=$2 AND status='DISBURSED'),0)::bigint,
		(SELECT count(*) FROM expense_claims WHERE company_id=$1 AND employee_id=$2 AND status IN ('PENDING_SUPERVISOR','PENDING_ADMIN')),
		(SELECT count(*) FROM announcements a WHERE a.company_id=$1 AND a.is_active AND a.priority='URGENT' AND (a.expires_at IS NULL OR a.expires_at > $3)
			AND (a.target_department_id IS NULL OR a.target_department_id = (SELECT department_id FROM employees WHERE id=$2))),
		(SELECT count(*) FROM hr_tickets WHERE company_id=$1 AND employee_id=$2 AND status IN ('OPEN','IN_PROGRESS'))`, t.cid, emp, now).
		Scan(&f.LoanOutstanding, &f.PendingExpenses, &f.UrgentAnnouncements, &f.OpenTickets)
	return
}

// ---------------------------------------------------------------------------
// Search
// ---------------------------------------------------------------------------

func (t *insightTx) SearchEmployees(ctx context.Context, team *uuid.UUID, like string, limit int) ([]insight.EmployeeRow, error) {
	scope, args := "", []any{t.cid, like, limit}
	if team != nil {
		scope = ` AND e.supervisor_id=$4`
		args = append(args, *team)
	}
	rows, err := t.tx.Query(ctx, `SELECT e.id, e.emp_code, trim(e.first_name||' '||e.last_name), COALESCE(g.name,''), COALESCE(d.name,''), e.status::text
		FROM employees e LEFT JOIN designations g ON g.id=e.designation_id AND g.company_id=e.company_id LEFT JOIN departments d ON d.id=e.department_id AND d.company_id=e.company_id
		WHERE e.company_id=$1`+scope+` AND (e.emp_code ILIKE $2 ESCAPE '\' OR trim(e.first_name||' '||e.last_name) ILIKE $2 ESCAPE '\' OR COALESCE(d.name,'') ILIKE $2 ESCAPE '\' OR COALESCE(g.name,'') ILIKE $2 ESCAPE '\')
		ORDER BY e.emp_code LIMIT $3`, args...)
	return collect(rows, err, func(r pgx.Row) (x insight.EmployeeRow, err error) {
		err = r.Scan(&x.ID, &x.Code, &x.Name, &x.Designation, &x.Department, &x.Status)
		return
	})
}

func (t *insightTx) SearchTickets(ctx context.Context, own *uuid.UUID, like string, limit int) ([]insight.TicketRow, error) {
	scope, args := "", []any{t.cid, like, limit}
	if own != nil {
		scope = ` AND t.employee_id=$4`
		args = append(args, *own)
	}
	rows, err := t.tx.Query(ctx, `SELECT t.id, t.ticket_number, t.subject, t.status FROM hr_tickets t WHERE t.company_id=$1`+scope+` AND (t.ticket_number ILIKE $2 ESCAPE '\' OR t.subject ILIKE $2 ESCAPE '\')
		ORDER BY t.created_at DESC LIMIT $3`, args...)
	return collect(rows, err, func(r pgx.Row) (x insight.TicketRow, err error) {
		err = r.Scan(&x.ID, &x.Number, &x.Subject, &x.Status)
		return
	})
}

func (t *insightTx) SearchAnnouncements(ctx context.Context, forEmployee *uuid.UUID, now time.Time, like string, limit int) ([]insight.AnnouncementRow, error) {
	scope, args := ` AND a.is_active`, []any{t.cid, like, limit}
	if forEmployee != nil {
		scope = ` AND a.is_active AND (a.expires_at IS NULL OR a.expires_at > $4) AND (a.target_department_id IS NULL OR a.target_department_id=(SELECT department_id FROM employees WHERE id=$5))`
		args = append(args, now, *forEmployee)
	}
	rows, err := t.tx.Query(ctx, `SELECT a.id, a.title, a.priority FROM announcements a WHERE a.company_id=$1`+scope+` AND (a.title ILIKE $2 ESCAPE '\' OR a.body ILIKE $2 ESCAPE '\')
		ORDER BY a.published_at DESC LIMIT $3`, args...)
	return collect(rows, err, func(r pgx.Row) (x insight.AnnouncementRow, err error) {
		err = r.Scan(&x.ID, &x.Title, &x.Priority)
		return
	})
}

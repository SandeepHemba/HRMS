package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/domain/attnotify"
	"github.com/SandeepHemba/HRMS/shared/audit"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/domain"
)

// AttNotify implements attnotify.Repo.
type AttNotify struct{ Store *Store }

var _ attnotify.Repo = (*AttNotify)(nil)

func (r *AttNotify) Companies(ctx context.Context) (out []attnotify.Company, err error) {
	err = r.Store.DB.WithSystemTx(ctx, func(ctx context.Context, tx pgx.Tx, _ *db.Queries) error {
		rows, err := tx.Query(ctx, `SELECT id, timezone FROM companies WHERE status = 'ACTIVE'`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c attnotify.Company
			if err := rows.Scan(&c.ID, &c.Timezone); err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, err
}

func (r *AttNotify) System(ctx context.Context, fn func(ctx context.Context, tx attnotify.Tx) error) error {
	return r.Store.DB.WithSystemTx(ctx, func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
		return fn(audit.WithMeta(ctx, audit.System("")), &notifyTx{q: q, tx: tx})
	})
}

func (r *AttNotify) Do(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx attnotify.Tx) error) error {
	return r.Store.runTx(ctx, a, what, func(ctx context.Context, tx pgx.Tx, q *db.Queries) error { return fn(ctx, &notifyTx{q: q, tx: tx}) })
}

type notifyTx struct {
	q  *db.Queries
	tx pgx.Tx
}

var _ attnotify.Tx = (*notifyTx)(nil)

func (t *notifyTx) Company(ctx context.Context, id uuid.UUID) (c attnotify.Company, err error) {
	err = t.tx.QueryRow(ctx, `SELECT id, timezone FROM companies WHERE id = $1`, id).Scan(&c.ID, &c.Timezone)
	return c, nr(err)
}

func (t *notifyTx) Rules(ctx context.Context, cid uuid.UUID) (out []attnotify.Rule, err error) {
	rows, err := t.tx.Query(ctx, `SELECT notification_type, enabled, frequency, send_minute, offset_min, week_day, month_day, recipients, updated_at
		FROM attendance_notification_rules WHERE company_id = $1`, cid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r attnotify.Rule
		var wd, md int16
		if err := rows.Scan(&r.Type, &r.Enabled, &r.Frequency, &r.SendMinute, &r.OffsetMin, &wd, &md, &r.Recipients, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.WeekDay, r.MonthDay = int(wd), int(md)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (t *notifyTx) SaveRule(ctx context.Context, cid uuid.UUID, r attnotify.Rule, by uuid.UUID) error {
	var u *uuid.UUID
	if by != uuid.Nil {
		u = &by
	}
	_, err := t.tx.Exec(ctx, `INSERT INTO attendance_notification_rules (company_id, notification_type, enabled, frequency, send_minute, offset_min, week_day, month_day, recipients, updated_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (company_id, notification_type) DO UPDATE SET enabled = EXCLUDED.enabled, frequency = EXCLUDED.frequency, send_minute = EXCLUDED.send_minute,
			offset_min = EXCLUDED.offset_min, week_day = EXCLUDED.week_day, month_day = EXCLUDED.month_day, recipients = EXCLUDED.recipients, updated_by = EXCLUDED.updated_by`,
		cid, string(r.Type), r.Enabled, r.Frequency, r.SendMinute, r.OffsetMin, r.WeekDay, r.MonthDay, r.Recipients, u)
	return err
}

const dayFactsSQL = `
SELECT e.id, e.emp_code, trim(e.first_name || ' ' || e.last_name), COALESCE(e.email::text, eu.email::text, ''), e.supervisor_id, COALESCE(su.email::text, ''),
  (EXTRACT(hour FROM s.start_time) * 60 + EXTRACT(minute FROM s.start_time))::int, (EXTRACT(hour FROM s.end_time) * 60 + EXTRACT(minute FROM s.end_time))::int, s.is_overnight,
  EXTRACT(dow FROM $2::date)::smallint = ANY (s.weekly_off),
  EXISTS (SELECT 1 FROM holidays h WHERE h.company_id = e.company_id AND h.holiday_date = $2 AND h.kind = 'PUBLIC' AND (h.location_id IS NULL OR h.location_id = e.location_id)),
  EXISTS (SELECT 1 FROM leave_days ld WHERE ld.employee_id = e.id AND ld.day = $2 AND ld.active),
  EXISTS (SELECT 1 FROM att_sessions x WHERE x.employee_id = e.id AND x.business_date = $2),
  EXISTS (SELECT 1 FROM att_sessions x WHERE x.employee_id = e.id AND x.business_date = $2 AND x.state = 'OPEN'),
  COALESCE((SELECT max(x.late_min) FROM att_sessions x WHERE x.employee_id = e.id AND x.business_date = $2 AND x.state <> 'AUTO_ABSENT'), 0)::int,
  COALESCE((SELECT d.status::text FROM att_daily d WHERE d.employee_id = e.id AND d.business_date = $2), '')
FROM employees e
JOIN shifts s ON s.id = e.shift_id AND s.company_id = e.company_id
JOIN users eu ON eu.id = e.user_id
LEFT JOIN employees se ON se.id = e.supervisor_id
LEFT JOIN users su ON su.id = se.user_id
WHERE e.company_id = $1 AND e.status IN ('ACTIVE', 'ON_NOTICE') AND e.doj <= $2
ORDER BY e.emp_code`

func (t *notifyTx) DayFacts(ctx context.Context, cid uuid.UUID, date time.Time) (out []attnotify.EmpDay, err error) {
	rows, err := t.tx.Query(ctx, dayFactsSQL, cid, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e attnotify.EmpDay
		if err := rows.Scan(&e.EmployeeID, &e.EmpCode, &e.Name, &e.Email, &e.SupervisorID, &e.SupervisorEmail, &e.ShiftStartMin, &e.ShiftEndMin, &e.Overnight,
			&e.WeeklyOff, &e.Holiday, &e.OnLeave, &e.HasSession, &e.OpenSession, &e.LateMin, &e.DailyStatus); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (t *notifyTx) RegGaps(ctx context.Context, cid uuid.UUID, from, to time.Time) (out []attnotify.Gap, err error) {
	rows, err := t.tx.Query(ctx, `SELECT e.id, trim(e.first_name || ' ' || e.last_name), e.emp_code, COALESCE(e.email::text, eu.email::text, ''), COALESCE(su.email::text, ''), a.business_date
		FROM att_daily a JOIN employees e ON e.id = a.employee_id JOIN users eu ON eu.id = e.user_id
		LEFT JOIN employees se ON se.id = e.supervisor_id LEFT JOIN users su ON su.id = se.user_id
		WHERE a.company_id = $1 AND a.business_date BETWEEN $2 AND $3 AND a.status = 'AUTO_ABSENT' AND e.status IN ('ACTIVE', 'ON_NOTICE')
		  AND NOT EXISTS (SELECT 1 FROM att_regularizations r WHERE r.employee_id = a.employee_id AND r.business_date = a.business_date AND r.status IN ('PENDING', 'APPROVED'))
		ORDER BY e.emp_code, a.business_date`, cid, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var g attnotify.Gap
		if err := rows.Scan(&g.EmployeeID, &g.Name, &g.EmpCode, &g.Email, &g.SupervisorEmail, &g.Date); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (t *notifyTx) PendingRegs(ctx context.Context, cid uuid.UUID) (out []attnotify.PendingReg, err error) {
	rows, err := t.tx.Query(ctx, `SELECT e.id, trim(e.first_name || ' ' || e.last_name), e.emp_code, COALESCE(su.email::text, ''), r.business_date, r.created_at
		FROM att_regularizations r JOIN employees e ON e.id = r.employee_id
		LEFT JOIN employees se ON se.id = e.supervisor_id LEFT JOIN users su ON su.id = se.user_id
		WHERE r.company_id = $1 AND r.status = 'PENDING' ORDER BY r.created_at`, cid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p attnotify.PendingReg
		if err := rows.Scan(&p.EmployeeID, &p.Name, &p.EmpCode, &p.SupervisorEmail, &p.Date, &p.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (t *notifyTx) Report(ctx context.Context, cid uuid.UUID, from, to time.Time) (out []attnotify.ReportRow, err error) {
	rows, err := t.tx.Query(ctx, `
WITH days AS (
  SELECT e.id AS emp, ($2::date + n) AS d, s.weekly_off, e.location_id, e.company_id
  FROM employees e JOIN shifts s ON s.id = e.shift_id AND s.company_id = e.company_id
  CROSS JOIN generate_series(0, $3::date - $2::date) AS n
  WHERE e.company_id = $1 AND e.status IN ('ACTIVE', 'ON_NOTICE') AND e.doj <= ($2::date + n)
), flagged AS (
  SELECT dy.emp, dy.d,
    (EXTRACT(dow FROM dy.d)::smallint = ANY (dy.weekly_off)) AS wo,
    EXISTS (SELECT 1 FROM holidays h WHERE h.company_id = dy.company_id AND h.holiday_date = dy.d AND h.kind = 'PUBLIC' AND (h.location_id IS NULL OR h.location_id = dy.location_id)) AS ho,
    EXISTS (SELECT 1 FROM leave_days ld WHERE ld.employee_id = dy.emp AND ld.day = dy.d AND ld.active) AS lv,
    a.status::text AS st, COALESCE(a.late_min, 0) AS late
  FROM days dy LEFT JOIN att_daily a ON a.employee_id = dy.emp AND a.business_date = dy.d
)
SELECT e.id, trim(e.first_name || ' ' || e.last_name), e.emp_code, e.supervisor_id, COALESCE(trim(se.first_name || ' ' || se.last_name), ''), COALESCE(su.email::text, ''),
  count(*) FILTER (WHERE NOT f.wo AND NOT f.ho AND NOT f.lv)::int,
  count(*) FILTER (WHERE f.st = 'PRESENT')::int,
  count(*) FILTER (WHERE f.st = 'HALF_DAY')::int,
  count(*) FILTER (WHERE f.st IN ('ABSENT', 'AUTO_ABSENT'))::int,
  count(*) FILTER (WHERE f.late > 0)::int,
  count(*) FILTER (WHERE f.lv AND NOT f.wo AND NOT f.ho)::int,
  count(*) FILTER (WHERE f.st IS NULL AND NOT f.wo AND NOT f.ho AND NOT f.lv)::int
FROM flagged f JOIN employees e ON e.id = f.emp
LEFT JOIN employees se ON se.id = e.supervisor_id LEFT JOIN users su ON su.id = se.user_id
GROUP BY e.id, se.first_name, se.last_name, su.email ORDER BY e.emp_code`, cid, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var x attnotify.ReportRow
		if err := rows.Scan(&x.EmployeeID, &x.Name, &x.EmpCode, &x.SupervisorID, &x.SupervisorName, &x.SupervisorEmail, &x.WorkDays, &x.Present, &x.HalfDay, &x.Absent, &x.Late, &x.Leave, &x.NoRecord); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (t *notifyTx) AdminEmails(ctx context.Context, cid uuid.UUID) ([]string, error) {
	return t.q.ListCompanyAdminEmails(ctx, &cid)
}

func (t *notifyTx) InsertLog(ctx context.Context, e attnotify.LogEntry) (uuid.UUID, bool, error) {
	var id uuid.UUID
	err := t.tx.QueryRow(ctx, `INSERT INTO attendance_notification_logs (company_id, notification_type, trigger_event, recipient_email, recipient_role, employee_id, attendance_date, subject, status, error_message, dedupe_key)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) ON CONFLICT (company_id, dedupe_key) DO NOTHING RETURNING id`,
		e.CompanyID, string(e.Type), e.Trigger, e.Email, e.Role, e.EmployeeID, e.Date, e.Subject, e.Status, e.Error, e.DedupeKey).Scan(&id)
	if err == pgx.ErrNoRows {
		return uuid.Nil, false, nil
	}
	return id, err == nil, err
}

func (t *notifyTx) Logs(ctx context.Context, cid uuid.UUID, f attnotify.LogFilter) (out []attnotify.LogRow, total int, err error) {
	rows, err := t.tx.Query(ctx, `SELECT l.id, l.notification_type, l.trigger_event, l.recipient_email, l.recipient_role, l.employee_id, COALESCE(trim(e.first_name || ' ' || e.last_name), ''), COALESCE(e.emp_code, ''),
			to_char(l.attendance_date, 'YYYY-MM-DD'), l.channel, l.subject, l.status, l.error_message, l.sent_at, l.created_at, count(*) OVER ()
		FROM attendance_notification_logs l LEFT JOIN employees e ON e.id = l.employee_id
		WHERE l.company_id = $1
		  AND ($2::date IS NULL OR COALESCE(l.attendance_date, (l.created_at AT TIME ZONE 'Asia/Kolkata')::date) >= $2)
		  AND ($3::date IS NULL OR COALESCE(l.attendance_date, (l.created_at AT TIME ZONE 'Asia/Kolkata')::date) <= $3)
		  AND ($4 = '' OR l.notification_type = $4) AND ($5 = '' OR l.status = $5)
		  AND ($6 = '' OR l.recipient_email ILIKE '%' || $6 || '%' OR e.emp_code ILIKE '%' || $6 || '%' OR trim(e.first_name || ' ' || e.last_name) ILIKE '%' || $6 || '%')
		ORDER BY l.created_at DESC, l.id LIMIT $7 OFFSET $8`, cid, f.From, f.To, f.Type, f.Status, f.Query, f.Limit, f.Offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var x attnotify.LogRow
		if err := rows.Scan(&x.ID, &x.Type, &x.Trigger, &x.Email, &x.Role, &x.EmployeeID, &x.EmployeeName, &x.EmpCode, &x.Date, &x.Channel, &x.Subject, &x.Status, &x.Error, &x.SentAt, &x.CreatedAt, &total); err != nil {
			return nil, 0, err
		}
		out = append(out, x)
	}
	return out, total, rows.Err()
}

func (t *notifyTx) Publish(ctx context.Context, cid uuid.UUID, subject string, payload any) error {
	return publish(ctx, t.q, cid, subject, payload)
}

func (t *notifyTx) Audit(ctx context.Context, e domain.AuditEntry) error {
	return auditWith(ctx, t.q, e)
}

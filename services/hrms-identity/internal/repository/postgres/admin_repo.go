package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-identity/internal/domain/admin"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/domain"
)

// AdminUnitOfWork implements admin.UnitOfWork.
type AdminUnitOfWork struct{ Store *Store }

var _ admin.UnitOfWork = (*AdminUnitOfWork)(nil)

// Do runs fn in a tenant-scoped transaction.
func (u *AdminUnitOfWork) Do(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx admin.Tx) error) error {
	return u.Store.run(ctx, domain.ForActor(a), what, func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
		return fn(ctx, &adminTx{tx: tx, q: q})
	})
}

type adminTx struct {
	tx pgx.Tx
	q  *db.Queries
}

func (t *adminTx) Audit(ctx context.Context, e domain.AuditEntry) error {
	return auditWith(ctx, t.q, e)
}

const userCols = `id, full_name, email::text, mobile, employee_code, role::text, status::text, totp_enabled, failed_attempts, locked_until,
	(locked_until IS NOT NULL AND locked_until > now()) OR status='LOCKED', must_change_password, last_login_at, created_at`

func scanUser(r pgx.Row) (u admin.UserView, err error) {
	err = r.Scan(&u.ID, &u.FullName, &u.Email, &u.Mobile, &u.EmployeeCode, &u.Role, &u.Status, &u.TOTPEnabled, &u.FailedAttempts, &u.LockedUntil, &u.Locked,
		&u.MustChangePassword, &u.LastLoginAt, &u.CreatedAt)
	return
}

func (t *adminTx) ListUsers(ctx context.Context, cid uuid.UUID, f admin.UserFilter) ([]admin.UserView, int, error) {
	const where = ` WHERE company_id=$1 AND ($2='' OR role::text=$2) AND ($3='' OR status::text=$3)
			AND ($4='' OR full_name ILIKE '%'||$4||'%' OR email::text ILIKE '%'||$4||'%' OR employee_code ILIKE '%'||$4||'%' OR mobile ILIKE '%'||$4||'%')
			AND (NOT $5 OR status='LOCKED' OR (locked_until IS NOT NULL AND locked_until > now()))`
	var total int
	if err := t.tx.QueryRow(ctx, `SELECT count(*) FROM users`+where, cid, f.Role, f.Status, f.Q, f.Locked).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := t.tx.Query(ctx, `SELECT `+userCols+` FROM users`+where+` ORDER BY full_name, id LIMIT $6 OFFSET $7`, cid, f.Role, f.Status, f.Q, f.Locked, f.Size, (f.Page-1)*f.Size)
	if err != nil {
		return nil, total, err
	}
	defer rows.Close()
	var out []admin.UserView
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return out, total, err
		}
		out = append(out, u)
	}
	return out, total, rows.Err()
}

func (t *adminTx) LockUser(ctx context.Context, id, cid uuid.UUID) (admin.UserView, error) {
	u, err := scanUser(t.tx.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, cid))
	return u, noRows(err)
}

func (t *adminTx) User(ctx context.Context, id uuid.UUID) (admin.UserView, error) {
	u, err := scanUser(t.tx.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE id=$1`, id))
	return u, noRows(err)
}

func (t *adminTx) CountOtherActiveAdmins(ctx context.Context, cid, exclude uuid.UUID) (int, error) {
	var n int
	err := t.tx.QueryRow(ctx, `SELECT count(*) FROM users WHERE company_id=$1 AND role='COMPANY_ADMIN' AND status='ACTIVE' AND id<>$2`, cid, exclude).Scan(&n)
	return n, err
}

func (t *adminTx) CountOpenReports(ctx context.Context, userID uuid.UUID) (int, error) {
	var n int
	err := t.tx.QueryRow(ctx, `SELECT count(*) FROM employees e JOIN employees s ON s.id=e.supervisor_id WHERE s.user_id=$1 AND e.status<>'EXITED'`, userID).Scan(&n)
	return n, err
}

func (t *adminTx) SetUserRole(ctx context.Context, id uuid.UUID, role string) error {
	return t.q.SetUserRole(ctx, db.SetUserRoleParams{ID: id, Role: db.UserRole(role)})
}

func (t *adminTx) ClearLockout(ctx context.Context, id uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `UPDATE users SET failed_attempts=0, locked_until=NULL, status=CASE WHEN status='LOCKED' THEN 'ACTIVE'::user_status ELSE status END WHERE id=$1`, id)
	return err
}

func (t *adminTx) SetPassword(ctx context.Context, id uuid.UUID, hash string, mustChange bool) error {
	return t.q.SetPassword(ctx, db.SetPasswordParams{ID: id, PasswordHash: hash, MustChange: mustChange})
}

func (t *adminTx) ResetTOTP(ctx context.Context, id uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `UPDATE users SET totp_enabled=false, totp_secret_enc=NULL WHERE id=$1`, id)
	return err
}

func (t *adminTx) RevokeSessions(ctx context.Context, userID uuid.UUID, reason string) ([]string, error) {
	ids, err := t.q.RevokeUserSessions(ctx, db.RevokeUserSessionsParams{UserID: userID, RevokedReason: &reason})
	if err != nil {
		return nil, err
	}
	return idStrings(ids), nil
}

func (t *adminTx) RoleUserCounts(ctx context.Context, cid uuid.UUID) (map[string]int, error) {
	counts := map[string]int{}
	rows, err := t.tx.Query(ctx, `SELECT role::text, count(*) FROM users WHERE company_id=$1 GROUP BY 1`, cid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r string
		var n int
		if err := rows.Scan(&r, &n); err != nil {
			return nil, err
		}
		counts[r] = n
	}
	return counts, rows.Err()
}

func (t *adminTx) RolePermissions(ctx context.Context) ([]admin.RolePermission, error) {
	rows, err := t.tx.Query(ctx, `SELECT rp.role::text, p.code, p.description FROM role_permissions rp JOIN permissions p ON p.code=rp.permission_code
			ORDER BY array_position(ARRAY['PLATFORM_ADMIN','COMPANY_ADMIN','SUPERVISOR','EMPLOYEE'], rp.role::text), p.code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []admin.RolePermission
	for rows.Next() {
		var r admin.RolePermission
		if err := rows.Scan(&r.Role, &r.Code, &r.Description); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (t *adminTx) AuditLogs(ctx context.Context, f admin.AuditFilter) ([]admin.AuditRow, int, error) {
	const where = ` WHERE ($1::timestamptz IS NULL OR a.created_at >= $1) AND ($2::timestamptz IS NULL OR a.created_at < $2)
			AND ($3::uuid IS NULL OR a.actor_user_id = $3) AND ($4='' OR a.entity_type = $4) AND ($5='' OR a.action = $5)
			AND ($6='' OR a.entity_id = $6) AND ($7='' OR a.action ILIKE '%'||$7||'%' OR a.entity_type ILIKE '%'||$7||'%' OR a.entity_id ILIKE '%'||$7||'%' OR u.full_name ILIKE '%'||$7||'%')`
	const from = ` FROM audit_logs a LEFT JOIN users u ON u.id = a.actor_user_id`
	var total int
	if err := t.tx.QueryRow(ctx, `SELECT count(*)`+from+where, f.From, f.To, f.ActorID, f.EntityType, f.Action, f.EntID, f.Q).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := t.tx.Query(ctx, `SELECT a.id, a.created_at, a.actor_user_id::text, u.full_name, a.actor_role, a.action, a.entity_type, a.entity_id,
			a.previous_values, a.new_values, a.reason, host(a.ip_address), a.user_agent`+from+where+` ORDER BY a.created_at DESC, a.id LIMIT $8 OFFSET $9`,
		f.From, f.To, f.ActorID, f.EntityType, f.Action, f.EntID, f.Q, f.Size, (f.Page-1)*f.Size)
	if err != nil {
		return nil, total, err
	}
	defer rows.Close()
	var out []admin.AuditRow
	for rows.Next() {
		var r admin.AuditRow
		if err := rows.Scan(&r.ID, &r.At, &r.ActorID, &r.ActorName, &r.ActorRole, &r.Action, &r.EntityType, &r.EntityID, &r.Previous, &r.New, &r.Reason, &r.IP, &r.UserAgent); err != nil {
			return out, total, err
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

func (t *adminTx) AuditFacets(ctx context.Context) (*admin.Facets, error) {
	out := &admin.Facets{Actions: []string{}, EntityTypes: []string{}}
	for _, c := range []struct {
		col string
		dst *[]string
	}{{"action", &out.Actions}, {"entity_type", &out.EntityTypes}} {
		rows, err := t.tx.Query(ctx, `SELECT DISTINCT `+c.col+` FROM audit_logs ORDER BY 1 LIMIT 500`)
		if err != nil {
			return out, err
		}
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				rows.Close()
				return out, err
			}
			*c.dst = append(*c.dst, v)
		}
		rows.Close()
	}
	return out, nil
}

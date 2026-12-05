// Package admin is the company administrator's view of identity: user accounts, role
// permissions and the audit trail. Every change is audited in the same transaction.
package admin

import (
	"context"
	"crypto/rand"
	"math/big"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/audit"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
	"github.com/SandeepHemba/HRMS/shared/platform/crypto"
	"github.com/SandeepHemba/HRMS/shared/platform/postgres"
	"github.com/SandeepHemba/HRMS/shared/platform/redis"
)

type Service struct {
	DB    *postgres.DB
	Redis *redis.Client
}

type UserView struct {
	ID                 uuid.UUID  `json:"id"`
	FullName           string     `json:"full_name"`
	Email              *string    `json:"email"`
	Mobile             *string    `json:"mobile"`
	EmployeeCode       *string    `json:"employee_code"`
	Role               string     `json:"role"`
	Status             string     `json:"status"`
	TOTPEnabled        bool       `json:"totp_enabled"`
	FailedAttempts     int        `json:"failed_attempts"`
	LockedUntil        *time.Time `json:"locked_until"`
	Locked             bool       `json:"locked"`
	MustChangePassword bool       `json:"must_change_password"`
	LastLoginAt        *time.Time `json:"last_login_at"`
	CreatedAt          time.Time  `json:"created_at"`
}

const userCols = `id, full_name, email::text, mobile, employee_code, role::text, status::text, totp_enabled, failed_attempts, locked_until,
	(locked_until IS NOT NULL AND locked_until > now()) OR status='LOCKED', must_change_password, last_login_at, created_at`

func scanUser(r pgx.Row) (u UserView, err error) {
	err = r.Scan(&u.ID, &u.FullName, &u.Email, &u.Mobile, &u.EmployeeCode, &u.Role, &u.Status, &u.TOTPEnabled, &u.FailedAttempts, &u.LockedUntil, &u.Locked,
		&u.MustChangePassword, &u.LastLoginAt, &u.CreatedAt)
	return
}

type UserFilter struct {
	Q, Role, Status string
	Locked          bool
	Page, Size      int
}

type UserPage struct {
	Items []UserView `json:"items"`
	Total int        `json:"total"`
	Page  int        `json:"page"`
	Size  int        `json:"page_size"`
}

func page(p, s int) (int, int) {
	if p < 1 {
		p = 1
	}
	if s < 1 || s > httpx.MaxPageSize {
		s = httpx.DefaultPageSize
	}
	return p, s
}

func (s *Service) tenant(p middleware.Principal) (uuid.UUID, error) {
	if p.CompanyID == nil {
		return uuid.Nil, httpx.Forbidden("a company context is required")
	}
	return *p.CompanyID, nil
}

func (s *Service) ListUsers(ctx context.Context, p middleware.Principal, f UserFilter) (*UserPage, error) {
	cid, err := s.tenant(p)
	if err != nil {
		return nil, err
	}
	f.Page, f.Size = page(f.Page, f.Size)
	out := &UserPage{Items: []UserView{}, Page: f.Page, Size: f.Size}
	err = s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, tx pgx.Tx, _ *db.Queries) error {
		const where = ` WHERE company_id=$1 AND ($2='' OR role::text=$2) AND ($3='' OR status::text=$3)
			AND ($4='' OR full_name ILIKE '%'||$4||'%' OR email::text ILIKE '%'||$4||'%' OR employee_code ILIKE '%'||$4||'%' OR mobile ILIKE '%'||$4||'%')
			AND (NOT $5 OR status='LOCKED' OR (locked_until IS NOT NULL AND locked_until > now()))`
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM users`+where, cid, f.Role, f.Status, f.Q, f.Locked).Scan(&out.Total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+userCols+` FROM users`+where+` ORDER BY full_name, id LIMIT $6 OFFSET $7`, cid, f.Role, f.Status, f.Q, f.Locked, f.Size, (f.Page-1)*f.Size)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			u, err := scanUser(rows)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, u)
		}
		return rows.Err()
	})
	return out, err
}

func (s *Service) revoke(ctx context.Context, q *db.Queries, userID uuid.UUID, reason string) error {
	ids, err := q.RevokeUserSessions(ctx, db.RevokeUserSessionsParams{UserID: userID, RevokedReason: &reason})
	if err != nil {
		return err
	}
	sids := make([]string, len(ids))
	for i, id := range ids {
		sids[i] = id.String()
	}
	return s.Redis.DropSessions(ctx, sids...)
}

// mutate loads the user FOR UPDATE inside the tenant transaction, runs fn, audits and returns the fresh view.
func (s *Service) mutate(ctx context.Context, p middleware.Principal, id uuid.UUID, action, reason string, fn func(ctx context.Context, tx pgx.Tx, q *db.Queries, cur UserView) (any, error)) (out UserView, err error) {
	cid, err := s.tenant(p)
	if err != nil {
		return out, err
	}
	err = s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
		cur, err := scanUser(tx.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, cid))
		if err == pgx.ErrNoRows {
			return httpx.NotFound("user not found")
		}
		if err != nil {
			return err
		}
		extra, err := fn(ctx, tx, q, cur)
		if err != nil {
			return err
		}
		if out, err = scanUser(tx.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE id=$1`, id)); err != nil {
			return err
		}
		return audit.Record(ctx, q, audit.Entry{CompanyID: &cid, Action: action, EntityType: "user", EntityID: id.String(),
			Previous: map[string]any{"role": cur.Role, "status": cur.Status, "totp_enabled": cur.TOTPEnabled, "locked": cur.Locked},
			New:      map[string]any{"role": out.Role, "status": out.Status, "totp_enabled": out.TOTPEnabled, "locked": out.Locked, "detail": extra}, Reason: reason})
	})
	return out, postgres.MapError(err, "user")
}

type RoleInput struct {
	Role   string `json:"role" binding:"required,oneof=EMPLOYEE SUPERVISOR COMPANY_ADMIN"`
	Reason string `json:"reason" binding:"max=300"`
}

// SetRole changes a company user's role. It never touches your own account, never removes the
// last administrator, and never demotes a supervisor who still has direct reports.
func (s *Service) SetRole(ctx context.Context, p middleware.Principal, id uuid.UUID, in RoleInput) (UserView, error) {
	if id == p.UserID {
		return UserView{}, httpx.Conflict("you cannot change your own role")
	}
	return s.mutate(ctx, p, id, "USER_ROLE_CHANGED", in.Reason, func(ctx context.Context, tx pgx.Tx, q *db.Queries, cur UserView) (any, error) {
		if cur.Role == in.Role {
			return nil, httpx.Conflict("the user already has this role")
		}
		if cur.Role == "PLATFORM_ADMIN" {
			return nil, httpx.Forbidden("platform administrators are managed by the platform")
		}
		if cur.Role == "COMPANY_ADMIN" {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM users WHERE company_id=$1 AND role='COMPANY_ADMIN' AND status='ACTIVE' AND id<>$2`, *p.CompanyID, id).Scan(&n); err != nil {
				return nil, err
			}
			if n == 0 {
				return nil, httpx.Conflict("the company needs at least one active administrator")
			}
		}
		if cur.Role == "SUPERVISOR" {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM employees e JOIN employees s ON s.id=e.supervisor_id WHERE s.user_id=$1 AND e.status<>'EXITED'`, id).Scan(&n); err != nil {
				return nil, err
			}
			if n > 0 {
				return nil, httpx.Conflict("reassign the supervisor's direct reports first")
			}
		}
		if err := q.SetUserRole(ctx, db.SetUserRoleParams{ID: id, Role: db.UserRole(in.Role)}); err != nil {
			return nil, err
		}
		return nil, s.revoke(ctx, q, id, "role changed")
	})
}

// Unlock clears the failed-attempt counter and any lockout.
func (s *Service) Unlock(ctx context.Context, p middleware.Principal, id uuid.UUID) (UserView, error) {
	return s.mutate(ctx, p, id, "USER_UNLOCKED", "", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cur UserView) (any, error) {
		_, err := tx.Exec(ctx, `UPDATE users SET failed_attempts=0, locked_until=NULL, status=CASE WHEN status='LOCKED' THEN 'ACTIVE'::user_status ELSE status END WHERE id=$1`, id)
		return nil, err
	})
}

type TempPassword struct {
	UserView
	TemporaryPassword string `json:"temporary_password"`
}

func tempPassword() (string, error) {
	const lower, upper, digit = "abcdefghijkmnpqrstuvwxyz", "ABCDEFGHJKLMNPQRSTUVWXYZ", "23456789"
	all := lower + upper + digit
	pick := func(set string) (byte, error) {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(set))))
		if err != nil {
			return 0, err
		}
		return set[n.Int64()], nil
	}
	b := make([]byte, 12)
	for i := range b {
		set := all
		if i < 3 {
			set = []string{lower, upper, digit}[i]
		}
		c, err := pick(set)
		if err != nil {
			return "", err
		}
		b[i] = c
	}
	for i := len(b) - 1; i > 0; i-- {
		j, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return "", err
		}
		b[i], b[j.Int64()] = b[j.Int64()], b[i]
	}
	return string(b), nil
}

// ResetPassword issues a one-time temporary password, forces a change at next sign-in,
// clears any lockout and signs the user out everywhere.
func (s *Service) ResetPassword(ctx context.Context, p middleware.Principal, id uuid.UUID) (*TempPassword, error) {
	tmp, err := tempPassword()
	if err != nil {
		return nil, httpx.Internal(err)
	}
	hash, err := crypto.HashPassword(tmp, crypto.DefaultPasswordParams)
	if err != nil {
		return nil, httpx.Internal(err)
	}
	v, err := s.mutate(ctx, p, id, "USER_PASSWORD_RESET", "", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cur UserView) (any, error) {
		if cur.Role == "PLATFORM_ADMIN" {
			return nil, httpx.Forbidden("platform administrators are managed by the platform")
		}
		if err := q.SetPassword(ctx, db.SetPasswordParams{ID: id, PasswordHash: hash, MustChange: true}); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET failed_attempts=0, locked_until=NULL, status=CASE WHEN status='LOCKED' THEN 'ACTIVE'::user_status ELSE status END WHERE id=$1`, id); err != nil {
			return nil, err
		}
		return nil, s.revoke(ctx, q, id, "password reset by admin")
	})
	if err != nil {
		return nil, err
	}
	return &TempPassword{UserView: v, TemporaryPassword: tmp}, nil
}

// DisableTOTP removes a user's second factor (lost device). Roles that enforce TOTP must
// enrol again at the next sign-in; enabling is always done by the user with their own authenticator.
func (s *Service) DisableTOTP(ctx context.Context, p middleware.Principal, id uuid.UUID, reason string) (UserView, error) {
	if id == p.UserID {
		return UserView{}, httpx.Conflict("use your own security settings to change your two-factor setup")
	}
	return s.mutate(ctx, p, id, "USER_TOTP_RESET", reason, func(ctx context.Context, tx pgx.Tx, q *db.Queries, cur UserView) (any, error) {
		if !cur.TOTPEnabled {
			return nil, httpx.Conflict("two-factor is not enabled for this user")
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET totp_enabled=false, totp_secret_enc=NULL WHERE id=$1`, id); err != nil {
			return nil, err
		}
		return nil, s.revoke(ctx, q, id, "two-factor reset by admin")
	})
}

// ---- roles ----

type PermissionView struct {
	Code        string `json:"code"`
	Description string `json:"description"`
}

type RoleView struct {
	Role        string           `json:"role"`
	Users       int              `json:"users"`
	Permissions []PermissionView `json:"permissions"`
}

// Roles lists every role with its permissions and, for company administrators, the head-count.
func (s *Service) Roles(ctx context.Context, p middleware.Principal) ([]RoleView, error) {
	out := []RoleView{}
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, tx pgx.Tx, _ *db.Queries) error {
		counts := map[string]int{}
		if p.CompanyID != nil {
			rows, err := tx.Query(ctx, `SELECT role::text, count(*) FROM users WHERE company_id=$1 GROUP BY 1`, *p.CompanyID)
			if err != nil {
				return err
			}
			for rows.Next() {
				var r string
				var n int
				if err := rows.Scan(&r, &n); err != nil {
					rows.Close()
					return err
				}
				counts[r] = n
			}
			rows.Close()
		}
		rows, err := tx.Query(ctx, `SELECT rp.role::text, p.code, p.description FROM role_permissions rp JOIN permissions p ON p.code=rp.permission_code
			ORDER BY array_position(ARRAY['PLATFORM_ADMIN','COMPANY_ADMIN','SUPERVISOR','EMPLOYEE'], rp.role::text), p.code`)
		if err != nil {
			return err
		}
		defer rows.Close()
		idx := map[string]int{}
		for _, r := range []string{"PLATFORM_ADMIN", "COMPANY_ADMIN", "SUPERVISOR", "EMPLOYEE"} {
			idx[r] = len(out)
			out = append(out, RoleView{Role: r, Users: counts[r], Permissions: []PermissionView{}})
		}
		for rows.Next() {
			var r string
			var pv PermissionView
			if err := rows.Scan(&r, &pv.Code, &pv.Description); err != nil {
				return err
			}
			out[idx[r]].Permissions = append(out[idx[r]].Permissions, pv)
		}
		return rows.Err()
	})
	if p.CompanyID != nil { // company users never see the platform tier
		kept := out[:0]
		for _, r := range out {
			if r.Role != "PLATFORM_ADMIN" {
				kept = append(kept, r)
			}
		}
		out = kept
	}
	return out, err
}

// ---- audit viewer ----

type AuditFilter struct {
	From, To                  *time.Time // To is exclusive
	ActorID                   *uuid.UUID
	EntityType, Action, EntID string
	Q                         string
	Page, Size                int
}

type AuditRow struct {
	ID         uuid.UUID `json:"id"`
	At         time.Time `json:"created_at"`
	ActorID    *string   `json:"actor_user_id"`
	ActorName  *string   `json:"actor_name"`
	ActorRole  string    `json:"actor_role"`
	Action     string    `json:"action"`
	EntityType string    `json:"entity_type"`
	EntityID   string    `json:"entity_id"`
	Previous   any       `json:"previous_values"`
	New        any       `json:"new_values"`
	Reason     *string   `json:"reason"`
	IP         *string   `json:"ip_address"`
	UserAgent  *string   `json:"user_agent"`
}

type AuditPage struct {
	Items []AuditRow `json:"items"`
	Total int        `json:"total"`
	Page  int        `json:"page"`
	Size  int        `json:"page_size"`
}

func (s *Service) AuditLogs(ctx context.Context, p middleware.Principal, f AuditFilter) (*AuditPage, error) {
	f.Page, f.Size = page(f.Page, f.Size)
	out := &AuditPage{Items: []AuditRow{}, Page: f.Page, Size: f.Size}
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, tx pgx.Tx, _ *db.Queries) error {
		const where = ` WHERE ($1::timestamptz IS NULL OR a.created_at >= $1) AND ($2::timestamptz IS NULL OR a.created_at < $2)
			AND ($3::uuid IS NULL OR a.actor_user_id = $3) AND ($4='' OR a.entity_type = $4) AND ($5='' OR a.action = $5)
			AND ($6='' OR a.entity_id = $6) AND ($7='' OR a.action ILIKE '%'||$7||'%' OR a.entity_type ILIKE '%'||$7||'%' OR a.entity_id ILIKE '%'||$7||'%' OR u.full_name ILIKE '%'||$7||'%')`
		const from = ` FROM audit_logs a LEFT JOIN users u ON u.id = a.actor_user_id`
		if err := tx.QueryRow(ctx, `SELECT count(*)`+from+where, f.From, f.To, f.ActorID, f.EntityType, f.Action, f.EntID, f.Q).Scan(&out.Total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT a.id, a.created_at, a.actor_user_id::text, u.full_name, a.actor_role, a.action, a.entity_type, a.entity_id,
			a.previous_values, a.new_values, a.reason, host(a.ip_address), a.user_agent`+from+where+` ORDER BY a.created_at DESC, a.id LIMIT $8 OFFSET $9`,
			f.From, f.To, f.ActorID, f.EntityType, f.Action, f.EntID, f.Q, f.Size, (f.Page-1)*f.Size)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r AuditRow
			if err := rows.Scan(&r.ID, &r.At, &r.ActorID, &r.ActorName, &r.ActorRole, &r.Action, &r.EntityType, &r.EntityID, &r.Previous, &r.New, &r.Reason, &r.IP, &r.UserAgent); err != nil {
				return err
			}
			out.Items = append(out.Items, r)
		}
		return rows.Err()
	})
	return out, err
}

type Facets struct {
	Actions     []string `json:"actions"`
	EntityTypes []string `json:"entity_types"`
}

// AuditFacets feeds the viewer's filter drop-downs.
func (s *Service) AuditFacets(ctx context.Context, p middleware.Principal) (*Facets, error) {
	out := &Facets{Actions: []string{}, EntityTypes: []string{}}
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, tx pgx.Tx, _ *db.Queries) error {
		for _, c := range []struct {
			col string
			dst *[]string
		}{{"action", &out.Actions}, {"entity_type", &out.EntityTypes}} {
			rows, err := tx.Query(ctx, `SELECT DISTINCT `+c.col+` FROM audit_logs ORDER BY 1 LIMIT 500`)
			if err != nil {
				return err
			}
			for rows.Next() {
				var v string
				if err := rows.Scan(&v); err != nil {
					rows.Close()
					return err
				}
				*c.dst = append(*c.dst, v)
			}
			rows.Close()
		}
		return nil
	})
	_ = strings.TrimSpace
	return out, err
}

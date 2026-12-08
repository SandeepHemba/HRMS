package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-identity/internal/domain/auth"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/events"
	"github.com/SandeepHemba/HRMS/shared/outbox"
)

// AuthUnitOfWork implements auth.UnitOfWork.
type AuthUnitOfWork struct{ Store *Store }

var _ auth.UnitOfWork = (*AuthUnitOfWork)(nil)

// Do runs fn in a transaction in the given scope.
func (u *AuthUnitOfWork) Do(ctx context.Context, scope domain.Scope, fn func(ctx context.Context, tx auth.Tx) error) error {
	return u.Store.run(ctx, scope, "", func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
		return fn(ctx, &authTx{tx: tx, q: q})
	})
}

type authTx struct {
	tx pgx.Tx
	q  *db.Queries
}

func userOf(u db.User) auth.User {
	return auth.User{ID: u.ID, CompanyID: u.CompanyID, Role: string(u.Role), Status: string(u.Status), FullName: u.FullName, Email: u.Email,
		Mobile: u.Mobile, EmployeeCode: u.EmployeeCode, PasswordHash: u.PasswordHash, MustChangePassword: u.MustChangePassword,
		TOTPSecretEnc: u.TotpSecretEnc, TOTPEnabled: u.TotpEnabled, FailedAttempts: u.FailedAttempts, LockedUntil: u.LockedUntil}
}

func idStrings(ids []uuid.UUID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return out
}

func (t *authTx) Audit(ctx context.Context, e domain.AuditEntry) error { return auditWith(ctx, t.q, e) }

func (t *authTx) CompanyByCode(ctx context.Context, code string) (*auth.Company, error) {
	c, err := t.q.GetCompanyByCode(ctx, code)
	if err == pgx.ErrNoRows {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return &auth.Company{ID: c.ID, Status: string(c.Status)}, nil
}

func (t *authTx) CompanyByID(ctx context.Context, id uuid.UUID) (auth.Company, error) {
	c, err := t.q.GetCompanyByID(ctx, id)
	return auth.Company{ID: c.ID, Status: string(c.Status)}, err
}

func (t *authTx) FindUserForLogin(ctx context.Context, f auth.FindUser) (*auth.User, error) {
	u, err := t.q.FindUserForLogin(ctx, db.FindUserForLoginParams{CompanyID: f.CompanyID, Email: f.Email, Mobile: f.Mobile, EmployeeCode: f.EmpCode})
	if err == pgx.ErrNoRows {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	v := userOf(u)
	return &v, nil
}

func (t *authTx) UserByID(ctx context.Context, id uuid.UUID) (auth.User, error) {
	u, err := t.q.GetUserByID(ctx, id)
	return userOf(u), noRows(err)
}

func (t *authTx) UserByIDForUpdate(ctx context.Context, id uuid.UUID) (auth.User, error) {
	u, err := t.q.GetUserByIDForUpdate(ctx, id)
	return userOf(u), noRows(err)
}

func (t *authTx) RecordLoginFailure(ctx context.Context, id uuid.UUID, maxAttempts, lockSeconds int32) (auth.FailureResult, error) {
	r, err := t.q.RecordLoginFailure(ctx, db.RecordLoginFailureParams{ID: id, MaxAttempts: maxAttempts, LockSeconds: lockSeconds})
	return auth.FailureResult{Attempts: r.FailedAttempts, LockedUntil: r.LockedUntil}, err
}

func (t *authTx) RecordLoginSuccess(ctx context.Context, id uuid.UUID) error {
	return t.q.RecordLoginSuccess(ctx, id)
}

func (t *authTx) SetPasswordHash(ctx context.Context, id uuid.UUID, hash string) error {
	_, err := t.tx.Exec(ctx, `UPDATE users SET password_hash = $2 WHERE id = $1`, id, hash)
	return err
}

func (t *authTx) SetPassword(ctx context.Context, id uuid.UUID, hash string, mustChange bool) error {
	return t.q.SetPassword(ctx, db.SetPasswordParams{ID: id, PasswordHash: hash, MustChange: mustChange})
}

func (t *authTx) RecentPasswordHashes(ctx context.Context, userID uuid.UUID, n int) ([]string, error) {
	rows, err := t.tx.Query(ctx, `SELECT password_hash FROM password_history WHERE user_id=$1 ORDER BY id DESC LIMIT $2`, userID, n)
	if err != nil {
		return nil, err
	}
	var hashes []string
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			rows.Close()
			return nil, err
		}
		hashes = append(hashes, h)
	}
	rows.Close()
	return hashes, rows.Err()
}

func (t *authTx) CreateSession(ctx context.Context, s auth.NewSession) error {
	_, err := t.q.CreateSession(ctx, db.CreateSessionParams{ID: s.ID, CompanyID: s.CompanyID, UserID: s.UserID, FamilyID: s.FamilyID,
		RefreshTokenHash: s.RefreshTokenHash, UserAgent: s.UserAgent, IpAddress: s.IP, TotpSetupPending: s.TOTPSetupPending, ExpiresAt: s.ExpiresAt})
	return err
}

func (t *authTx) SessionByTokenHash(ctx context.Context, hash []byte) (*auth.StoredSession, error) {
	s, err := t.q.GetSessionByTokenHashForUpdate(ctx, hash)
	if err == pgx.ErrNoRows {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return &auth.StoredSession{ID: s.ID, CompanyID: s.CompanyID, UserID: s.UserID, FamilyID: s.FamilyID, RevokedAt: s.RevokedAt, ExpiresAt: s.ExpiresAt}, nil
}

func (t *authTx) RevokeSession(ctx context.Context, id uuid.UUID, reason string) error {
	return t.q.RevokeSession(ctx, db.RevokeSessionParams{ID: id, RevokedReason: &reason})
}

func (t *authTx) RevokeFamily(ctx context.Context, family uuid.UUID, reason string) ([]string, error) {
	ids, err := t.q.RevokeSessionFamily(ctx, db.RevokeSessionFamilyParams{FamilyID: family, RevokedReason: &reason})
	if err != nil {
		return nil, err
	}
	return idStrings(ids), nil
}

func (t *authTx) RevokeUserSessions(ctx context.Context, userID uuid.UUID, reason string) ([]string, error) {
	ids, err := t.q.RevokeUserSessions(ctx, db.RevokeUserSessionsParams{UserID: userID, RevokedReason: &reason})
	if err != nil {
		return nil, err
	}
	return idStrings(ids), nil
}

func (t *authTx) ClearSessionTOTPPending(ctx context.Context, userID uuid.UUID) error {
	return t.q.ClearSessionTOTPPending(ctx, userID)
}

func (t *authTx) SetTOTPSecret(ctx context.Context, id uuid.UUID, enc []byte) error {
	return t.q.SetTOTPSecret(ctx, db.SetTOTPSecretParams{ID: id, TotpSecretEnc: enc})
}

func (t *authTx) EnableTOTP(ctx context.Context, id uuid.UUID) error { return t.q.EnableTOTP(ctx, id) }
func (t *authTx) DisableTOTP(ctx context.Context, id uuid.UUID) error {
	return t.q.DisableTOTP(ctx, id)
}

func (t *authTx) CountPlatformAdmins(ctx context.Context) (int64, error) {
	return t.q.CountPlatformAdmins(ctx)
}

func (t *authTx) CreatePlatformAdmin(ctx context.Context, name, email, hash string) (uuid.UUID, error) {
	u, err := t.q.CreateUser(ctx, db.CreateUserParams{Role: db.UserRolePLATFORMADMIN, Status: db.UserStatusACTIVE, FullName: name, Email: &email,
		PasswordHash: hash, MustChangePassword: true})
	return u.ID, err
}

func (t *authTx) EnqueuePasswordReset(ctx context.Context, companyID *uuid.UUID, ev events.PasswordResetEvent) error {
	return outbox.Enqueue(ctx, t.q, companyID, events.SubjectPasswordReset, ev)
}

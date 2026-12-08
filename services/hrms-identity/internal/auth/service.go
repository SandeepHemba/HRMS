// Package auth implements multi-identifier login, token rotation, logout and TOTP.
package auth

import (
	"context"
	"errors"
	"fmt"
	"github.com/SandeepHemba/HRMS/shared/identity"
	"log/slog"
	"net/netip"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"

	"github.com/SandeepHemba/HRMS/shared/audit"
	"github.com/SandeepHemba/HRMS/shared/config"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
	"github.com/SandeepHemba/HRMS/shared/platform/crypto"
	"github.com/SandeepHemba/HRMS/shared/platform/postgres"
	"github.com/SandeepHemba/HRMS/shared/platform/redis"
	"github.com/SandeepHemba/HRMS/shared/token"
)

type Service struct {
	DB     *postgres.DB
	Redis  *redis.Client
	Tokens *token.Manager
	Cipher *crypto.FieldCipher
	Cfg    config.Auth
	Log    *slog.Logger

	pwParams  crypto.PasswordParams
	dummyHash string // verified against when the account does not exist (timing equalisation)
}

func NewService(d *postgres.DB, r *redis.Client, t *token.Manager, c *crypto.FieldCipher, cfg config.Auth, log *slog.Logger) (*Service, error) {
	if cfg.TOTPIssuer == "" {
		cfg.TOTPIssuer = "HRMS"
	}
	s := &Service{DB: d, Redis: r, Tokens: t, Cipher: c, Cfg: cfg, Log: log, pwParams: crypto.DefaultPasswordParams}
	h, err := crypto.HashPassword("dummy-password-for-timing", s.pwParams)
	if err != nil {
		return nil, err
	}
	s.dummyHash = h
	return s, nil
}

// HashPassword hashes with the service's current cost parameters.
func (s *Service) HashPassword(p string) (string, error) { return crypto.HashPassword(p, s.pwParams) }

type LoginInput struct {
	CompanyCode string // empty => platform administrator login
	Identifier  string // email | employee id | mobile
	Password    string
	TOTPCode    string
	UserAgent   string
	IP          *netip.Addr
}

type UserView struct {
	ID                 uuid.UUID  `json:"id"`
	CompanyID          *uuid.UUID `json:"company_id,omitempty"`
	Role               string     `json:"role"`
	FullName           string     `json:"full_name"`
	Email              *string    `json:"email,omitempty"`
	Mobile             *string    `json:"mobile,omitempty"`
	EmployeeCode       *string    `json:"employee_code,omitempty"`
	TOTPEnabled        bool       `json:"totp_enabled"`
	MustChangePassword bool       `json:"must_change_password"`
}

type Session struct {
	AccessToken            string    `json:"access_token"`
	AccessExpiresAt        time.Time `json:"access_expires_at"`
	RefreshToken           string    `json:"refresh_token"`
	RefreshExpiresAt       time.Time `json:"refresh_expires_at"`
	TOTPSetupRequired      bool      `json:"totp_setup_required"`
	PasswordChangeRequired bool      `json:"password_change_required"`
	User                   UserView  `json:"user"`
}

// genericAuthMsg is returned for every failed sign-in (unknown user, wrong password, inactive, locked)
// so the response never reveals whether an account exists or is locked.
const genericAuthMsg = "Invalid credentials or account temporarily locked. Try again later or contact your administrator."

var errInvalidCreds = httpx.Unauthorized(genericAuthMsg)

func view(u db.User) UserView {
	return UserView{ID: u.ID, CompanyID: u.CompanyID, Role: string(u.Role), FullName: u.FullName,
		Email: u.Email, Mobile: u.Mobile, EmployeeCode: u.EmployeeCode, TOTPEnabled: u.TotpEnabled, MustChangePassword: u.MustChangePassword}
}

// Login authenticates and opens a session.
func (s *Service) Login(ctx context.Context, in LoginInput) (*Session, error) {
	id, ok := parseIdentifier(in.Identifier)
	if !ok || in.Password == "" || len(in.Password) > 256 {
		s.burn(in.Password)
		return nil, errInvalidCreds
	}
	code := strings.ToUpper(strings.TrimSpace(in.CompanyCode))

	// 1. Resolve company + user under the system context (pre-authentication lookup).
	var (
		company *db.Company
		user    *db.User
	)
	err := s.DB.WithSystemTx(ctx, func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		var cid *uuid.UUID
		if code != "" {
			c, err := q.GetCompanyByCode(ctx, code)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			} else if err != nil {
				return err
			}
			company, cid = &c, &c.ID
		} else if id.email == nil {
			return nil // platform admins log in by e-mail only
		}
		u, err := q.FindUserForLogin(ctx, db.FindUserForLoginParams{
			CompanyID: cid, Email: id.email, Mobile: id.mobile, EmployeeCode: id.empCode,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		user = &u
		return nil
	})
	if err != nil {
		return nil, httpx.Internal(err)
	}

	// 2. Verify password outside any transaction (CPU/memory heavy), equalising timing.
	if user == nil {
		s.burn(in.Password)
		s.auditUnknown(ctx, company, id.kind)
		return nil, errInvalidCreds
	}
	if user.LockedUntil != nil && user.LockedUntil.After(time.Now()) {
		s.burn(in.Password)
		return nil, errInvalidCreds
	}
	if user.Status != db.UserStatusACTIVE {
		s.burn(in.Password)
		return nil, errInvalidCreds
	}
	match, rehash, verr := crypto.VerifyPassword(in.Password, user.PasswordHash, s.pwParams)
	if verr != nil {
		s.Log.ErrorContext(ctx, "stored password hash unusable", "user_id", user.ID, "error", verr)
		return nil, errInvalidCreds
	}
	if !match {
		return nil, s.failLogin(ctx, user, "BAD_PASSWORD")
	}

	// 3. Second factor.
	if user.TotpEnabled {
		if strings.TrimSpace(in.TOTPCode) == "" {
			return nil, httpx.New(401, httpx.CodeTOTPRequired, "a two-factor code is required")
		}
		ok, err := s.checkTOTP(ctx, user, in.TOTPCode)
		if err != nil {
			return nil, httpx.Unavailable("two-factor verification unavailable", err)
		}
		if !ok {
			return nil, s.failLogin(ctx, user, "BAD_TOTP")
		}
	}

	// 4. Company must be active (revealed only after the password is proven correct).
	if company != nil && company.Status != db.CompanyStatusACTIVE {
		return nil, httpx.Forbidden("your company account is not active (status: " + string(company.Status) + ")")
	}

	var newHash *string
	if rehash {
		if h, err := s.HashPassword(in.Password); err == nil {
			newHash = &h
		}
	}
	return s.openSession(ctx, *user, uuid.New(), in.UserAgent, in.IP, newHash, "LOGIN_SUCCESS")
}

// burn spends the same CPU as a real verification.
func (s *Service) burn(password string) {
	_, _, _ = crypto.VerifyPassword(password, s.dummyHash, s.pwParams)
}

func (s *Service) auditUnknown(ctx context.Context, c *db.Company, kind string) {
	if c == nil {
		return // no tenant to attach the record to; the access log still has it
	}
	_ = s.DB.WithTenantTx(ctx, postgres.TenantFor(c.ID, nil, "ANONYMOUS"), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		return audit.Record(ctx, q, audit.Entry{CompanyID: &c.ID, Action: "LOGIN_FAILED", EntityType: "user", EntityID: "unknown",
			New: map[string]any{"reason": "UNKNOWN_IDENTIFIER", "identifier_kind": kind}})
	})
}

// failLogin records the failure, applies lockout, and returns the client error.
func (s *Service) failLogin(ctx context.Context, u *db.User, reason string) error {
	var locked bool
	err := s.DB.WithTenantTx(ctx, tenantOf(*u), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		r, err := q.RecordLoginFailure(ctx, db.RecordLoginFailureParams{
			ID: u.ID, MaxAttempts: int32(s.Cfg.MaxFailedAttempts), LockSeconds: int32(s.Cfg.LockDuration.Seconds()),
		})
		if err != nil {
			return err
		}
		locked = r.LockedUntil != nil && r.LockedUntil.After(time.Now())
		if err := audit.Record(ctx, q, audit.Entry{CompanyID: u.CompanyID, Action: "LOGIN_FAILED", EntityType: "user", EntityID: u.ID.String(),
			New: map[string]any{"reason": reason, "failed_attempts": r.FailedAttempts}}); err != nil {
			return err
		}
		if locked {
			return audit.Record(ctx, q, audit.Entry{CompanyID: u.CompanyID, Action: "ACCOUNT_LOCKED", EntityType: "user", EntityID: u.ID.String(),
				New: map[string]any{"locked_until": r.LockedUntil}})
		}
		return nil
	})
	if err != nil {
		return httpx.Internal(err)
	}
	return errInvalidCreds
}

func tenantOf(u db.User) postgres.Tenant {
	uid := u.ID
	if u.CompanyID == nil {
		return postgres.PlatformTenant(&uid)
	}
	return postgres.TenantFor(*u.CompanyID, &uid, string(u.Role))
}

// openSession persists a refresh-token session, registers it in Redis and issues the JWT.
func (s *Service) openSession(ctx context.Context, u db.User, family uuid.UUID, ua string, ip *netip.Addr, newPwHash *string, auditAction string) (*Session, error) {
	refresh, err := crypto.RandomToken(32)
	if err != nil {
		return nil, httpx.Internal(err)
	}
	sid := uuid.New()
	refreshExp := time.Now().Add(s.Cfg.RefreshTTL)
	setup := s.Cfg.TOTPEnforcedRoles[string(u.Role)] && !u.TotpEnabled

	err = s.DB.WithTenantTx(ctx, tenantOf(u), func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
		if err := q.RecordLoginSuccess(ctx, u.ID); err != nil {
			return err
		}
		if newPwHash != nil {
			if _, err := tx.Exec(ctx, `UPDATE users SET password_hash = $2 WHERE id = $1`, u.ID, *newPwHash); err != nil {
				return err
			}
		}
		if _, err := q.CreateSession(ctx, db.CreateSessionParams{
			ID: sid, CompanyID: u.CompanyID, UserID: u.ID, FamilyID: family,
			RefreshTokenHash: crypto.HashToken(refresh), UserAgent: truncate(ua, 400), IpAddress: ip,
			TotpSetupPending: setup, ExpiresAt: refreshExp,
		}); err != nil {
			return err
		}
		if err := s.Redis.PutSession(ctx, sid.String(), u.ID.String(), s.Cfg.RefreshTTL); err != nil {
			return fmt.Errorf("register session: %w", err)
		}
		// meta of the new session's actor for the audit record
		m := audit.MetaFrom(ctx)
		m.ActorUserID, m.ActorRole = &u.ID, string(u.Role)
		return audit.Record(audit.WithMeta(ctx, m), q, audit.Entry{CompanyID: u.CompanyID, Action: auditAction,
			EntityType: "user_session", EntityID: sid.String(), New: map[string]any{"user_id": u.ID, "totp_setup_required": setup}})
	})
	if err != nil {
		var he *httpx.Error
		if errors.As(err, &he) {
			return nil, err
		}
		return nil, httpx.Unavailable("could not open session", err)
	}
	access, exp, err := s.Tokens.Issue(token.IssueInput{UserID: u.ID, CompanyID: u.CompanyID, Role: string(u.Role), SessionID: sid, TOTPSetup: setup, PwChange: u.MustChangePassword})
	if err != nil {
		return nil, httpx.Internal(err)
	}
	return &Session{AccessToken: access, AccessExpiresAt: exp, RefreshToken: refresh, RefreshExpiresAt: refreshExp, TOTPSetupRequired: setup, PasswordChangeRequired: u.MustChangePassword, User: view(u)}, nil
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// Refresh rotates a refresh token. Presenting an already-rotated token revokes the
// whole token family (theft detection).
func (s *Service) Refresh(ctx context.Context, refreshToken, ua string, ip *netip.Addr) (*Session, error) {
	if refreshToken == "" || len(refreshToken) > 256 {
		return nil, httpx.Unauthorized("invalid refresh token")
	}
	hash := crypto.HashToken(refreshToken)

	var (
		user     db.User
		family   uuid.UUID
		oldSID   uuid.UUID
		reuse    bool
		dropSIDs []string
	)
	err := s.DB.WithSystemTx(ctx, func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		sess, err := q.GetSessionByTokenHashForUpdate(ctx, hash)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.Unauthorized("invalid refresh token")
			}
			return err
		}
		if sess.RevokedAt != nil {
			ids, err := q.RevokeSessionFamily(ctx, db.RevokeSessionFamilyParams{FamilyID: sess.FamilyID, RevokedReason: ptr("refresh token reuse detected")})
			if err != nil {
				return err
			}
			for _, id := range ids {
				dropSIDs = append(dropSIDs, id.String())
			}
			reuse = true
			owner, err := q.GetUserByID(ctx, sess.UserID)
			if err != nil {
				return err
			}
			m := audit.MetaFrom(ctx)
			m.ActorUserID, m.ActorRole = &sess.UserID, string(owner.Role)
			return audit.Record(audit.WithMeta(ctx, m), q, audit.Entry{CompanyID: sess.CompanyID, Action: "REFRESH_TOKEN_REUSE_DETECTED",
				EntityType: "user_session", EntityID: sess.ID.String(), New: map[string]any{"family_id": sess.FamilyID}})
		}
		if !sess.ExpiresAt.After(time.Now()) {
			return httpx.Unauthorized("refresh token expired")
		}
		u, err := q.GetUserByID(ctx, sess.UserID)
		if err != nil {
			return err
		}
		if u.Status != db.UserStatusACTIVE {
			return httpx.Unauthorized("account disabled")
		}
		if u.CompanyID != nil {
			c, err := q.GetCompanyByID(ctx, *u.CompanyID)
			if err != nil {
				return err
			}
			if c.Status != db.CompanyStatusACTIVE {
				return httpx.Forbidden("your company account is not active")
			}
		}
		if err := q.RevokeSession(ctx, db.RevokeSessionParams{ID: sess.ID, RevokedReason: ptr("rotated")}); err != nil {
			return err
		}
		user, family, oldSID = u, sess.FamilyID, sess.ID
		return nil
	})
	if reuse {
		if err != nil {
			s.Log.ErrorContext(ctx, "refresh reuse: family revocation not persisted", "error", err)
		}
		_ = s.Redis.DropSessions(ctx, dropSIDs...)
		return nil, httpx.Unauthorized("invalid refresh token")
	}
	if err != nil {
		var he *httpx.Error
		if errors.As(err, &he) {
			return nil, err
		}
		return nil, httpx.Internal(err)
	}
	_ = s.Redis.DropSessions(ctx, oldSID.String())
	return s.openSession(ctx, user, family, ua, ip, nil, "TOKEN_REFRESHED")
}

// Logout revokes the caller's current session immediately.
func (s *Service) Logout(ctx context.Context, p middleware.Principal) error {
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		if err := q.RevokeSession(ctx, db.RevokeSessionParams{ID: p.SessionID, RevokedReason: ptr("logout")}); err != nil {
			return err
		}
		return audit.Record(ctx, q, audit.Entry{CompanyID: p.CompanyID, Action: "LOGOUT", EntityType: "user_session", EntityID: p.SessionID.String()})
	})
	if err != nil {
		return httpx.Internal(err)
	}
	if err := s.Redis.DropSessions(ctx, p.SessionID.String()); err != nil {
		return httpx.Unavailable("session store unavailable", err)
	}
	return nil
}

// Me returns the caller's profile.
func (s *Service) Me(ctx context.Context, p middleware.Principal) (*UserView, error) {
	var u db.User
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		var e error
		u, e = q.GetUserByID(ctx, p.UserID)
		return e
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, httpx.NotFound("user not found")
		}
		return nil, httpx.Internal(err)
	}
	v := view(u)
	return &v, nil
}

// ---------------------------------------------------------------------------
// TOTP
// ---------------------------------------------------------------------------

func totpAAD(userID uuid.UUID) []byte { return []byte("users.totp_secret:" + userID.String()) }

func (s *Service) checkTOTP(ctx context.Context, u *db.User, code string) (bool, error) {
	if len(u.TotpSecretEnc) == 0 {
		return false, nil
	}
	secret, err := s.Cipher.Decrypt(u.TotpSecretEnc, totpAAD(u.ID))
	if err != nil {
		return false, nil // corrupted secret => cannot authenticate; never a 5xx oracle
	}
	code = strings.TrimSpace(code)
	valid, err := totp.ValidateCustom(code, string(secret), time.Now(), totp.ValidateOpts{Period: 30, Skew: 1, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
	if err != nil || !valid {
		return false, nil
	}
	// One-time use inside the validity window (replay protection).
	first, err := s.Redis.SetNX(ctx, fmt.Sprintf("hrms:totp:used:%s:%s", u.ID, code), 1, 100*time.Second).Result()
	if err != nil {
		return false, err
	}
	return first, nil
}

type TOTPSetup struct {
	Secret     string `json:"secret"`
	OTPAuthURL string `json:"otpauth_url"`
}

// BeginTOTP generates a new secret (stored encrypted, not yet enabled).
func (s *Service) BeginTOTP(ctx context.Context, p middleware.Principal) (*TOTPSetup, error) {
	var out *TOTPSetup
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		u, err := q.GetUserByIDForUpdate(ctx, p.UserID)
		if err != nil {
			return err
		}
		if u.TotpEnabled {
			return httpx.Conflict("two-factor authentication is already enabled")
		}
		label := u.ID.String()
		switch {
		case u.Email != nil:
			label = *u.Email
		case u.Mobile != nil:
			label = *u.Mobile
		case u.EmployeeCode != nil:
			label = *u.EmployeeCode
		}
		key, err := totp.Generate(totp.GenerateOpts{Issuer: s.Cfg.TOTPIssuer, AccountName: label, Period: 30, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
		if err != nil {
			return err
		}
		enc, err := s.Cipher.Encrypt([]byte(key.Secret()), totpAAD(u.ID))
		if err != nil {
			return err
		}
		if err := q.SetTOTPSecret(ctx, db.SetTOTPSecretParams{ID: u.ID, TotpSecretEnc: enc}); err != nil {
			return err
		}
		out = &TOTPSetup{Secret: key.Secret(), OTPAuthURL: key.URL()}
		return audit.Record(ctx, q, audit.Entry{CompanyID: p.CompanyID, Action: "TOTP_SETUP_STARTED", EntityType: "user", EntityID: u.ID.String()})
	})
	if err != nil {
		var he *httpx.Error
		if errors.As(err, &he) {
			return nil, err
		}
		return nil, httpx.Internal(err)
	}
	return out, nil
}

// EnableTOTP verifies the first code, enables 2FA and returns a fresh access token
// (without the setup restriction) for the same session.
func (s *Service) EnableTOTP(ctx context.Context, p middleware.Principal, code string) (string, time.Time, error) {
	var (
		access string
		exp    time.Time
	)
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		u, err := q.GetUserByIDForUpdate(ctx, p.UserID)
		if err != nil {
			return err
		}
		if u.TotpEnabled {
			return httpx.Conflict("two-factor authentication is already enabled")
		}
		ok, err := s.checkTOTP(ctx, &u, code)
		if err != nil {
			return httpx.Unavailable("two-factor verification unavailable", err)
		}
		if !ok {
			return httpx.BadRequest("invalid two-factor code")
		}
		if err := q.EnableTOTP(ctx, u.ID); err != nil {
			return err
		}
		if err := q.ClearSessionTOTPPending(ctx, u.ID); err != nil {
			return err
		}
		if err := audit.Record(ctx, q, audit.Entry{CompanyID: p.CompanyID, Action: "TOTP_ENABLED", EntityType: "user", EntityID: u.ID.String()}); err != nil {
			return err
		}
		access, exp, err = s.Tokens.Issue(token.IssueInput{UserID: u.ID, CompanyID: p.CompanyID, Role: p.Role, SessionID: p.SessionID})
		return err
	})
	if err != nil {
		var he *httpx.Error
		if errors.As(err, &he) {
			return "", time.Time{}, err
		}
		return "", time.Time{}, httpx.Internal(err)
	}
	return access, exp, nil
}

// DisableTOTP requires both the password and a current code; refused for roles
// that are required to use two-factor authentication.
func (s *Service) DisableTOTP(ctx context.Context, p middleware.Principal, password, code string) error {
	if s.Cfg.TOTPEnforcedRoles[p.Role] {
		return httpx.Forbidden("two-factor authentication is mandatory for your role")
	}
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		u, err := q.GetUserByIDForUpdate(ctx, p.UserID)
		if err != nil {
			return err
		}
		if !u.TotpEnabled {
			return httpx.Conflict("two-factor authentication is not enabled")
		}
		match, _, verr := crypto.VerifyPassword(password, u.PasswordHash, s.pwParams)
		if verr != nil || !match {
			return httpx.Unauthorized("invalid credentials")
		}
		ok, err := s.checkTOTP(ctx, &u, code)
		if err != nil {
			return httpx.Unavailable("two-factor verification unavailable", err)
		}
		if !ok {
			return httpx.BadRequest("invalid two-factor code")
		}
		if err := q.DisableTOTP(ctx, u.ID); err != nil {
			return err
		}
		return audit.Record(ctx, q, audit.Entry{CompanyID: p.CompanyID, Action: "TOTP_DISABLED", EntityType: "user", EntityID: u.ID.String()})
	})
	if err != nil {
		var he *httpx.Error
		if errors.As(err, &he) {
			return err
		}
		return httpx.Internal(err)
	}
	return nil
}

// EnsurePlatformAdmin creates the first PLATFORM_ADMIN if none exists (idempotent).
func (s *Service) EnsurePlatformAdmin(ctx context.Context, email, password, name string) (bool, error) {
	e, ok := identity.NormalizeEmail(email)
	if !ok {
		return false, fmt.Errorf("bootstrap: invalid platform admin e-mail")
	}
	if msg := identity.ValidatePassword(password); msg != "" {
		return false, fmt.Errorf("bootstrap: platform admin password %s", msg)
	}
	hash, err := s.HashPassword(password)
	if err != nil {
		return false, err
	}
	created := false
	err = s.DB.WithSystemTx(ctx, func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		n, err := q.CountPlatformAdmins(ctx)
		if err != nil || n > 0 {
			return err
		}
		u, err := q.CreateUser(ctx, db.CreateUserParams{
			Role: db.UserRolePLATFORMADMIN, Status: db.UserStatusACTIVE, FullName: name, Email: &e,
			PasswordHash: hash, MustChangePassword: true,
		})
		if err != nil {
			return err
		}
		created = true
		return audit.Record(audit.WithMeta(ctx, audit.System("bootstrap")), q, audit.Entry{
			Action: "PLATFORM_ADMIN_BOOTSTRAPPED", EntityType: "user", EntityID: u.ID.String(), New: map[string]any{"email": e}})
	})
	return created, err
}

func ptr[T any](v T) *T { return &v }

// ChangePassword verifies the current password, sets a new one, clears the
// must-change flag and revokes EVERY session of the user (all devices); the
// caller signs in again with the new password.
func (s *Service) ChangePassword(ctx context.Context, p middleware.Principal, current, next string) error {
	if current == next {
		return httpx.Validation(map[string]string{"new_password": "must differ from the current password"})
	}
	var u db.User
	if err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		var e error
		u, e = q.GetUserByID(ctx, p.UserID)
		return e
	}); err != nil {
		return httpx.Internal(err)
	}
	ok, _, verr := crypto.VerifyPassword(current, u.PasswordHash, s.pwParams)
	if verr != nil || !ok {
		s.burn(current)
		return httpx.Unauthorized("current password is incorrect")
	}
	if msg := identity.ValidatePasswordFor(next, (*string)(u.Email), u.EmployeeCode, u.Mobile); msg != "" {
		return httpx.Validation(map[string]string{"new_password": msg})
	}
	hash, err := s.HashPassword(next)
	if err != nil {
		return httpx.Internal(err)
	}
	var sids []uuid.UUID
	err = s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
		if err := s.checkReuse(ctx, tx, u.ID, next); err != nil {
			return err
		}
		if err := q.SetPassword(ctx, db.SetPasswordParams{ID: u.ID, PasswordHash: hash, MustChange: false}); err != nil {
			return err
		}
		var e error
		if sids, e = q.RevokeUserSessions(ctx, db.RevokeUserSessionsParams{UserID: u.ID, RevokedReason: ptr("password changed")}); e != nil {
			return e
		}
		return audit.Record(ctx, q, audit.Entry{CompanyID: u.CompanyID, Action: "PASSWORD_CHANGED", EntityType: "user", EntityID: u.ID.String()})
	})
	if err != nil {
		var he *httpx.Error
		if errors.As(err, &he) {
			return err
		}
		return httpx.Internal(err)
	}
	ids := make([]string, len(sids))
	for i, id := range sids {
		ids[i] = id.String()
	}
	if err := s.Redis.DropSessions(ctx, ids...); err != nil {
		return httpx.Unavailable("session store unavailable", err)
	}
	return nil
}

// checkReuse rejects a password equal to any of the user's last three (including the current one).
func (s *Service) checkReuse(ctx context.Context, tx pgx.Tx, userID uuid.UUID, pw string) error {
	rows, err := tx.Query(ctx, `SELECT password_hash FROM password_history WHERE user_id=$1 ORDER BY id DESC LIMIT 3`, userID)
	if err != nil {
		return err
	}
	var hashes []string
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			rows.Close()
			return err
		}
		hashes = append(hashes, h)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, h := range hashes {
		if ok, _, _ := crypto.VerifyPassword(pw, h, s.pwParams); ok {
			return httpx.Validation(map[string]string{"new_password": "must not match any of your last 3 passwords"})
		}
	}
	return nil
}

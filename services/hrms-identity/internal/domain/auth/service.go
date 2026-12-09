package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/config"
	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/identity"
	"github.com/SandeepHemba/HRMS/shared/platform/crypto"
	"github.com/SandeepHemba/HRMS/shared/token"
)

// Service implements the authentication use cases.
type Service struct {
	UoW    UnitOfWork
	Cache  Cache
	Tokens *token.Manager
	Cipher *crypto.FieldCipher
	Cfg    config.Auth
	Log    *slog.Logger

	// PasswordParams is the Argon2id cost for new hashes (tests lower it).
	PasswordParams crypto.PasswordParams
	dummyHash      string // verified against when the account does not exist (timing equalisation)
}

// NewService builds the service and its timing-equalisation hash.
func NewService(uow UnitOfWork, cache Cache, t *token.Manager, c *crypto.FieldCipher, cfg config.Auth, log *slog.Logger) (*Service, error) {
	if cfg.TOTPIssuer == "" {
		cfg.TOTPIssuer = "HRMS"
	}
	s := &Service{UoW: uow, Cache: cache, Tokens: t, Cipher: c, Cfg: cfg, Log: log, PasswordParams: crypto.DefaultPasswordParams}
	h, err := crypto.HashPassword("dummy-password-for-timing", s.PasswordParams)
	if err != nil {
		return nil, err
	}
	s.dummyHash = h
	return s, nil
}

// HashPassword hashes with the service's current cost parameters.
func (s *Service) HashPassword(p string) (string, error) {
	return crypto.HashPassword(p, s.PasswordParams)
}

// burn spends the same CPU as a real verification.
func (s *Service) burn(password string) {
	_, _, _ = crypto.VerifyPassword(password, s.dummyHash, s.PasswordParams)
}

func ptr[T any](v T) *T { return &v }

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// Login authenticates and opens a session.
func (s *Service) Login(ctx context.Context, in LoginInput) (*Session, error) {
	id, ok := parseIdentifier(in.Identifier)
	if !ok || in.Password == "" || len(in.Password) > 256 {
		s.burn(in.Password)
		return nil, ErrInvalidCredentials()
	}
	code := strings.ToUpper(strings.TrimSpace(in.CompanyCode))

	// 1. Resolve company + user under the system context (pre-authentication lookup).
	var (
		company *Company
		user    *User
	)
	err := s.UoW.Do(ctx, domain.SystemScope(), func(ctx context.Context, tx Tx) error {
		var cid *uuid.UUID
		if code != "" {
			c, err := tx.CompanyByCode(ctx, code)
			if err != nil {
				return err
			}
			if c == nil {
				return nil
			}
			company, cid = c, &c.ID
		} else if id.email == nil {
			return nil // platform admins log in by e-mail only
		}
		u, err := tx.FindUserForLogin(ctx, FindUser{CompanyID: cid, Email: id.email, Mobile: id.mobile, EmpCode: id.empCode})
		if err != nil {
			return err
		}
		user = u
		return nil
	})
	if err != nil {
		return nil, domerr.Internal(err)
	}

	// 2. Verify password outside any transaction (CPU/memory heavy), equalising timing.
	if user == nil {
		s.burn(in.Password)
		s.auditUnknown(ctx, company, id.kind)
		return nil, ErrInvalidCredentials()
	}
	if user.LockedUntil != nil && user.LockedUntil.After(time.Now()) {
		s.burn(in.Password)
		return nil, ErrInvalidCredentials()
	}
	if user.Status != UserActive {
		s.burn(in.Password)
		return nil, ErrInvalidCredentials()
	}
	match, rehash, verr := crypto.VerifyPassword(in.Password, user.PasswordHash, s.PasswordParams)
	if verr != nil {
		s.Log.ErrorContext(ctx, "stored password hash unusable", "user_id", user.ID, "error", verr)
		return nil, ErrInvalidCredentials()
	}
	if !match {
		return nil, s.failLogin(ctx, user, "BAD_PASSWORD")
	}

	// 3. Second factor.
	if user.TOTPEnabled {
		if strings.TrimSpace(in.TOTPCode) == "" {
			return nil, domerr.TOTPRequired("a two-factor code is required")
		}
		ok, err := s.checkTOTP(ctx, user, in.TOTPCode)
		if err != nil {
			return nil, domerr.Unavailable("two-factor verification unavailable", err)
		}
		if !ok {
			return nil, s.failLogin(ctx, user, "BAD_TOTP")
		}
	}

	// 4. Company must be active (revealed only after the password is proven correct).
	if company != nil && company.Status != CompanyActive {
		return nil, domerr.Forbidden("your company account is not active (status: " + company.Status + ")")
	}

	var newHash *string
	if rehash {
		if h, err := s.HashPassword(in.Password); err == nil {
			newHash = &h
		}
	}
	return s.openSession(ctx, *user, uuid.New(), in.UserAgent, in.IP, newHash, "LOGIN_SUCCESS")
}

func (s *Service) auditUnknown(ctx context.Context, c *Company, kind string) {
	if c == nil {
		return // no tenant to attach the record to; the access log still has it
	}
	cid := c.ID
	_ = s.UoW.Do(ctx, domain.ForTenant(cid, "ANONYMOUS"), func(ctx context.Context, tx Tx) error {
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &cid, Action: "LOGIN_FAILED", EntityType: "user", EntityID: "unknown",
			New: map[string]any{"reason": "UNKNOWN_IDENTIFIER", "identifier_kind": kind}})
	})
}

// failLogin records the failure, applies lockout, and returns the client error.
func (s *Service) failLogin(ctx context.Context, u *User, reason string) error {
	var locked bool
	err := s.UoW.Do(ctx, domain.ForUser(u.CompanyID, u.ID, u.Role), func(ctx context.Context, tx Tx) error {
		r, err := tx.RecordLoginFailure(ctx, u.ID, int32(s.Cfg.MaxFailedAttempts), int32(s.Cfg.LockDuration.Seconds()))
		if err != nil {
			return err
		}
		locked = r.LockedUntil != nil && r.LockedUntil.After(time.Now())
		if err := tx.Audit(ctx, domain.AuditEntry{CompanyID: u.CompanyID, Action: "LOGIN_FAILED", EntityType: "user", EntityID: u.ID.String(),
			New: map[string]any{"reason": reason, "failed_attempts": r.Attempts}}); err != nil {
			return err
		}
		if locked {
			return tx.Audit(ctx, domain.AuditEntry{CompanyID: u.CompanyID, Action: "ACCOUNT_LOCKED", EntityType: "user", EntityID: u.ID.String(),
				New: map[string]any{"locked_until": r.LockedUntil}})
		}
		return nil
	})
	if err != nil {
		return domerr.Internal(err)
	}
	return ErrInvalidCredentials()
}

// openSession persists a refresh-token session, registers it in the cache and issues the JWT.
func (s *Service) openSession(ctx context.Context, u User, family uuid.UUID, ua string, ip *netip.Addr, newPwHash *string, auditAction string) (*Session, error) {
	refresh, err := crypto.RandomToken(32)
	if err != nil {
		return nil, domerr.Internal(err)
	}
	sid := uuid.New()
	refreshExp := time.Now().Add(s.Cfg.RefreshTTL)
	setup := s.Cfg.TOTPEnforcedRoles[u.Role] && !u.TOTPEnabled

	err = s.UoW.Do(ctx, domain.ForUser(u.CompanyID, u.ID, u.Role), func(ctx context.Context, tx Tx) error {
		if err := tx.RecordLoginSuccess(ctx, u.ID); err != nil {
			return err
		}
		if newPwHash != nil {
			if err := tx.SetPasswordHash(ctx, u.ID, *newPwHash); err != nil {
				return err
			}
		}
		if err := tx.CreateSession(ctx, NewSession{ID: sid, CompanyID: u.CompanyID, UserID: u.ID, FamilyID: family,
			RefreshTokenHash: crypto.HashToken(refresh), UserAgent: truncate(ua, 400), IP: ip, TOTPSetupPending: setup, ExpiresAt: refreshExp}); err != nil {
			return err
		}
		if err := s.Cache.PutSession(ctx, sid.String(), u.ID.String(), s.Cfg.RefreshTTL); err != nil {
			return fmt.Errorf("register session: %w", err)
		}
		uid := u.ID
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: u.CompanyID, Action: auditAction, EntityType: "user_session", EntityID: sid.String(),
			New: map[string]any{"user_id": u.ID, "totp_setup_required": setup}, Meta: &domain.AuditMeta{ActorUserID: &uid, ActorRole: u.Role}})
	})
	if err != nil {
		if _, ok := domerr.As(err); ok {
			return nil, err
		}
		return nil, domerr.Unavailable("could not open session", err)
	}
	access, exp, err := s.Tokens.Issue(token.IssueInput{UserID: u.ID, CompanyID: u.CompanyID, Role: u.Role, SessionID: sid, TOTPSetup: setup, PwChange: u.MustChangePassword})
	if err != nil {
		return nil, domerr.Internal(err)
	}
	return &Session{AccessToken: access, AccessExpiresAt: exp, RefreshToken: refresh, RefreshExpiresAt: refreshExp, TOTPSetupRequired: setup, PasswordChangeRequired: u.MustChangePassword, User: view(u)}, nil
}

// Refresh rotates a refresh token. Presenting an already-rotated token revokes the
// whole token family (theft detection).
func (s *Service) Refresh(ctx context.Context, refreshToken, ua string, ip *netip.Addr) (*Session, error) {
	if refreshToken == "" || len(refreshToken) > 256 {
		return nil, domerr.Unauthorized("invalid refresh token")
	}
	hash := crypto.HashToken(refreshToken)

	var (
		user     User
		family   uuid.UUID
		oldSID   uuid.UUID
		reuse    bool
		dropSIDs []string
	)
	err := s.UoW.Do(ctx, domain.SystemScope(), func(ctx context.Context, tx Tx) error {
		sess, err := tx.SessionByTokenHash(ctx, hash)
		if err != nil {
			return err
		}
		if sess == nil {
			return domerr.Unauthorized("invalid refresh token")
		}
		if sess.RevokedAt != nil {
			dropSIDs, err = tx.RevokeFamily(ctx, sess.FamilyID, "refresh token reuse detected")
			if err != nil {
				return err
			}
			reuse = true
			owner, err := tx.UserByID(ctx, sess.UserID)
			if err != nil {
				return err
			}
			uid := sess.UserID
			return tx.Audit(ctx, domain.AuditEntry{CompanyID: sess.CompanyID, Action: "REFRESH_TOKEN_REUSE_DETECTED", EntityType: "user_session",
				EntityID: sess.ID.String(), New: map[string]any{"family_id": sess.FamilyID},
				Meta: &domain.AuditMeta{ActorUserID: &uid, ActorRole: owner.Role}})
		}
		if !sess.ExpiresAt.After(time.Now()) {
			return domerr.Unauthorized("refresh token expired")
		}
		u, err := tx.UserByID(ctx, sess.UserID)
		if err != nil {
			return err
		}
		if u.Status != UserActive {
			return domerr.Unauthorized("account disabled")
		}
		if u.CompanyID != nil {
			c, err := tx.CompanyByID(ctx, *u.CompanyID)
			if err != nil {
				return err
			}
			if c.Status != CompanyActive {
				return domerr.Forbidden("your company account is not active")
			}
		}
		if err := tx.RevokeSession(ctx, sess.ID, "rotated"); err != nil {
			return err
		}
		user, family, oldSID = u, sess.FamilyID, sess.ID
		return nil
	})
	if reuse {
		if err != nil {
			s.Log.ErrorContext(ctx, "refresh reuse: family revocation not persisted", "error", err)
		}
		_ = s.Cache.DropSessions(ctx, dropSIDs...)
		return nil, domerr.Unauthorized("invalid refresh token")
	}
	if err != nil {
		return nil, internalUnlessTyped(err)
	}
	_ = s.Cache.DropSessions(ctx, oldSID.String())
	return s.openSession(ctx, user, family, ua, ip, nil, "TOKEN_REFRESHED")
}

// Logout revokes the caller's current session immediately.
func (s *Service) Logout(ctx context.Context, a domain.Actor, sessionID uuid.UUID) error {
	err := s.UoW.Do(ctx, domain.ForActor(a), func(ctx context.Context, tx Tx) error {
		if err := tx.RevokeSession(ctx, sessionID, "logout"); err != nil {
			return err
		}
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: a.CompanyID, Action: "LOGOUT", EntityType: "user_session", EntityID: sessionID.String()})
	})
	if err != nil {
		return domerr.Internal(err)
	}
	if err := s.Cache.DropSessions(ctx, sessionID.String()); err != nil {
		return domerr.Unavailable("session store unavailable", err)
	}
	return nil
}

// Me returns the caller's profile.
func (s *Service) Me(ctx context.Context, a domain.Actor) (*UserView, error) {
	var u User
	err := s.UoW.Do(ctx, domain.ForActor(a), func(ctx context.Context, tx Tx) error {
		var e error
		u, e = tx.UserByID(ctx, a.UserID)
		return e
	})
	if err != nil {
		if errors.Is(err, domain.ErrNoRows) {
			return nil, domerr.NotFound("user not found")
		}
		return nil, domerr.Internal(err)
	}
	v := view(u)
	return &v, nil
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
	err = s.UoW.Do(ctx, domain.SystemScope(), func(ctx context.Context, tx Tx) error {
		n, err := tx.CountPlatformAdmins(ctx)
		if err != nil || n > 0 {
			return err
		}
		uid, err := tx.CreatePlatformAdmin(ctx, name, e, hash)
		if err != nil {
			return err
		}
		created = true
		return tx.Audit(ctx, domain.AuditEntry{Action: "PLATFORM_ADMIN_BOOTSTRAPPED", EntityType: "user", EntityID: uid.String(),
			New: map[string]any{"email": e}, Meta: &domain.AuditMeta{Replace: true, ActorRole: "SYSTEM", RequestID: "bootstrap"}})
	})
	return created, err
}

// ChangePassword verifies the current password, sets a new one, clears the
// must-change flag and revokes EVERY session of the user (all devices); the
// caller signs in again with the new password.
func (s *Service) ChangePassword(ctx context.Context, a domain.Actor, current, next string) error {
	if current == next {
		return domerr.Validation(map[string]string{"new_password": "must differ from the current password"})
	}
	var u User
	if err := s.UoW.Do(ctx, domain.ForActor(a), func(ctx context.Context, tx Tx) error {
		var e error
		u, e = tx.UserByID(ctx, a.UserID)
		return e
	}); err != nil {
		return domerr.Internal(err)
	}
	ok, _, verr := crypto.VerifyPassword(current, u.PasswordHash, s.PasswordParams)
	if verr != nil || !ok {
		s.burn(current)
		return domerr.Unauthorized("current password is incorrect")
	}
	if msg := identity.ValidatePasswordFor(next, u.Email, u.EmployeeCode, u.Mobile); msg != "" {
		return domerr.Validation(map[string]string{"new_password": msg})
	}
	hash, err := s.HashPassword(next)
	if err != nil {
		return domerr.Internal(err)
	}
	var sids []string
	err = s.UoW.Do(ctx, domain.ForActor(a), func(ctx context.Context, tx Tx) error {
		if err := s.checkReuse(ctx, tx, u.ID, next); err != nil {
			return err
		}
		if err := tx.SetPassword(ctx, u.ID, hash, false); err != nil {
			return err
		}
		var e error
		if sids, e = tx.RevokeUserSessions(ctx, u.ID, "password changed"); e != nil {
			return e
		}
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: u.CompanyID, Action: "PASSWORD_CHANGED", EntityType: "user", EntityID: u.ID.String()})
	})
	if err != nil {
		return internalUnlessTyped(err)
	}
	if err := s.Cache.DropSessions(ctx, sids...); err != nil {
		return domerr.Unavailable("session store unavailable", err)
	}
	return nil
}

// checkReuse rejects a password equal to any of the user's last three (including the current one).
func (s *Service) checkReuse(ctx context.Context, tx Tx, userID uuid.UUID, pw string) error {
	hashes, err := tx.RecentPasswordHashes(ctx, userID, 3)
	if err != nil {
		return err
	}
	for _, h := range hashes {
		if ok, _, _ := crypto.VerifyPassword(pw, h, s.PasswordParams); ok {
			return domerr.Validation(map[string]string{"new_password": "must not match any of your last 3 passwords"})
		}
	}
	return nil
}

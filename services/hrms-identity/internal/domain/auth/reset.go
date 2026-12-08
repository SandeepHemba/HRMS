package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"math/big"
	"net/netip"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/events"
	"github.com/SandeepHemba/HRMS/shared/identity"
)

// Password-reset policy.
const (
	ResetOTPTTL      = 10 * time.Minute
	ResetMaxAttempts = 5
	// ForgotAccepted is the only message forgot-password ever returns.
	ForgotAccepted = "If an active account matches, a reset code has been sent"

	ForgotPerIP         = 10 // requests / hour / IP
	ForgotPerIdentifier = 3  // codes / 10 minutes / identifier
	ResetPerIP          = 20 // attempts / 15 minutes / IP
	ResetPerIdentifier  = 15 // attempts / 15 minutes / identifier
)

// ForgotInput requests a reset code.
type ForgotInput struct {
	CompanyCode string
	Identifier  string
	IP          *netip.Addr
}

// ForgotResult is the (always identical) answer to a reset request.
type ForgotResult struct {
	Message string `json:"message"`
	// DevOTP is populated only when AUTH_EXPOSE_RESET_OTP is on (never in production).
	DevOTP string `json:"dev_otp,omitempty"`
}

// ResetInput redeems a reset code.
type ResetInput struct {
	CompanyCode string
	Identifier  string
	OTP         string
	NewPassword string
	UserAgent   string
	IP          *netip.Addr
}

func ipString(ip *netip.Addr) string {
	if ip == nil {
		return "unknown"
	}
	return ip.String()
}

// identKey is a stable, non-reversible rate-limit key for company+identifier.
func identKey(company, ident string) string {
	h := sha256.Sum256([]byte(strings.ToUpper(strings.TrimSpace(company)) + "|" + strings.ToLower(strings.TrimSpace(ident))))
	return hex.EncodeToString(h[:12])
}

func (s *Service) otpDigest(uid uuid.UUID, otp string) []byte {
	m := hmac.New(sha256.New, s.Cfg.JWTSecret)
	m.Write([]byte(uid.String() + ":" + otp))
	return m.Sum(nil)
}

func newOTP() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// lookupActive resolves company + identifier to an ACTIVE user of an ACTIVE company; nil otherwise.
func (s *Service) lookupActive(ctx context.Context, companyCode, ident string) (*User, error) {
	id, ok := parseIdentifier(ident)
	if !ok {
		return nil, nil
	}
	code := strings.ToUpper(strings.TrimSpace(companyCode))
	var user *User
	err := s.UoW.Do(ctx, domain.SystemScope(), func(ctx context.Context, tx Tx) error {
		var cid *uuid.UUID
		if code != "" {
			c, err := tx.CompanyByCode(ctx, code)
			if err != nil {
				return err
			}
			if c == nil || c.Status != CompanyActive {
				return nil
			}
			cid = &c.ID
		} else if id.email == nil {
			return nil
		}
		u, err := tx.FindUserForLogin(ctx, FindUser{CompanyID: cid, Email: id.email, Mobile: id.mobile, EmpCode: id.empCode})
		if err != nil {
			return err
		}
		if u != nil && u.Status == UserActive {
			user = u
		}
		return nil
	})
	return user, err
}

// ForgotPassword issues a single-use 6-digit code. The outcome never depends on whether an account
// exists; only IP throttling (independent of the account) can produce a different answer (429).
func (s *Service) ForgotPassword(ctx context.Context, in ForgotInput) (ForgotResult, error) {
	res := ForgotResult{Message: ForgotAccepted}
	ok, retry, err := s.Cache.Allow(ctx, "hrms:rl:forgot:ip:"+ipString(in.IP), ForgotPerIP, time.Hour)
	if err != nil {
		return res, domerr.Unavailable("rate limiter unavailable", err)
	}
	if !ok {
		return res, tooMany(retry)
	}
	ok, _, err = s.Cache.Allow(ctx, "hrms:rl:forgot:id:"+identKey(in.CompanyCode, in.Identifier), ForgotPerIdentifier, 10*time.Minute)
	if err != nil {
		return res, domerr.Unavailable("rate limiter unavailable", err)
	}
	user, err := s.lookupActive(ctx, in.CompanyCode, in.Identifier)
	if err != nil {
		return res, domerr.Internal(err)
	}
	if !ok || user == nil {
		return res, nil // throttled per identifier, unknown or inactive: identical answer
	}
	otp, err := newOTP()
	if err != nil {
		return res, domerr.Internal(err)
	}
	if err := s.Cache.StoreResetOTP(ctx, user.ID, s.otpDigest(user.ID, otp), ResetOTPTTL); err != nil {
		return res, domerr.Unavailable("reset store unavailable", err)
	}
	s.Cache.ClearResetAttempts(ctx, user.ID)

	if user.Email != nil {
		uid := user.ID
		err = s.UoW.Do(ctx, domain.ForUser(user.CompanyID, user.ID, user.Role), func(ctx context.Context, tx Tx) error {
			if err := tx.EnqueuePasswordReset(ctx, user.CompanyID, events.PasswordResetEvent{
				To: *user.Email, Name: user.FullName, OTP: otp, TTLMinutes: int(ResetOTPTTL.Minutes())}); err != nil {
				return err
			}
			return tx.Audit(ctx, domain.AuditEntry{CompanyID: user.CompanyID, Action: "PASSWORD_RESET_REQUESTED", EntityType: "user", EntityID: uid.String(),
				Meta: &domain.AuditMeta{Replace: true, ActorRole: "ANONYMOUS", IP: in.IP}})
		})
		if err != nil {
			return res, domerr.Internal(err)
		}
	}
	if s.Cfg.ExposeResetOTP {
		res.DevOTP = otp
	}
	return res, nil
}

func tooMany(retry time.Duration) error {
	return errTooMany(fmt.Sprint(int(retry.Seconds()) + 1))
}

// ResetPassword verifies the code (constant time, 5 attempts, single use), applies the password
// policy and history, sets the password and revokes every session of the user.
func (s *Service) ResetPassword(ctx context.Context, in ResetInput) error {
	for _, l := range []struct {
		key   string
		limit int
	}{{"hrms:rl:reset:ip:" + ipString(in.IP), ResetPerIP}, {"hrms:rl:reset:id:" + identKey(in.CompanyCode, in.Identifier), ResetPerIdentifier}} {
		ok, retry, err := s.Cache.Allow(ctx, l.key, l.limit, 15*time.Minute)
		if err != nil {
			return domerr.Unavailable("rate limiter unavailable", err)
		}
		if !ok {
			return tooMany(retry)
		}
	}
	user, err := s.lookupActive(ctx, in.CompanyCode, in.Identifier)
	if err != nil {
		return domerr.Internal(err)
	}
	if user == nil {
		_ = subtle.ConstantTimeCompare(s.otpDigest(uuid.Nil, in.OTP), s.otpDigest(uuid.Nil, "000000"))
		s.burn(in.NewPassword)
		return ErrBadResetCode()
	}
	stored, err := s.Cache.ResetOTP(ctx, user.ID)
	if err != nil {
		return domerr.Unavailable("reset store unavailable", err)
	}
	if len(stored) == 0 {
		_ = subtle.ConstantTimeCompare(s.otpDigest(user.ID, in.OTP), s.otpDigest(user.ID, "000000"))
		return ErrBadResetCode()
	}
	n, err := s.Cache.CountResetAttempt(ctx, user.ID, ResetOTPTTL)
	if err != nil {
		return domerr.Unavailable("reset store unavailable", err)
	}
	if n > ResetMaxAttempts {
		s.Cache.DiscardReset(ctx, user.ID)
		return ErrBadResetCode()
	}
	if subtle.ConstantTimeCompare(stored, s.otpDigest(user.ID, in.OTP)) != 1 {
		if n >= ResetMaxAttempts {
			s.Cache.DiscardReset(ctx, user.ID)
		}
		return ErrBadResetCode()
	}
	// code is right; a weak password must not burn it
	if msg := identity.ValidatePasswordFor(in.NewPassword, user.Email, user.EmployeeCode, user.Mobile); msg != "" {
		return domerr.Validation(map[string]string{"new_password": msg})
	}
	hash, err := s.HashPassword(in.NewPassword)
	if err != nil {
		return domerr.Internal(err)
	}
	scope := domain.ForUser(user.CompanyID, user.ID, user.Role)
	// history is checked before the code is consumed so a rejected password does not burn it
	if err := s.UoW.Do(ctx, scope, func(ctx context.Context, tx Tx) error {
		return s.checkReuse(ctx, tx, user.ID, in.NewPassword)
	}); err != nil {
		return internalUnlessTyped(err)
	}
	// consume atomically: only the caller that deletes the key wins (replay / race safe)
	if found, err := s.Cache.ConsumeResetOTP(ctx, user.ID); err != nil {
		return domerr.Unavailable("reset store unavailable", err)
	} else if !found {
		return ErrBadResetCode()
	}
	s.Cache.ClearResetAttempts(ctx, user.ID)

	var sids []string
	err = s.UoW.Do(ctx, scope, func(ctx context.Context, tx Tx) error {
		if err := s.checkReuse(ctx, tx, user.ID, in.NewPassword); err != nil {
			return err
		}
		if err := tx.SetPassword(ctx, user.ID, hash, false); err != nil {
			return err
		}
		var e error
		if sids, e = tx.RevokeUserSessions(ctx, user.ID, "password reset"); e != nil {
			return e
		}
		uid := user.ID
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: user.CompanyID, Action: "PASSWORD_RESET_OTP", EntityType: "user", EntityID: user.ID.String(),
			Meta: &domain.AuditMeta{Replace: true, ActorUserID: &uid, ActorRole: user.Role, IP: in.IP, UserAgent: in.UserAgent}})
	})
	if err != nil {
		return internalUnlessTyped(err)
	}
	if err := s.Cache.DropSessions(ctx, sids...); err != nil {
		return domerr.Unavailable("session store unavailable", err)
	}
	return nil
}

package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	goredis "github.com/redis/go-redis/v9"

	"github.com/SandeepHemba/HRMS/shared/audit"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/events"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/identity"
	"github.com/SandeepHemba/HRMS/shared/outbox"
)

const (
	resetOTPTTL      = 10 * time.Minute
	resetMaxAttempts = 5
	// ForgotAccepted is the only message forgot-password ever returns.
	ForgotAccepted = "If an active account matches, a reset code has been sent"

	forgotPerIP         = 10 // requests / hour / IP
	forgotPerIdentifier = 3  // codes / 10 minutes / identifier
	resetPerIP          = 20 // attempts / 15 minutes / IP
	resetPerIdentifier  = 15 // attempts / 15 minutes / identifier
)

var errBadResetCode = httpx.New(http.StatusBadRequest, httpx.CodeBadRequest, "Invalid or expired reset code")

type ForgotInput struct {
	CompanyCode string
	Identifier  string
	IP          *netip.Addr
}

type ForgotResult struct {
	Message string `json:"message"`
	// DevOTP is populated only when AUTH_EXPOSE_RESET_OTP is on (never in production).
	DevOTP string `json:"dev_otp,omitempty"`
}

type ResetInput struct {
	CompanyCode string
	Identifier  string
	OTP         string
	NewPassword string
	UserAgent   string
	IP          *netip.Addr
}

func otpKey(uid uuid.UUID) string { return "hrms:pwreset:otp:" + uid.String() }
func attKey(uid uuid.UUID) string { return "hrms:pwreset:att:" + uid.String() }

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
func (s *Service) lookupActive(ctx context.Context, companyCode, ident string) (*db.User, error) {
	id, ok := parseIdentifier(ident)
	if !ok {
		return nil, nil
	}
	code := strings.ToUpper(strings.TrimSpace(companyCode))
	var user *db.User
	err := s.DB.WithSystemTx(ctx, func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		var cid *uuid.UUID
		if code != "" {
			c, err := q.GetCompanyByCode(ctx, code)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			} else if err != nil {
				return err
			}
			if c.Status != db.CompanyStatusACTIVE {
				return nil
			}
			cid = &c.ID
		} else if id.email == nil {
			return nil
		}
		u, err := q.FindUserForLogin(ctx, db.FindUserForLoginParams{CompanyID: cid, Email: id.email, Mobile: id.mobile, EmployeeCode: id.empCode})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		if u.Status == db.UserStatusACTIVE {
			user = &u
		}
		return nil
	})
	return user, err
}

// ForgotPassword issues a single-use 6-digit code. The outcome never depends on whether an account
// exists; only IP throttling (independent of the account) can produce a different answer (429).
func (s *Service) ForgotPassword(ctx context.Context, in ForgotInput) (ForgotResult, error) {
	res := ForgotResult{Message: ForgotAccepted}
	ok, _, retry, err := s.Redis.Allow(ctx, "hrms:rl:forgot:ip:"+ipString(in.IP), forgotPerIP, time.Hour)
	if err != nil {
		return res, httpx.Unavailable("rate limiter unavailable", err)
	}
	if !ok {
		return res, tooMany(retry)
	}
	ok, _, _, err = s.Redis.Allow(ctx, "hrms:rl:forgot:id:"+identKey(in.CompanyCode, in.Identifier), forgotPerIdentifier, 10*time.Minute)
	if err != nil {
		return res, httpx.Unavailable("rate limiter unavailable", err)
	}
	user, err := s.lookupActive(ctx, in.CompanyCode, in.Identifier)
	if err != nil {
		return res, httpx.Internal(err)
	}
	if !ok || user == nil {
		return res, nil // throttled per identifier, unknown or inactive: identical answer
	}
	otp, err := newOTP()
	if err != nil {
		return res, httpx.Internal(err)
	}
	if err := s.Redis.Set(ctx, otpKey(user.ID), s.otpDigest(user.ID, otp), resetOTPTTL).Err(); err != nil {
		return res, httpx.Unavailable("reset store unavailable", err)
	}
	_ = s.Redis.Del(ctx, attKey(user.ID)).Err()

	if user.Email != nil {
		err = s.DB.WithTenantTx(ctx, tenantOf(*user), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
			if err := outbox.Enqueue(ctx, q, user.CompanyID, events.SubjectPasswordReset, events.PasswordResetEvent{
				To: *user.Email, Name: user.FullName, OTP: otp, TTLMinutes: int(resetOTPTTL.Minutes())}); err != nil {
				return err
			}
			return audit.Record(audit.WithMeta(ctx, audit.Meta{ActorRole: "ANONYMOUS", IP: in.IP}), q, audit.Entry{
				CompanyID: user.CompanyID, Action: "PASSWORD_RESET_REQUESTED", EntityType: "user", EntityID: user.ID.String()})
		})
		if err != nil {
			return res, httpx.Internal(err)
		}
	}
	if s.Cfg.ExposeResetOTP {
		res.DevOTP = otp
	}
	return res, nil
}

func tooMany(retry time.Duration) error {
	e := httpx.New(http.StatusTooManyRequests, httpx.CodeRateLimited, "too many requests")
	e.Details = map[string]string{"retry_after": fmt.Sprint(int(retry.Seconds()) + 1)}
	return e
}

// ResetPassword verifies the code (constant time, 5 attempts, single use), applies the password
// policy and history, sets the password and revokes every session of the user.
func (s *Service) ResetPassword(ctx context.Context, in ResetInput) error {
	for _, l := range []struct {
		key   string
		limit int
	}{{"hrms:rl:reset:ip:" + ipString(in.IP), resetPerIP}, {"hrms:rl:reset:id:" + identKey(in.CompanyCode, in.Identifier), resetPerIdentifier}} {
		ok, _, retry, err := s.Redis.Allow(ctx, l.key, l.limit, 15*time.Minute)
		if err != nil {
			return httpx.Unavailable("rate limiter unavailable", err)
		}
		if !ok {
			return tooMany(retry)
		}
	}
	user, err := s.lookupActive(ctx, in.CompanyCode, in.Identifier)
	if err != nil {
		return httpx.Internal(err)
	}
	if user == nil {
		_ = subtle.ConstantTimeCompare(s.otpDigest(uuid.Nil, in.OTP), s.otpDigest(uuid.Nil, "000000"))
		s.burn(in.NewPassword)
		return errBadResetCode
	}
	stored, err := s.Redis.Get(ctx, otpKey(user.ID)).Bytes()
	if err != nil && !errors.Is(err, goredis.Nil) {
		return httpx.Unavailable("reset store unavailable", err)
	}
	if len(stored) == 0 {
		_ = subtle.ConstantTimeCompare(s.otpDigest(user.ID, in.OTP), s.otpDigest(user.ID, "000000"))
		return errBadResetCode
	}
	n, err := s.Redis.Incr(ctx, attKey(user.ID)).Result()
	if err != nil {
		return httpx.Unavailable("reset store unavailable", err)
	}
	if n == 1 {
		_ = s.Redis.Expire(ctx, attKey(user.ID), resetOTPTTL).Err()
	}
	if n > resetMaxAttempts {
		_ = s.Redis.Del(ctx, otpKey(user.ID), attKey(user.ID)).Err()
		return errBadResetCode
	}
	if subtle.ConstantTimeCompare(stored, s.otpDigest(user.ID, in.OTP)) != 1 {
		if n >= resetMaxAttempts {
			_ = s.Redis.Del(ctx, otpKey(user.ID), attKey(user.ID)).Err()
		}
		return errBadResetCode
	}
	// code is right; a weak password must not burn it
	if msg := identity.ValidatePasswordFor(in.NewPassword, (*string)(user.Email), user.EmployeeCode, user.Mobile); msg != "" {
		return httpx.Validation(map[string]string{"new_password": msg})
	}
	hash, err := s.HashPassword(in.NewPassword)
	if err != nil {
		return httpx.Internal(err)
	}
	// history is checked before the code is consumed so a rejected password does not burn it
	if err := s.DB.WithTenantTx(ctx, tenantOf(*user), func(ctx context.Context, tx pgx.Tx, _ *db.Queries) error {
		return s.checkReuse(ctx, tx, user.ID, in.NewPassword)
	}); err != nil {
		var he *httpx.Error
		if errors.As(err, &he) {
			return err
		}
		return httpx.Internal(err)
	}
	// consume atomically: only the caller that deletes the key wins (replay / race safe)
	if _, found, err := s.Redis.GetDel(ctx, otpKey(user.ID)); err != nil {
		return httpx.Unavailable("reset store unavailable", err)
	} else if !found {
		return errBadResetCode
	}
	_ = s.Redis.Del(ctx, attKey(user.ID)).Err()

	var sids []uuid.UUID
	err = s.DB.WithTenantTx(ctx, tenantOf(*user), func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
		if err := s.checkReuse(ctx, tx, user.ID, in.NewPassword); err != nil {
			return err
		}
		if err := q.SetPassword(ctx, db.SetPasswordParams{ID: user.ID, PasswordHash: hash, MustChange: false}); err != nil {
			return err
		}
		var e error
		if sids, e = q.RevokeUserSessions(ctx, db.RevokeUserSessionsParams{UserID: user.ID, RevokedReason: ptr("password reset")}); e != nil {
			return e
		}
		uid := user.ID
		return audit.Record(audit.WithMeta(ctx, audit.Meta{ActorUserID: &uid, ActorRole: string(user.Role), IP: in.IP, UserAgent: in.UserAgent}), q, audit.Entry{
			CompanyID: user.CompanyID, Action: "PASSWORD_RESET_OTP", EntityType: "user", EntityID: user.ID.String()})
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

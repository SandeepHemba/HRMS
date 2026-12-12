package auth

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/platform/crypto"
	"github.com/SandeepHemba/HRMS/shared/token"
)

func totpAAD(userID uuid.UUID) []byte { return []byte("users.totp_secret:" + userID.String()) }

func (s *Service) checkTOTP(ctx context.Context, u *User, code string) (bool, error) {
	if len(u.TOTPSecretEnc) == 0 {
		return false, nil
	}
	secret, err := s.Cipher.Decrypt(u.TOTPSecretEnc, totpAAD(u.ID))
	if err != nil {
		return false, nil // corrupted secret => cannot authenticate; never a 5xx oracle
	}
	code = strings.TrimSpace(code)
	valid, err := totp.ValidateCustom(code, string(secret), time.Now(), totp.ValidateOpts{Period: 30, Skew: 1, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
	if err != nil || !valid {
		return false, nil
	}
	// One-time use inside the validity window (replay protection).
	first, err := s.Cache.ClaimTOTP(ctx, u.ID, code)
	if err != nil {
		return false, err
	}
	return first, nil
}

// BeginTOTP generates a new secret (stored encrypted, not yet enabled).
func (s *Service) BeginTOTP(ctx context.Context, a domain.Actor) (*TOTPSetup, error) {
	var out *TOTPSetup
	err := s.UoW.Do(ctx, domain.ForActor(a), func(ctx context.Context, tx Tx) error {
		u, err := tx.UserByIDForUpdate(ctx, a.UserID)
		if err != nil {
			return err
		}
		if u.TOTPEnabled {
			return domerr.Conflict("two-factor authentication is already enabled")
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
		if err := tx.SetTOTPSecret(ctx, u.ID, enc); err != nil {
			return err
		}
		out = &TOTPSetup{Secret: key.Secret(), OTPAuthURL: key.URL()}
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: a.CompanyID, Action: "TOTP_SETUP_STARTED", EntityType: "user", EntityID: u.ID.String()})
	})
	if err != nil {
		return nil, internalUnlessTyped(err)
	}
	return out, nil
}

// EnableTOTP verifies the first code, enables 2FA and returns a fresh access token
// (without the setup restriction) for the same session.
func (s *Service) EnableTOTP(ctx context.Context, a domain.Actor, sessionID uuid.UUID, code string) (string, time.Time, error) {
	var (
		access string
		exp    time.Time
	)
	err := s.UoW.Do(ctx, domain.ForActor(a), func(ctx context.Context, tx Tx) error {
		u, err := tx.UserByIDForUpdate(ctx, a.UserID)
		if err != nil {
			return err
		}
		if u.TOTPEnabled {
			return domerr.Conflict("two-factor authentication is already enabled")
		}
		ok, err := s.checkTOTP(ctx, &u, code)
		if err != nil {
			return domerr.Unavailable("two-factor verification unavailable", err)
		}
		if !ok {
			return domerr.BadRequest("invalid two-factor code")
		}
		if err := tx.EnableTOTP(ctx, u.ID); err != nil {
			return err
		}
		if err := tx.ClearSessionTOTPPending(ctx, u.ID); err != nil {
			return err
		}
		if err := tx.Audit(ctx, domain.AuditEntry{CompanyID: a.CompanyID, Action: "TOTP_ENABLED", EntityType: "user", EntityID: u.ID.String()}); err != nil {
			return err
		}
		access, exp, err = s.Tokens.Issue(token.IssueInput{UserID: u.ID, CompanyID: a.CompanyID, Role: a.Role, SessionID: sessionID})
		return err
	})
	if err != nil {
		return "", time.Time{}, internalUnlessTyped(err)
	}
	return access, exp, nil
}

// DisableTOTP requires both the password and a current code; refused for roles
// that are required to use two-factor authentication.
func (s *Service) DisableTOTP(ctx context.Context, a domain.Actor, password, code string) error {
	if s.Cfg.TOTPEnforcedRoles[a.Role] {
		return domerr.Forbidden("two-factor authentication is mandatory for your role")
	}
	err := s.UoW.Do(ctx, domain.ForActor(a), func(ctx context.Context, tx Tx) error {
		u, err := tx.UserByIDForUpdate(ctx, a.UserID)
		if err != nil {
			return err
		}
		if !u.TOTPEnabled {
			return domerr.Conflict("two-factor authentication is not enabled")
		}
		match, _, verr := crypto.VerifyPassword(password, u.PasswordHash, s.PasswordParams)
		if verr != nil || !match {
			return domerr.BadRequest("current password is incorrect") // not 401: the session itself is fine
		}
		ok, err := s.checkTOTP(ctx, &u, code)
		if err != nil {
			return domerr.Unavailable("two-factor verification unavailable", err)
		}
		if !ok {
			return domerr.BadRequest("invalid two-factor code")
		}
		if err := tx.DisableTOTP(ctx, u.ID); err != nil {
			return err
		}
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: a.CompanyID, Action: "TOTP_DISABLED", EntityType: "user", EntityID: u.ID.String()})
	})
	if err != nil {
		return internalUnlessTyped(err)
	}
	return nil
}

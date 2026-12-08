package admin

import (
	"context"
	"crypto/rand"
	"errors"
	"math/big"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/platform/crypto"
)

// Service implements the administrator use cases.
type Service struct {
	UoW      UnitOfWork
	Sessions SessionStore
	// Hash defaults to the platform Argon2id cost; tests replace it.
	Hash func(string) (string, error)
	// NewPassword defaults to a random temporary password; tests replace it.
	NewPassword func() (string, error)
}

func page(p, s int) (int, int) {
	if p < 1 {
		p = 1
	}
	if s < 1 || s > MaxPageSize {
		s = DefaultPageSize
	}
	return p, s
}

func companyOf(a domain.Actor) (uuid.UUID, error) {
	if a.CompanyID == nil {
		return uuid.Nil, domerr.Forbidden("a company context is required")
	}
	return *a.CompanyID, nil
}

func (s *Service) hash(p string) (string, error) {
	if s.Hash != nil {
		return s.Hash(p)
	}
	return crypto.HashPassword(p, crypto.DefaultPasswordParams)
}

func (s *Service) newPassword() (string, error) {
	if s.NewPassword != nil {
		return s.NewPassword()
	}
	return tempPassword()
}

// ListUsers pages the company's accounts.
func (s *Service) ListUsers(ctx context.Context, a domain.Actor, f UserFilter) (*UserPage, error) {
	cid, err := companyOf(a)
	if err != nil {
		return nil, err
	}
	f.Page, f.Size = page(f.Page, f.Size)
	out := &UserPage{Items: []UserView{}, Page: f.Page, Size: f.Size}
	err = s.UoW.Do(ctx, a, "", func(ctx context.Context, tx Tx) error {
		items, total, err := tx.ListUsers(ctx, cid, f)
		out.Total = total
		out.Items = append(out.Items, items...)
		return err
	})
	return out, err
}

func (s *Service) revoke(ctx context.Context, tx Tx, userID uuid.UUID, reason string) error {
	sids, err := tx.RevokeSessions(ctx, userID, reason)
	if err != nil {
		return err
	}
	return s.Sessions.DropSessions(ctx, sids...)
}

// mutate loads the user FOR UPDATE inside the tenant transaction, runs fn, audits and returns the fresh view.
func (s *Service) mutate(ctx context.Context, a domain.Actor, id uuid.UUID, action, reason string, fn func(ctx context.Context, tx Tx, cur UserView) (any, error)) (out UserView, err error) {
	cid, err := companyOf(a)
	if err != nil {
		return out, err
	}
	err = s.UoW.Do(ctx, a, "user", func(ctx context.Context, tx Tx) error {
		cur, err := tx.LockUser(ctx, id, cid)
		if errors.Is(err, domain.ErrNoRows) {
			return domerr.NotFound("user not found")
		}
		if err != nil {
			return err
		}
		extra, err := fn(ctx, tx, cur)
		if err != nil {
			return err
		}
		if out, err = tx.User(ctx, id); err != nil {
			return err
		}
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &cid, Action: action, EntityType: "user", EntityID: id.String(),
			Previous: map[string]any{"role": cur.Role, "status": cur.Status, "totp_enabled": cur.TOTPEnabled, "locked": cur.Locked},
			New:      map[string]any{"role": out.Role, "status": out.Status, "totp_enabled": out.TOTPEnabled, "locked": out.Locked, "detail": extra}, Reason: reason})
	})
	return out, err
}

// SetRole changes a company user's role. It never touches your own account, never removes the
// last administrator, and never demotes a supervisor who still has direct reports.
func (s *Service) SetRole(ctx context.Context, a domain.Actor, id uuid.UUID, in RoleInput) (UserView, error) {
	if id == a.UserID {
		return UserView{}, domerr.Conflict("you cannot change your own role")
	}
	return s.mutate(ctx, a, id, "USER_ROLE_CHANGED", in.Reason, func(ctx context.Context, tx Tx, cur UserView) (any, error) {
		if cur.Role == in.Role {
			return nil, domerr.Conflict("the user already has this role")
		}
		if cur.Role == "PLATFORM_ADMIN" {
			return nil, domerr.Forbidden("platform administrators are managed by the platform")
		}
		if cur.Role == "COMPANY_ADMIN" {
			n, err := tx.CountOtherActiveAdmins(ctx, *a.CompanyID, id)
			if err != nil {
				return nil, err
			}
			if n == 0 {
				return nil, domerr.Conflict("the company needs at least one active administrator")
			}
		}
		if cur.Role == "SUPERVISOR" {
			n, err := tx.CountOpenReports(ctx, id)
			if err != nil {
				return nil, err
			}
			if n > 0 {
				return nil, domerr.Conflict("reassign the supervisor's direct reports first")
			}
		}
		if err := tx.SetUserRole(ctx, id, in.Role); err != nil {
			return nil, err
		}
		return nil, s.revoke(ctx, tx, id, "role changed")
	})
}

// Unlock clears the failed-attempt counter and any lockout.
func (s *Service) Unlock(ctx context.Context, a domain.Actor, id uuid.UUID) (UserView, error) {
	return s.mutate(ctx, a, id, "USER_UNLOCKED", "", func(ctx context.Context, tx Tx, cur UserView) (any, error) {
		return nil, tx.ClearLockout(ctx, id)
	})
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
func (s *Service) ResetPassword(ctx context.Context, a domain.Actor, id uuid.UUID) (*TempPassword, error) {
	tmp, err := s.newPassword()
	if err != nil {
		return nil, domerr.Internal(err)
	}
	hash, err := s.hash(tmp)
	if err != nil {
		return nil, domerr.Internal(err)
	}
	v, err := s.mutate(ctx, a, id, "USER_PASSWORD_RESET", "", func(ctx context.Context, tx Tx, cur UserView) (any, error) {
		if cur.Role == "PLATFORM_ADMIN" {
			return nil, domerr.Forbidden("platform administrators are managed by the platform")
		}
		if err := tx.SetPassword(ctx, id, hash, true); err != nil {
			return nil, err
		}
		if err := tx.ClearLockout(ctx, id); err != nil {
			return nil, err
		}
		return nil, s.revoke(ctx, tx, id, "password reset by admin")
	})
	if err != nil {
		return nil, err
	}
	return &TempPassword{UserView: v, TemporaryPassword: tmp}, nil
}

// DisableTOTP removes a user's second factor (lost device). Roles that enforce TOTP must
// enrol again at the next sign-in; enabling is always done by the user with their own authenticator.
func (s *Service) DisableTOTP(ctx context.Context, a domain.Actor, id uuid.UUID, reason string) (UserView, error) {
	if id == a.UserID {
		return UserView{}, domerr.Conflict("use your own security settings to change your two-factor setup")
	}
	return s.mutate(ctx, a, id, "USER_TOTP_RESET", reason, func(ctx context.Context, tx Tx, cur UserView) (any, error) {
		if !cur.TOTPEnabled {
			return nil, domerr.Conflict("two-factor is not enabled for this user")
		}
		if err := tx.ResetTOTP(ctx, id); err != nil {
			return nil, err
		}
		return nil, s.revoke(ctx, tx, id, "two-factor reset by admin")
	})
}

// Roles lists every role with its permissions and, for company administrators, the head-count.
func (s *Service) Roles(ctx context.Context, a domain.Actor) ([]RoleView, error) {
	out := []RoleView{}
	err := s.UoW.Do(ctx, a, "", func(ctx context.Context, tx Tx) error {
		counts := map[string]int{}
		if a.CompanyID != nil {
			c, err := tx.RoleUserCounts(ctx, *a.CompanyID)
			if err != nil {
				return err
			}
			counts = c
		}
		perms, err := tx.RolePermissions(ctx)
		if err != nil {
			return err
		}
		idx := map[string]int{}
		for _, r := range PlatformRoles {
			idx[r] = len(out)
			out = append(out, RoleView{Role: r, Users: counts[r], Permissions: []PermissionView{}})
		}
		for _, p := range perms {
			out[idx[p.Role]].Permissions = append(out[idx[p.Role]].Permissions, p.PermissionView)
		}
		return nil
	})
	if a.CompanyID != nil { // company users never see the platform tier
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

// AuditLogs pages the audit trail.
func (s *Service) AuditLogs(ctx context.Context, a domain.Actor, f AuditFilter) (*AuditPage, error) {
	f.Page, f.Size = page(f.Page, f.Size)
	out := &AuditPage{Items: []AuditRow{}, Page: f.Page, Size: f.Size}
	err := s.UoW.Do(ctx, a, "", func(ctx context.Context, tx Tx) error {
		items, total, err := tx.AuditLogs(ctx, f)
		out.Total = total
		out.Items = append(out.Items, items...)
		return err
	})
	return out, err
}

// AuditFacets feeds the viewer's filter drop-downs.
func (s *Service) AuditFacets(ctx context.Context, a domain.Actor) (*Facets, error) {
	out := &Facets{Actions: []string{}, EntityTypes: []string{}}
	err := s.UoW.Do(ctx, a, "", func(ctx context.Context, tx Tx) error {
		f, err := tx.AuditFacets(ctx)
		if f != nil {
			out = f
		}
		return err
	})
	return out, err
}

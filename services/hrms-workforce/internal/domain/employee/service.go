package employee

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// Service implements the employee use cases on top of a UnitOfWork.
type Service struct {
	UoW      UnitOfWork
	Sessions SessionStore
	// NewPassword and Hash default to TemporaryPassword and HashPassword; tests replace them.
	NewPassword func() (string, error)
	Hash        func(string) (string, error)
	// Now is the clock; tests replace it.
	Now func() time.Time
}

func (s *Service) newPassword() (string, error) {
	if s.NewPassword != nil {
		return s.NewPassword()
	}
	return TemporaryPassword()
}

func (s *Service) hash(p string) (string, error) {
	if s.Hash != nil {
		return s.Hash(p)
	}
	return HashPassword(p)
}

// issuePassword generates a temporary password and its hash.
func (s *Service) issuePassword() (tmp, hash string, err error) {
	if tmp, err = s.newPassword(); err != nil {
		return "", "", domerr.Internal(err)
	}
	if hash, err = s.hash(tmp); err != nil {
		return "", "", domerr.Internal(err)
	}
	return tmp, hash, nil
}

// ---------------------------------------------------------------------------
// Create
// ---------------------------------------------------------------------------

func (s *Service) Create(ctx context.Context, a domain.Actor, in Input) (*Created, error) {
	if a.CompanyID == nil {
		return nil, ErrCompanyRequired()
	}
	cid := *a.CompanyID
	pr, err := in.parse(true, nil)
	if err != nil {
		return nil, err
	}
	tmp, hash, err := s.issuePassword()
	if err != nil {
		return nil, err
	}

	var out View
	err = s.UoW.Do(ctx, a, "employee", func(ctx context.Context, tx Tx) error {
		if err := checkRefs(ctx, tx, pr, nil); err != nil {
			return err
		}
		co, err := tx.Company(ctx, cid)
		if err != nil {
			return err
		}
		desg, _ := tx.Designation(ctx, pr.in.DesignationID)
		parts := IDParts{Company: co.Code, Designation: desg.IDPrefix, Year: pr.doj.Year()}
		if pr.in.DepartmentID != nil {
			d, _ := tx.Department(ctx, *pr.in.DepartmentID)
			parts.Department = d.Code
		}
		if pr.in.LocationID != nil {
			l, _ := tx.Location(ctx, *pr.in.LocationID)
			parts.Location = l.Code
		}
		tpl, err := ParseIDTemplate(co.IDTemplate, parts)
		if err != nil {
			return ErrIDTemplate(err)
		}
		year := int32(0)
		if co.ResetYearly {
			year = int32(pr.doj.Year())
		}
		seq, err := tx.NextSeq(ctx, cid, tpl.ScopeKey(), year)
		if err != nil {
			return err
		}
		code := tpl.Render(seq)

		v, err := tx.Create(ctx, NewEmployee{CompanyID: cid, CreatedBy: a.UserID, Code: code, Role: pr.role, PasswordHash: hash,
			FullName: strings.TrimSpace(pr.in.FirstName + " " + pr.in.LastName), Doj: pr.doj, Fields: pr.fields()})
		if err != nil {
			return err
		}
		out = v
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &cid, Action: "EMPLOYEE_CREATED", EntityType: "employee", EntityID: v.ID.String(), New: out})
	})
	if err != nil {
		return nil, err
	}
	return &Created{View: out, TemporaryPassword: tmp}, nil
}

// ---------------------------------------------------------------------------
// Read
// ---------------------------------------------------------------------------

// myEmployeeID resolves the caller's employee record (supervisor scoping).
func myEmployeeID(ctx context.Context, tx Tx, a domain.Actor) (uuid.UUID, error) {
	id, err := tx.IDByUser(ctx, a.UserID)
	if err != nil {
		return uuid.Nil, ErrNoProfile()
	}
	return id, nil
}

func (s *Service) List(ctx context.Context, a domain.Actor, lp ListParams) (*Page, error) {
	if lp.Page < 1 {
		lp.Page = 1
	}
	if lp.Size < 1 || lp.Size > MaxPageSize {
		lp.Size = DefaultPageSize
	}
	q := ListQuery{DepartmentID: lp.DepartmentID, ProjectID: lp.ProjectID, SupervisorID: lp.SupervisorID, Size: lp.Size, Offset: (lp.Page - 1) * lp.Size}
	if lp.Status != "" {
		if !validStatus[lp.Status] {
			return nil, domerr.Validation(map[string]string{"status": "unknown status"})
		}
		st := lp.Status
		q.Status = &st
	}
	if text := strings.TrimSpace(lp.Q); text != "" {
		if len(text) > 60 {
			text = text[:60]
		}
		q.Q = &text
	}
	out := &Page{Items: []View{}, Page: lp.Page, Size: lp.Size}
	err := s.UoW.Do(ctx, a, "employee", func(ctx context.Context, tx Tx) error {
		if a.Role == RoleSupervisor {
			me, err := myEmployeeID(ctx, tx, a)
			if err != nil {
				return err
			}
			q.ScopeSupervisor = &me
		}
		rows, total, err := tx.List(ctx, q)
		out.Total = total
		out.Items = append(out.Items, rows...)
		return err
	})
	return out, err
}

func (s *Service) Get(ctx context.Context, a domain.Actor, id uuid.UUID) (*View, error) {
	var out View
	err := s.UoW.Do(ctx, a, "employee", func(ctx context.Context, tx Tx) error {
		g, err := tx.View(ctx, id)
		if err != nil {
			return err
		}
		if a.Role == RoleSupervisor {
			me, err := myEmployeeID(ctx, tx, a)
			if err != nil {
				return err
			}
			if g.ID != me && (g.SupervisorID == nil || *g.SupervisorID != me) {
				// out of scope: indistinguishable from "does not exist"
				return domerr.NotFound("employee not found")
			}
		}
		if g.DOJLocked, err = tx.HasServiceRecords(ctx, id); err != nil {
			return err
		}
		out = g
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Me returns the caller's own employee record.
func (s *Service) Me(ctx context.Context, a domain.Actor) (*View, error) {
	var out View
	err := s.UoW.Do(ctx, a, "employee profile", func(ctx context.Context, tx Tx) error {
		id, err := tx.IDByUser(ctx, a.UserID)
		if err != nil {
			return err
		}
		v, err := tx.View(ctx, id)
		out = v
		return err
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ---------------------------------------------------------------------------
// Update
// ---------------------------------------------------------------------------

func (s *Service) Update(ctx context.Context, a domain.Actor, id uuid.UUID, in Input) (*View, error) {
	var out View
	err := s.UoW.Do(ctx, a, "employee", func(ctx context.Context, tx Tx) error {
		cur, err := tx.Lock(ctx, id)
		if err != nil {
			return err
		}
		before, err := tx.View(ctx, id)
		if err != nil {
			return err
		}
		if cur.Status == StatusExited {
			return ErrExitedNotEditable()
		}
		pr, err := in.parse(false, &cur)
		if err != nil {
			return err
		}
		if err := checkRefs(ctx, tx, pr, &id); err != nil {
			return err
		}
		role := before.Role
		if in.Role != "" {
			role = pr.role
		}
		if role != before.Role && before.Role == RoleSupervisor {
			has, err := tx.HasDirectReports(ctx, id, false)
			if err != nil {
				return err
			}
			if has {
				return ErrSupervisorHasReports()
			}
		}
		if !sameDay(pr.doj, cur.Doj) {
			locked, err := tx.HasServiceRecords(ctx, id)
			if err != nil {
				return err
			}
			if locked {
				return ErrJoiningDateLocked()
			}
			if err := tx.SetJoiningDate(ctx, id, pr.doj); err != nil {
				return err
			}
		}
		if err := tx.Update(ctx, id, pr.fields()); err != nil {
			return err
		}
		name := strings.TrimSpace(pr.in.FirstName + " " + pr.in.LastName)
		if err := tx.UpdateUserProfile(ctx, cur.UserID, name, pr.email, pr.mobile); err != nil {
			return err
		}
		if role != before.Role {
			if err := tx.SetUserRole(ctx, cur.UserID, role); err != nil {
				return err
			}
			if err := s.revoke(ctx, tx, cur.UserID, "role changed"); err != nil {
				return err
			}
		}
		after, err := tx.View(ctx, id)
		if err != nil {
			return err
		}
		if after.DOJLocked, err = tx.HasServiceRecords(ctx, id); err != nil {
			return err
		}
		out = after
		if err := tx.Audit(ctx, domain.AuditEntry{CompanyID: &cur.CompanyID, Action: "EMPLOYEE_UPDATED", EntityType: "employee", EntityID: id.String(),
			Previous: before, New: out}); err != nil {
			return err
		}
		// A changed department, designation, location or project is a movement: keep it in the history.
		if typ, moved := classify(placementOf(before), placementOf(after), true); moved {
			return s.recordMovement(ctx, tx, a, before, after, typ, SourceProfileUpdate, "", s.today())
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// revoke kills every session of a user, in the DB and in the Redis live-set.
func (s *Service) revoke(ctx context.Context, tx Tx, userID uuid.UUID, reason string) error {
	sids, err := tx.RevokeSessions(ctx, userID, reason)
	if err != nil {
		return err
	}
	// Redis is dropped inside the tx callback: if the tx later fails the user merely
	// has to sign in again, which is the safe direction.
	return s.Sessions.DropSessions(ctx, sids...)
}

// ---------------------------------------------------------------------------
// Lifecycle
// ---------------------------------------------------------------------------

func (s *Service) SetStatus(ctx context.Context, a domain.Actor, id uuid.UUID, in StatusInput) (*View, error) {
	target := in.Status
	reason := strings.TrimSpace(in.Reason)
	var exit *time.Time
	if target == StatusExited {
		d, ok := parseDate(in.ExitDate)
		if !ok {
			return nil, domerr.Validation(map[string]string{"exit_date": "required for EXITED (YYYY-MM-DD)"})
		}
		exit = &d
	}
	if target != StatusActive && len([]rune(reason)) < 5 {
		return nil, domerr.Validation(map[string]string{"reason": "a reason of at least 5 characters is required"})
	}
	var out View
	err := s.UoW.Do(ctx, a, "employee", func(ctx context.Context, tx Tx) error {
		cur, err := tx.Lock(ctx, id)
		if err != nil {
			return err
		}
		if cur.UserID == a.UserID {
			return ErrSelfStatusChange()
		}
		if cur.Status == StatusExited {
			return ErrExitedNotChangeable()
		}
		if cur.Status == target {
			return ErrAlreadyInStatus(target)
		}
		if exit != nil && exit.Before(cur.Doj) {
			return domerr.Validation(map[string]string{"exit_date": "cannot be before the date of joining"})
		}
		if target == StatusExited || target == StatusSuspended {
			has, err := tx.HasDirectReports(ctx, id, true)
			if err != nil {
				return err
			}
			if has {
				return ErrHasActiveReports()
			}
		}
		var rs *string
		if reason != "" {
			rs = &reason
		}
		if target == StatusActive {
			rs = nil
		}
		if err := tx.SetExit(ctx, id, target, exit, rs); err != nil {
			return err
		}
		acct := AccountActive
		if target == StatusExited || target == StatusSuspended {
			acct = AccountDisabled
		}
		if err := tx.SetUserStatus(ctx, cur.UserID, acct); err != nil {
			return err
		}
		if acct == AccountDisabled {
			if err := s.revoke(ctx, tx, cur.UserID, "employment status: "+target); err != nil {
				return err
			}
		}
		g, err := tx.View(ctx, id)
		if err != nil {
			return err
		}
		out = g
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &cur.CompanyID, Action: "EMPLOYEE_STATUS_CHANGED", EntityType: "employee", EntityID: id.String(),
			Previous: map[string]any{"status": cur.Status}, New: map[string]any{"status": target, "exit_date": dstr(exit)}, Reason: reason})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ResetPassword issues a new temporary password (admin action). The user must change
// it at next sign-in and every existing session is revoked.
func (s *Service) ResetPassword(ctx context.Context, a domain.Actor, id uuid.UUID) (*Created, error) {
	tmp, hash, err := s.issuePassword()
	if err != nil {
		return nil, err
	}
	var out View
	err = s.UoW.Do(ctx, a, "employee", func(ctx context.Context, tx Tx) error {
		cur, err := tx.Lock(ctx, id)
		if err != nil {
			return err
		}
		if cur.Status == StatusExited {
			return ErrEmployeeExited()
		}
		if err := tx.SetPassword(ctx, cur.UserID, hash); err != nil {
			return err
		}
		if err := s.revoke(ctx, tx, cur.UserID, "password reset by admin"); err != nil {
			return err
		}
		g, err := tx.View(ctx, id)
		if err != nil {
			return err
		}
		out = g
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &cur.CompanyID, Action: "EMPLOYEE_PASSWORD_RESET", EntityType: "employee", EntityID: id.String()})
	})
	if err != nil {
		return nil, err
	}
	return &Created{View: out, TemporaryPassword: tmp}, nil
}

func sameDay(a, b time.Time) bool { return a.Format(time.DateOnly) == b.Format(time.DateOnly) }

package people

import (
	"context"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

func (s *Service) ListAnnouncements(ctx context.Context, a domain.Actor, page, size int) (out []AnnouncementView, err error) {
	err = s.do(ctx, a, "announcement", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		out, err = tx.ListAnnouncements(ctx, size, (page-1)*size)
		return err
	})
	return nonNil(out), err
}

// SaveAnnouncement publishes (id == nil) or edits an announcement.
func (s *Service) SaveAnnouncement(ctx context.Context, a domain.Actor, id *uuid.UUID, in AnnouncementInput) (out AnnouncementView, err error) {
	if in.Priority == "" {
		in.Priority = "NORMAL"
	}
	in.Title, in.Body = clean(in.Title), clean(in.Body)
	if in.Title == "" || in.Body == "" {
		return out, domerr.Validation(map[string]string{"title": "title and body are required"})
	}
	if in.ExpiresAt != nil && !in.ExpiresAt.After(s.now()) {
		return out, domerr.Validation(map[string]string{"expires_at": "must be in the future"})
	}
	err = s.do(ctx, a, "announcement", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		n := NewAnnouncement{Title: in.Title, Body: in.Body, Priority: in.Priority, DepartmentID: in.DepartmentID, ExpiresAt: in.ExpiresAt, PublishedBy: a.UserID, PublishedAt: s.now()}
		var rid uuid.UUID
		if id == nil {
			var err error
			if rid, err = tx.InsertAnnouncement(ctx, n); err != nil {
				return err
			}
			if err := audit(ctx, tx, cid, "announcement.publish", "announcement", rid.String(), nil, in, ""); err != nil {
				return err
			}
		} else {
			rid = *id
			ok, err := tx.UpdateAnnouncement(ctx, rid, n)
			if err != nil {
				return err
			}
			if !ok {
				return domerr.NotFound("announcement not found")
			}
			if err := audit(ctx, tx, cid, "announcement.update", "announcement", rid.String(), nil, in, ""); err != nil {
				return err
			}
		}
		out, err = tx.Announcement(ctx, rid)
		return err
	})
	return
}

// WithdrawAnnouncement takes an announcement off the feed without deleting it.
func (s *Service) WithdrawAnnouncement(ctx context.Context, a domain.Actor, id uuid.UUID) (out AnnouncementView, err error) {
	err = s.do(ctx, a, "announcement", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		ok, err := tx.WithdrawAnnouncement(ctx, id)
		if err != nil {
			return err
		}
		if !ok {
			return domerr.NotFound("announcement not found")
		}
		if err := audit(ctx, tx, cid, "announcement.withdraw", "announcement", id.String(), nil, nil, ""); err != nil {
			return err
		}
		out, err = tx.Announcement(ctx, id)
		return err
	})
	return
}

// MyAnnouncements is the employee feed: active, unexpired, for everyone or the caller's department.
func (s *Service) MyAnnouncements(ctx context.Context, a domain.Actor, page, size int) (out []AnnouncementView, err error) {
	err = s.do(ctx, a, "announcement", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		admin := a.Role == "COMPANY_ADMIN"
		var dept *uuid.UUID
		if !admin {
			me, err := employeeOf(ctx, tx, a)
			if err != nil {
				return err
			}
			if dept, err = tx.EmployeeDepartment(ctx, me); err != nil {
				return err
			}
		}
		out, err = tx.Feed(ctx, s.now(), dept, admin, size, (page-1)*size)
		return err
	})
	return nonNil(out), err
}

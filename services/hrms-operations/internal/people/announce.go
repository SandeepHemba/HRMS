package people

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

type AnnouncementInput struct {
	Title        string     `json:"title" binding:"required,min=1,max=160"`
	Body         string     `json:"body" binding:"required,min=1,max=4000"`
	Priority     string     `json:"priority" binding:"omitempty,oneof=NORMAL URGENT"`
	DepartmentID *uuid.UUID `json:"target_department_id"`
	ExpiresAt    *time.Time `json:"expires_at"`
}

type AnnouncementView struct {
	ID           uuid.UUID  `json:"id"`
	Title        string     `json:"title"`
	Body         string     `json:"body"`
	Priority     string     `json:"priority"`
	DepartmentID *uuid.UUID `json:"target_department_id"`
	Department   string     `json:"target_department,omitempty"`
	PublishedAt  time.Time  `json:"published_at"`
	ExpiresAt    *time.Time `json:"expires_at"`
	IsActive     bool       `json:"is_active"`
}

const annSelect = `SELECT a.id, a.title, a.body, a.priority, a.target_department_id, COALESCE(d.name,''), a.published_at, a.expires_at, a.is_active
	FROM announcements a LEFT JOIN departments d ON d.company_id=a.company_id AND d.id=a.target_department_id`

func scanAnn(r pgx.Row) (v AnnouncementView, err error) {
	err = r.Scan(&v.ID, &v.Title, &v.Body, &v.Priority, &v.DepartmentID, &v.Department, &v.PublishedAt, &v.ExpiresAt, &v.IsActive)
	return
}

func (s *Service) ListAnnouncements(ctx context.Context, p middleware.Principal, page, size int) (out []AnnouncementView, err error) {
	out = []AnnouncementView{}
	err = s.tx(ctx, p, "announcement", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		rows, err := tx.Query(ctx, annSelect+` WHERE a.company_id=$1 ORDER BY a.published_at DESC LIMIT $2 OFFSET $3`, cid, size, (page-1)*size)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v, err := scanAnn(rows)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

func (s *Service) SaveAnnouncement(ctx context.Context, p middleware.Principal, id *uuid.UUID, in AnnouncementInput) (out AnnouncementView, err error) {
	if in.Priority == "" {
		in.Priority = "NORMAL"
	}
	in.Title, in.Body = clean(in.Title), clean(in.Body)
	if in.Title == "" || in.Body == "" {
		return out, httpx.Validation(map[string]string{"title": "title and body are required"})
	}
	if in.ExpiresAt != nil && !in.ExpiresAt.After(s.now()) {
		return out, httpx.Validation(map[string]string{"expires_at": "must be in the future"})
	}
	err = s.tx(ctx, p, "announcement", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		var rid uuid.UUID
		if id == nil {
			err := tx.QueryRow(ctx, `INSERT INTO announcements (company_id, title, body, priority, target_department_id, published_by, published_at, expires_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, cid, in.Title, in.Body, in.Priority, in.DepartmentID, p.UserID, s.now(), in.ExpiresAt).Scan(&rid)
			if err != nil {
				return err
			}
			if err := auditLog(ctx, q, cid, "announcement.publish", "announcement", rid.String(), nil, in, ""); err != nil {
				return err
			}
		} else {
			rid = *id
			tag, err := tx.Exec(ctx, `UPDATE announcements SET title=$3, body=$4, priority=$5, target_department_id=$6, expires_at=$7 WHERE id=$1 AND company_id=$2`,
				rid, cid, in.Title, in.Body, in.Priority, in.DepartmentID, in.ExpiresAt)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return httpx.NotFound("announcement not found")
			}
			if err := auditLog(ctx, q, cid, "announcement.update", "announcement", rid.String(), nil, in, ""); err != nil {
				return err
			}
		}
		out, err = scanAnn(tx.QueryRow(ctx, annSelect+` WHERE a.id=$1 AND a.company_id=$2`, rid, cid))
		return err
	})
	return
}

func (s *Service) WithdrawAnnouncement(ctx context.Context, p middleware.Principal, id uuid.UUID) (out AnnouncementView, err error) {
	err = s.tx(ctx, p, "announcement", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		tag, err := tx.Exec(ctx, `UPDATE announcements SET is_active=false WHERE id=$1 AND company_id=$2`, id, cid)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("announcement not found")
		}
		if err := auditLog(ctx, q, cid, "announcement.withdraw", "announcement", id.String(), nil, nil, ""); err != nil {
			return err
		}
		out, err = scanAnn(tx.QueryRow(ctx, annSelect+` WHERE a.id=$1 AND a.company_id=$2`, id, cid))
		return err
	})
	return
}

// MyAnnouncements is the employee feed: active, unexpired, for everyone or the caller's department.
func (s *Service) MyAnnouncements(ctx context.Context, p middleware.Principal, page, size int) (out []AnnouncementView, err error) {
	out = []AnnouncementView{}
	err = s.tx(ctx, p, "announcement", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		var dept *uuid.UUID
		if p.Role != "COMPANY_ADMIN" {
			me, err := employeeOf(ctx, tx, p)
			if err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `SELECT department_id FROM employees WHERE id=$1 AND company_id=$2`, me, cid).Scan(&dept); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, annSelect+` WHERE a.company_id=$1 AND a.is_active AND (a.expires_at IS NULL OR a.expires_at > $2)
			AND (a.target_department_id IS NULL OR a.target_department_id = $3 OR $4)
			ORDER BY (a.priority='URGENT') DESC, a.published_at DESC LIMIT $5 OFFSET $6`, cid, s.now(), dept, p.Role == "COMPANY_ADMIN", size, (page-1)*size)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v, err := scanAnn(rows)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

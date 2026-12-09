package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/domain/people"
)

const annSelect = `SELECT a.id, a.title, a.body, a.priority, a.target_department_id, COALESCE(d.name,''), a.published_at, a.expires_at, a.is_active
	FROM announcements a LEFT JOIN departments d ON d.company_id=a.company_id AND d.id=a.target_department_id`

func scanAnn(r pgx.Row) (v people.AnnouncementView, err error) {
	err = r.Scan(&v.ID, &v.Title, &v.Body, &v.Priority, &v.DepartmentID, &v.Department, &v.PublishedAt, &v.ExpiresAt, &v.IsActive)
	return
}

func (t *peopleTx) ListAnnouncements(ctx context.Context, size, offset int) ([]people.AnnouncementView, error) {
	rows, err := t.tx.Query(ctx, annSelect+` WHERE a.company_id=$1 ORDER BY a.published_at DESC LIMIT $2 OFFSET $3`, t.cid, size, offset)
	return collect(rows, err, scanAnn)
}

func (t *peopleTx) InsertAnnouncement(ctx context.Context, a people.NewAnnouncement) (id uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `INSERT INTO announcements (company_id, title, body, priority, target_department_id, published_by, published_at, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, t.cid, a.Title, a.Body, a.Priority, a.DepartmentID, a.PublishedBy, a.PublishedAt, a.ExpiresAt).Scan(&id)
	return
}

func (t *peopleTx) UpdateAnnouncement(ctx context.Context, id uuid.UUID, a people.NewAnnouncement) (bool, error) {
	tag, err := t.tx.Exec(ctx, `UPDATE announcements SET title=$3, body=$4, priority=$5, target_department_id=$6, expires_at=$7 WHERE id=$1 AND company_id=$2`,
		id, t.cid, a.Title, a.Body, a.Priority, a.DepartmentID, a.ExpiresAt)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (t *peopleTx) WithdrawAnnouncement(ctx context.Context, id uuid.UUID) (bool, error) {
	tag, err := t.tx.Exec(ctx, `UPDATE announcements SET is_active=false WHERE id=$1 AND company_id=$2`, id, t.cid)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (t *peopleTx) Announcement(ctx context.Context, id uuid.UUID) (people.AnnouncementView, error) {
	v, err := scanAnn(t.tx.QueryRow(ctx, annSelect+` WHERE a.id=$1 AND a.company_id=$2`, id, t.cid))
	return v, nr(err)
}

func (t *peopleTx) Feed(ctx context.Context, now time.Time, department *uuid.UUID, admin bool, size, offset int) ([]people.AnnouncementView, error) {
	rows, err := t.tx.Query(ctx, annSelect+` WHERE a.company_id=$1 AND a.is_active AND (a.expires_at IS NULL OR a.expires_at > $2)
		AND (a.target_department_id IS NULL OR a.target_department_id = $3 OR $4)
		ORDER BY (a.priority='URGENT') DESC, a.published_at DESC LIMIT $5 OFFSET $6`, t.cid, now, department, admin, size, offset)
	return collect(rows, err, scanAnn)
}

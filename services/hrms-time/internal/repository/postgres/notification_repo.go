package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/domain/inbox"
	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/domain/leave"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/domain"
)

// Inbox implements inbox.Repository.
type Inbox struct{ Store *Store }

var _ inbox.Repository = (*Inbox)(nil)

// List returns the newest notifications of the caller and the unread total.
func (r *Inbox) List(ctx context.Context, a domain.Actor, limit int) (inbox.Box, error) {
	out := inbox.Box{Items: []inbox.Item{}}
	err := r.Store.runTx(ctx, a, "notification", func(ctx context.Context, tx pgx.Tx, _ *db.Queries) error {
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE user_id=$1 AND read_at IS NULL`, a.UserID).Scan(&out.Unread); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, kind, title, body, link, read_at, created_at FROM notifications WHERE user_id=$1 ORDER BY created_at DESC LIMIT $2`, a.UserID, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var i inbox.Item
			if err := rows.Scan(&i.ID, &i.Kind, &i.Title, &i.Body, &i.Link, &i.ReadAt, &i.CreatedAt); err != nil {
				return err
			}
			out.Items = append(out.Items, i)
		}
		return rows.Err()
	})
	return out, err
}

// MarkRead marks the caller's notifications read.
func (r *Inbox) MarkRead(ctx context.Context, a domain.Actor, ids []uuid.UUID) error {
	return r.Store.runTx(ctx, a, "notification", func(ctx context.Context, tx pgx.Tx, _ *db.Queries) error {
		_, err := tx.Exec(ctx, `UPDATE notifications SET read_at=now() WHERE user_id=$1 AND read_at IS NULL AND (cardinality($2::uuid[])=0 OR id=ANY($2::uuid[]))`, a.UserID, append([]uuid.UUID{}, ids...))
		return err
	})
}

// ---- leave: who is told, and who acted ------------------------------------------

// Notify writes one notification per distinct recipient.
func (t *leaveTx) Notify(ctx context.Context, companyID uuid.UUID, users []uuid.UUID, n leave.Notice) error {
	if len(users) == 0 {
		return nil
	}
	_, err := t.tx.Exec(ctx, `INSERT INTO notifications (company_id, user_id, kind, title, body, link)
		SELECT $1, u.id, $3, $4, $5, CASE WHEN $6 = 'APPROVALS' THEN CASE WHEN u.role::text='COMPANY_ADMIN' THEN '/admin/approvals' ELSE '/supervisor/approvals' END ELSE $6 END
		FROM users u WHERE u.id = ANY($2::uuid[]) AND u.company_id = $1`, companyID, users, n.Kind, n.Title, n.Body, n.Link)
	return err
}

// Approvers returns who acts on an employee's requests: the supervisor, else the company administrators.
func (t *leaveTx) Approvers(ctx context.Context, e leave.Employee) ([]uuid.UUID, error) {
	rows, err := t.tx.Query(ctx, `WITH sup AS (
			SELECT u.id FROM employees s JOIN users u ON u.id = s.user_id AND u.status::text = 'ACTIVE' WHERE s.id = $1 AND s.company_id = $2)
		SELECT id FROM sup
		UNION ALL
		SELECT id FROM users WHERE company_id = $2 AND role::text = 'COMPANY_ADMIN' AND status::text = 'ACTIVE' AND NOT EXISTS (SELECT 1 FROM sup)`,
		e.SupervisorID, e.CompanyID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// actors fills in who applied for and who decided or cancelled each application.
func (t *leaveTx) actors(ctx context.Context, apps []leave.Application) error {
	ids := make([]uuid.UUID, len(apps))
	at := make(map[uuid.UUID]*leave.Application, len(apps))
	for i := range apps {
		ids[i], at[apps[i].ID] = apps[i].ID, &apps[i]
	}
	rows, err := t.tx.Query(ctx, `SELECT a.id, COALESCE(u.full_name, ''), COALESCE(d.full_name, '')
		FROM leave_applications a
		JOIN employees e ON e.id = a.employee_id
		LEFT JOIN users u ON u.id = e.user_id
		LEFT JOIN users d ON d.id = a.decided_by
		WHERE a.id = ANY($1::uuid[])`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var applied, decided string
		if err := rows.Scan(&id, &applied, &decided); err != nil {
			return err
		}
		if a := at[id]; a != nil {
			a.AppliedByName, a.DecidedByName = applied, decided
		}
	}
	return rows.Err()
}

package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/domain/people"
)

const ticketSelect = `SELECT t.id, t.ticket_number, t.employee_id, trim(e.first_name||' '||e.last_name), e.emp_code, t.category, t.subject, t.description,
	t.priority, t.status, t.assigned_to, t.attachment_key IS NOT NULL, t.created_at, t.updated_at
	FROM hr_tickets t JOIN employees e ON e.company_id=t.company_id AND e.id=t.employee_id`

func scanTicket(r pgx.Row) (v people.TicketView, err error) {
	err = r.Scan(&v.ID, &v.Number, &v.EmployeeID, &v.EmployeeName, &v.EmpCode, &v.Category, &v.Subject, &v.Description, &v.Priority, &v.Status, &v.AssignedTo, &v.HasAttachment, &v.CreatedAt, &v.UpdatedAt)
	return
}

// NextTicketNumber serialises numbering per company with a transaction-scoped advisory
// lock, then counts the company's tickets.
func (t *peopleTx) NextTicketNumber(ctx context.Context) (int, error) {
	if _, err := t.tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 13))`, t.cid.String()+":ticket"); err != nil {
		return 0, err
	}
	var n int
	if err := t.tx.QueryRow(ctx, `SELECT count(*) FROM hr_tickets WHERE company_id=$1`, t.cid).Scan(&n); err != nil {
		return 0, err
	}
	return n + 1, nil
}

func (t *peopleTx) InsertTicket(ctx context.Context, n people.NewTicket) (id uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `INSERT INTO hr_tickets (company_id, ticket_number, employee_id, category, subject, description, priority)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, t.cid, n.Number, n.EmployeeID, n.Category, n.Subject, n.Description, n.Priority).Scan(&id)
	return
}

func (t *peopleTx) ListTickets(ctx context.Context, employee *uuid.UUID, status string, size, offset int) ([]people.TicketView, error) {
	rows, err := t.tx.Query(ctx, ticketSelect+` WHERE t.company_id=$1 AND ($2::uuid IS NULL OR t.employee_id=$2) AND ($3='' OR t.status=$3)
		ORDER BY t.created_at DESC LIMIT $4 OFFSET $5`, t.cid, employee, status, size, offset)
	return collect(rows, err, scanTicket)
}

func (t *peopleTx) Ticket(ctx context.Context, id uuid.UUID) (people.TicketView, error) {
	v, err := scanTicket(t.tx.QueryRow(ctx, ticketSelect+` WHERE t.id=$1 AND t.company_id=$2`, id, t.cid))
	return v, nr(err)
}

func (t *peopleTx) TicketMessages(ctx context.Context, id uuid.UUID) ([]people.MessageView, error) {
	rows, err := t.tx.Query(ctx, `SELECT id, author_role, message, created_at FROM hr_ticket_messages WHERE company_id=$1 AND ticket_id=$2 ORDER BY created_at, id`, t.cid, id)
	return collect(rows, err, func(r pgx.Row) (m people.MessageView, err error) {
		err = r.Scan(&m.ID, &m.AuthorRole, &m.Message, &m.CreatedAt)
		return
	})
}

func (t *peopleTx) InsertTicketMessage(ctx context.Context, id, author uuid.UUID, role, message string) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO hr_ticket_messages (company_id, ticket_id, author_user, author_role, message) VALUES ($1,$2,$3,$4,$5)`, t.cid, id, author, role, message)
	return err
}

func (t *peopleTx) ApplyReply(ctx context.Context, id uuid.UUID, status string, admin bool, by uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `UPDATE hr_tickets SET status=$3, assigned_to=CASE WHEN $4 THEN COALESCE(assigned_to,$5) ELSE assigned_to END, updated_at=now() WHERE id=$1 AND company_id=$2`,
		id, t.cid, status, admin, by)
	return err
}

func (t *peopleTx) UpdateTicket(ctx context.Context, id uuid.UUID, status, priority string, by uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `UPDATE hr_tickets SET status=COALESCE(NULLIF($3,''),status), priority=COALESCE(NULLIF($4,''),priority), assigned_to=COALESCE(assigned_to,$5) WHERE id=$1 AND company_id=$2`,
		id, t.cid, status, priority, by)
	return err
}

func (t *peopleTx) SetTicketAttachment(ctx context.Context, id uuid.UUID, key string) error {
	_, err := t.tx.Exec(ctx, `UPDATE hr_tickets SET attachment_key=$3 WHERE id=$1 AND company_id=$2`, id, t.cid, key)
	return err
}

func (t *peopleTx) TicketAttachmentKey(ctx context.Context, id uuid.UUID) (key *string, err error) {
	err = t.tx.QueryRow(ctx, `SELECT attachment_key FROM hr_tickets WHERE id=$1 AND company_id=$2`, id, t.cid).Scan(&key)
	return key, nr(err)
}

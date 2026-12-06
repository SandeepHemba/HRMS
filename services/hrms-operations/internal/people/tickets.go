package people

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

type TicketInput struct {
	Category    string `json:"category" binding:"required,oneof=PAYROLL ATTENDANCE LEAVE UNIFORM DOCUMENTS OTHER"`
	Subject     string `json:"subject" binding:"required,min=1,max=160"`
	Description string `json:"description" binding:"required,min=1,max=4000"`
	Priority    string `json:"priority" binding:"omitempty,oneof=LOW NORMAL HIGH"`
}

type TicketUpdate struct {
	Status   string `json:"status" binding:"omitempty,oneof=OPEN IN_PROGRESS RESOLVED CLOSED"`
	Priority string `json:"priority" binding:"omitempty,oneof=LOW NORMAL HIGH"`
}

type MessageInput struct {
	Message string `json:"message" binding:"required,min=1,max=4000"`
}

type TicketView struct {
	ID            uuid.UUID     `json:"id"`
	Number        string        `json:"ticket_number"`
	EmployeeID    uuid.UUID     `json:"employee_id"`
	EmployeeName  string        `json:"employee_name"`
	EmpCode       string        `json:"emp_code"`
	Category      string        `json:"category"`
	Subject       string        `json:"subject"`
	Description   string        `json:"description"`
	Priority      string        `json:"priority"`
	Status        string        `json:"status"`
	AssignedTo    *uuid.UUID    `json:"assigned_to"`
	HasAttachment bool          `json:"has_attachment"`
	CreatedAt     time.Time     `json:"created_at"`
	UpdatedAt     time.Time     `json:"updated_at"`
	Messages      []MessageView `json:"messages,omitempty"`
}

type MessageView struct {
	ID         uuid.UUID `json:"id"`
	AuthorRole string    `json:"author_role"`
	Message    string    `json:"message"`
	CreatedAt  time.Time `json:"created_at"`
}

const ticketSelect = `SELECT t.id, t.ticket_number, t.employee_id, trim(e.first_name||' '||e.last_name), e.emp_code, t.category, t.subject, t.description,
	t.priority, t.status, t.assigned_to, t.attachment_key IS NOT NULL, t.created_at, t.updated_at
	FROM hr_tickets t JOIN employees e ON e.company_id=t.company_id AND e.id=t.employee_id`

func scanTicket(r pgx.Row) (v TicketView, err error) {
	err = r.Scan(&v.ID, &v.Number, &v.EmployeeID, &v.EmployeeName, &v.EmpCode, &v.Category, &v.Subject, &v.Description, &v.Priority, &v.Status, &v.AssignedTo, &v.HasAttachment, &v.CreatedAt, &v.UpdatedAt)
	return
}

func loadMessages(ctx context.Context, tx pgx.Tx, cid, ticket uuid.UUID) ([]MessageView, error) {
	rows, err := tx.Query(ctx, `SELECT id, author_role, message, created_at FROM hr_ticket_messages WHERE company_id=$1 AND ticket_id=$2 ORDER BY created_at, id`, cid, ticket)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MessageView{}
	for rows.Next() {
		var m MessageView
		if err := rows.Scan(&m.ID, &m.AuthorRole, &m.Message, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// loadTicket returns a ticket with its thread; mine>0 restricts it to that employee (an IDOR guard).
func loadTicket(ctx context.Context, tx pgx.Tx, cid, id uuid.UUID, mine *uuid.UUID) (TicketView, error) {
	v, err := scanTicket(tx.QueryRow(ctx, ticketSelect+` WHERE t.id=$1 AND t.company_id=$2`, id, cid))
	if err == pgx.ErrNoRows || (err == nil && mine != nil && v.EmployeeID != *mine) {
		return v, httpx.NotFound("ticket not found")
	}
	if err != nil {
		return v, err
	}
	v.Messages, err = loadMessages(ctx, tx, cid, id)
	return v, err
}

func (s *Service) CreateTicket(ctx context.Context, p middleware.Principal, in TicketInput) (out TicketView, err error) {
	in.Subject, in.Description = clean(in.Subject), clean(in.Description)
	if in.Subject == "" || in.Description == "" {
		return out, httpx.Validation(map[string]string{"subject": "subject and description are required"})
	}
	if in.Priority == "" {
		in.Priority = "NORMAL"
	}
	err = s.tx(ctx, p, "ticket", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		me, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 13))`, cid.String()+":ticket"); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM hr_tickets WHERE company_id=$1`, cid).Scan(&n); err != nil {
			return err
		}
		var id uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO hr_tickets (company_id, ticket_number, employee_id, category, subject, description, priority)
			VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, cid, fmt.Sprintf("TKT-%06d", n+1), me, in.Category, in.Subject, in.Description, in.Priority).Scan(&id); err != nil {
			return err
		}
		out, err = loadTicket(ctx, tx, cid, id, nil)
		return err
	})
	return
}

func (s *Service) ListTickets(ctx context.Context, p middleware.Principal, admin bool, status string, page, size int) (out []TicketView, err error) {
	out = []TicketView{}
	if status != "" && status != "OPEN" && status != "IN_PROGRESS" && status != "RESOLVED" && status != "CLOSED" {
		return out, httpx.Validation(map[string]string{"status": "unknown status"})
	}
	err = s.tx(ctx, p, "ticket", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		var me *uuid.UUID
		if !admin {
			id, err := employeeOf(ctx, tx, p)
			if err != nil {
				return err
			}
			me = &id
		}
		rows, err := tx.Query(ctx, ticketSelect+` WHERE t.company_id=$1 AND ($2::uuid IS NULL OR t.employee_id=$2) AND ($3='' OR t.status=$3)
			ORDER BY t.created_at DESC LIMIT $4 OFFSET $5`, cid, me, status, size, (page-1)*size)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v, err := scanTicket(rows)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

func (s *Service) GetTicket(ctx context.Context, p middleware.Principal, admin bool, id uuid.UUID) (out TicketView, err error) {
	err = s.tx(ctx, p, "ticket", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		var mine *uuid.UUID
		if !admin {
			me, err := employeeOf(ctx, tx, p)
			if err != nil {
				return err
			}
			mine = &me
		}
		out, err = loadTicket(ctx, tx, cid, id, mine)
		return err
	})
	return
}

// PostMessage adds to the thread. An employee reply to a resolved ticket reopens it; an admin reply opens work.
func (s *Service) PostMessage(ctx context.Context, p middleware.Principal, admin bool, id uuid.UUID, in MessageInput) (out TicketView, err error) {
	in.Message = clean(in.Message)
	if in.Message == "" {
		return out, httpx.Validation(map[string]string{"message": "message is required"})
	}
	err = s.tx(ctx, p, "ticket", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		var mine *uuid.UUID
		if !admin {
			me, err := employeeOf(ctx, tx, p)
			if err != nil {
				return err
			}
			mine = &me
		}
		t, err := loadTicket(ctx, tx, cid, id, mine)
		if err != nil {
			return err
		}
		if t.Status == "CLOSED" {
			return httpx.Conflict("this ticket is closed")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO hr_ticket_messages (company_id, ticket_id, author_user, author_role, message) VALUES ($1,$2,$3,$4,$5)`, cid, id, p.UserID, p.Role, in.Message); err != nil {
			return err
		}
		next := t.Status
		if admin && t.Status == "OPEN" {
			next = "IN_PROGRESS"
		}
		if !admin && t.Status == "RESOLVED" {
			next = "OPEN"
		}
		if _, err := tx.Exec(ctx, `UPDATE hr_tickets SET status=$3, assigned_to=CASE WHEN $4 THEN COALESCE(assigned_to,$5) ELSE assigned_to END, updated_at=now() WHERE id=$1 AND company_id=$2`,
			id, cid, next, admin, p.UserID); err != nil {
			return err
		}
		out, err = loadTicket(ctx, tx, cid, id, nil)
		return err
	})
	return
}

func (s *Service) UpdateTicket(ctx context.Context, p middleware.Principal, id uuid.UUID, in TicketUpdate) (out TicketView, err error) {
	if in.Status == "" && in.Priority == "" {
		return out, httpx.Validation(map[string]string{"status": "set a status or a priority"})
	}
	err = s.tx(ctx, p, "ticket", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		t, err := loadTicket(ctx, tx, cid, id, nil)
		if err != nil {
			return err
		}
		if t.Status == "CLOSED" {
			return httpx.Conflict("this ticket is closed")
		}
		if _, err := tx.Exec(ctx, `UPDATE hr_tickets SET status=COALESCE(NULLIF($3,''),status), priority=COALESCE(NULLIF($4,''),priority), assigned_to=COALESCE(assigned_to,$5) WHERE id=$1 AND company_id=$2`,
			id, cid, in.Status, in.Priority, p.UserID); err != nil {
			return err
		}
		if err := auditLog(ctx, q, cid, "ticket.update", "hr_ticket", id.String(), map[string]string{"status": t.Status, "priority": t.Priority}, in, ""); err != nil {
			return err
		}
		out, err = loadTicket(ctx, tx, cid, id, nil)
		return err
	})
	return
}

// AttachToTicket stores one attachment against the caller's own ticket.
func (s *Service) AttachToTicket(ctx context.Context, p middleware.Principal, id uuid.UUID, filename string, r io.Reader, size int64) (out TicketView, err error) {
	body, ext, ct, err := checkFile(filename, size, r)
	if err != nil {
		return out, err
	}
	if s.Store == nil {
		return out, httpx.Conflict("file storage is not configured")
	}
	err = s.tx(ctx, p, "ticket", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		me, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		t, err := loadTicket(ctx, tx, cid, id, &me)
		if err != nil {
			return err
		}
		if t.Status == "CLOSED" {
			return httpx.Conflict("this ticket is closed")
		}
		key := fmt.Sprintf("tickets/%s/%s%s", cid, id, ext)
		if err := s.Store.Put(ctx, key, body, size, ct); err != nil {
			return httpx.Unavailable("file storage is unavailable", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE hr_tickets SET attachment_key=$3 WHERE id=$1 AND company_id=$2`, id, cid, key); err != nil {
			return err
		}
		out, err = loadTicket(ctx, tx, cid, id, nil)
		return err
	})
	return
}

// TicketAttachmentURL returns a short-lived presigned link; the employee sees only their own tickets.
func (s *Service) TicketAttachmentURL(ctx context.Context, p middleware.Principal, admin bool, id uuid.UUID) (url string, exp time.Time, err error) {
	if s.Store == nil {
		return "", exp, httpx.Conflict("file storage is not configured")
	}
	err = s.tx(ctx, p, "ticket", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		var mine *uuid.UUID
		if !admin {
			me, err := employeeOf(ctx, tx, p)
			if err != nil {
				return err
			}
			mine = &me
		}
		t, err := loadTicket(ctx, tx, cid, id, mine)
		if err != nil {
			return err
		}
		var key *string
		if err := tx.QueryRow(ctx, `SELECT attachment_key FROM hr_tickets WHERE id=$1 AND company_id=$2`, id, cid).Scan(&key); err != nil {
			return err
		}
		if key == nil {
			return httpx.NotFound("this ticket has no attachment")
		}
		url, exp, err = s.Store.PresignGet(ctx, *key, t.Number+"-attachment")
		return err
	})
	return
}

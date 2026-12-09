package people

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// TicketNumber renders the display number of the n-th ticket of a company.
func TicketNumber(n int) string { return fmt.Sprintf("TKT-%06d", n) }

var ticketStatuses = map[string]bool{"OPEN": true, "IN_PROGRESS": true, "RESOLVED": true, "CLOSED": true}

// statusAfterReply is the ticket status once someone replies: an administrator's first
// reply starts work, and an employee's reply reopens a resolved ticket.
func statusAfterReply(status string, admin bool) string {
	switch {
	case admin && status == "OPEN":
		return "IN_PROGRESS"
	case !admin && status == "RESOLVED":
		return "OPEN"
	}
	return status
}

// loadTicket returns a ticket with its thread; mine restricts it to that employee (an IDOR guard).
func loadTicket(ctx context.Context, tx Tx, id uuid.UUID, mine *uuid.UUID) (TicketView, error) {
	v, err := tx.Ticket(ctx, id)
	if noRows(err) || (err == nil && mine != nil && v.EmployeeID != *mine) {
		return v, domerr.NotFound("ticket not found")
	}
	if err != nil {
		return v, err
	}
	v.Messages, err = tx.TicketMessages(ctx, id)
	return v, err
}

// scopeOf restricts a non-admin caller to their own tickets.
func scopeOf(ctx context.Context, tx Tx, a domain.Actor, admin bool) (*uuid.UUID, error) {
	if admin {
		return nil, nil
	}
	me, err := employeeOf(ctx, tx, a)
	if err != nil {
		return nil, err
	}
	return &me, nil
}

func (s *Service) CreateTicket(ctx context.Context, a domain.Actor, in TicketInput) (out TicketView, err error) {
	in.Subject, in.Description = clean(in.Subject), clean(in.Description)
	if in.Subject == "" || in.Description == "" {
		return out, domerr.Validation(map[string]string{"subject": "subject and description are required"})
	}
	if in.Priority == "" {
		in.Priority = "NORMAL"
	}
	err = s.do(ctx, a, "ticket", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		me, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		n, err := tx.NextTicketNumber(ctx)
		if err != nil {
			return err
		}
		id, err := tx.InsertTicket(ctx, NewTicket{Number: TicketNumber(n), EmployeeID: me, Category: in.Category, Subject: in.Subject, Description: in.Description, Priority: in.Priority})
		if err != nil {
			return err
		}
		out, err = loadTicket(ctx, tx, id, nil)
		return err
	})
	return
}

func (s *Service) ListTickets(ctx context.Context, a domain.Actor, admin bool, status string, page, size int) (out []TicketView, err error) {
	if status != "" && !ticketStatuses[status] {
		return []TicketView{}, domerr.Validation(map[string]string{"status": "unknown status"})
	}
	err = s.do(ctx, a, "ticket", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		me, err := scopeOf(ctx, tx, a, admin)
		if err != nil {
			return err
		}
		out, err = tx.ListTickets(ctx, me, status, size, (page-1)*size)
		return err
	})
	return nonNil(out), err
}

func (s *Service) GetTicket(ctx context.Context, a domain.Actor, admin bool, id uuid.UUID) (out TicketView, err error) {
	err = s.do(ctx, a, "ticket", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		mine, err := scopeOf(ctx, tx, a, admin)
		if err != nil {
			return err
		}
		out, err = loadTicket(ctx, tx, id, mine)
		return err
	})
	return
}

// PostMessage adds to the thread. An employee reply to a resolved ticket reopens it; an
// admin reply opens work.
func (s *Service) PostMessage(ctx context.Context, a domain.Actor, admin bool, id uuid.UUID, in MessageInput) (out TicketView, err error) {
	in.Message = clean(in.Message)
	if in.Message == "" {
		return out, domerr.Validation(map[string]string{"message": "message is required"})
	}
	err = s.do(ctx, a, "ticket", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		mine, err := scopeOf(ctx, tx, a, admin)
		if err != nil {
			return err
		}
		t, err := loadTicket(ctx, tx, id, mine)
		if err != nil {
			return err
		}
		if t.Status == "CLOSED" {
			return domerr.Conflict("this ticket is closed")
		}
		if err := tx.InsertTicketMessage(ctx, id, a.UserID, a.Role, in.Message); err != nil {
			return err
		}
		if err := tx.ApplyReply(ctx, id, statusAfterReply(t.Status, admin), admin, a.UserID); err != nil {
			return err
		}
		out, err = loadTicket(ctx, tx, id, nil)
		return err
	})
	return
}

func (s *Service) UpdateTicket(ctx context.Context, a domain.Actor, id uuid.UUID, in TicketUpdate) (out TicketView, err error) {
	if in.Status == "" && in.Priority == "" {
		return out, domerr.Validation(map[string]string{"status": "set a status or a priority"})
	}
	err = s.do(ctx, a, "ticket", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		t, err := loadTicket(ctx, tx, id, nil)
		if err != nil {
			return err
		}
		if t.Status == "CLOSED" {
			return domerr.Conflict("this ticket is closed")
		}
		if err := tx.UpdateTicket(ctx, id, in.Status, in.Priority, a.UserID); err != nil {
			return err
		}
		if err := audit(ctx, tx, cid, "ticket.update", "hr_ticket", id.String(), map[string]string{"status": t.Status, "priority": t.Priority}, in, ""); err != nil {
			return err
		}
		out, err = loadTicket(ctx, tx, id, nil)
		return err
	})
	return
}

// AttachToTicket stores one attachment against the caller's own ticket.
func (s *Service) AttachToTicket(ctx context.Context, a domain.Actor, id uuid.UUID, filename string, r io.Reader, size int64) (out TicketView, err error) {
	body, ext, ct, err := checkFile(filename, size, r)
	if err != nil {
		return out, err
	}
	if s.Store == nil {
		return out, domerr.Conflict("file storage is not configured")
	}
	err = s.do(ctx, a, "ticket", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		me, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		t, err := loadTicket(ctx, tx, id, &me)
		if err != nil {
			return err
		}
		if t.Status == "CLOSED" {
			return domerr.Conflict("this ticket is closed")
		}
		key := fmt.Sprintf("tickets/%s/%s%s", cid, id, ext)
		if err := s.Store.Put(ctx, key, body, size, ct); err != nil {
			return domerr.Unavailable("file storage is unavailable", err)
		}
		if err := tx.SetTicketAttachment(ctx, id, key); err != nil {
			return err
		}
		out, err = loadTicket(ctx, tx, id, nil)
		return err
	})
	return
}

// TicketAttachmentURL returns a short-lived presigned link; the employee sees only their own tickets.
func (s *Service) TicketAttachmentURL(ctx context.Context, a domain.Actor, admin bool, id uuid.UUID) (url string, exp time.Time, err error) {
	if s.Store == nil {
		return "", exp, domerr.Conflict("file storage is not configured")
	}
	err = s.do(ctx, a, "ticket", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		mine, err := scopeOf(ctx, tx, a, admin)
		if err != nil {
			return err
		}
		t, err := loadTicket(ctx, tx, id, mine)
		if err != nil {
			return err
		}
		key, err := tx.TicketAttachmentKey(ctx, id)
		if err != nil {
			return err
		}
		if key == nil {
			return domerr.NotFound("this ticket has no attachment")
		}
		url, exp, err = s.Store.PresignGet(ctx, *key, t.Number+"-attachment")
		return err
	})
	return
}

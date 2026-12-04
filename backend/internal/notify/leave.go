package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SandeepHemba/HRMS/backend/internal/events"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/nats"
)

// LeaveNotifier turns hrms.leave.* events into e-mails (recipients resolved at raise time).
type LeaveNotifier struct {
	Mailer    Mailer
	Log       *slog.Logger
	PublicURL string
}

func (n *LeaveNotifier) Handle(ctx context.Context, m jetstream.Msg) error {
	var ev events.LeaveEvent
	if err := json.Unmarshal(m.Data(), &ev); err != nil {
		return &nats.TermError{Err: fmt.Errorf("decode %s: %w", m.Subject(), err)}
	}
	who := fmt.Sprintf("%s (%s)", ev.EmployeeName, ev.EmpCode)
	span := ev.FromDate
	if ev.ToDate != ev.FromDate {
		span += " to " + ev.ToDate
	}
	var subject, body string
	switch m.Subject() {
	case events.SubjectLeaveRequested:
		subject = "Leave request from " + who
		body = fmt.Sprintf("%s requested %.1f day(s) of %s (%s).\n\nReason: %s\n\nReview: %s/leave/approvals", who, ev.Days, ev.LeaveType, span, ev.Reason, n.PublicURL)
	case events.SubjectLeaveDecided:
		verb := lower(ev.Decision)
		subject = fmt.Sprintf("Leave %s: %s (%s)", verb, ev.LeaveType, span)
		body = fmt.Sprintf("The %s request of %s for %.1f day(s) (%s) was %s.", ev.LeaveType, who, ev.Days, span, verb)
		if ev.Remarks != "" {
			body += "\n\nRemarks: " + ev.Remarks
		}
	default:
		return &nats.TermError{Err: fmt.Errorf("unexpected subject %s", m.Subject())}
	}
	if len(ev.To) == 0 {
		n.Log.WarnContext(ctx, "leave event has no recipients", "subject", m.Subject(), "employee_id", ev.EmployeeID)
		return nil
	}
	return n.Mailer.Send(ctx, ev.To, subject, body+"\n\n-- HRMS")
}

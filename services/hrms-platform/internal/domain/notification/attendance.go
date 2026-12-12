package notification

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/SandeepHemba/HRMS/shared/events"

	"github.com/SandeepHemba/HRMS/shared/timeutil"
)

// AttendanceNotifier turns hrms.attendance.* events into e-mails. Recipients were
// resolved when the event was raised; an empty list is acknowledged silently.
type AttendanceNotifier struct {
	Mailer    Mailer
	Log       *slog.Logger
	PublicURL string
}

func (n *AttendanceNotifier) Handle(ctx context.Context, m Message) error {
	var ev events.AttendanceEvent
	if err := json.Unmarshal(m.Data, &ev); err != nil {
		return &PermanentError{Err: fmt.Errorf("decode %s: %w", m.Subject, err)}
	}
	who := fmt.Sprintf("%s (%s)", ev.EmployeeName, ev.EmpCode)
	var subject, body string
	switch m.Subject {
	case events.SubjectAttLate:
		subject = "Late check-in: " + who
		body = fmt.Sprintf("%s checked in %d minute(s) after the allowed start on %s.", who, ev.LateMin, timeutil.DisplayISODate(ev.BusinessDate))
	case events.SubjectAttReminder:
		subject = "Reminder: please check out"
		body = fmt.Sprintf("You checked in at %s and have not checked out yet. If you do not check out by %s the day will be marked absent automatically.",
			timeutil.DisplayInstant(ev.CheckInAt), ev.DeadlineAt)
	case events.SubjectAttAutoAbsent:
		subject = "Marked absent automatically: " + who
		body = fmt.Sprintf("%s checked in at %s on %s but did not check out by %s, so the day was marked absent.\n\nIf this is wrong, request a regularization from the attendance page.",
			who, timeutil.DisplayInstant(ev.CheckInAt), timeutil.DisplayISODate(ev.BusinessDate), ev.DeadlineAt)
	case events.SubjectAttRegRequested:
		subject = "Regularization request from " + who
		body = fmt.Sprintf("%s asked to regularize attendance for %s.\n\nReason: %s\n\nReview: %s/attendance/regularizations", who, timeutil.DisplayISODate(ev.BusinessDate), ev.Reason, n.PublicURL)
	case events.SubjectAttRegDecided:
		subject = "Your regularization request was " + lower(ev.Decision)
		body = fmt.Sprintf("Your regularization request for %s was %s.", timeutil.DisplayISODate(ev.BusinessDate), lower(ev.Decision))
		if ev.Remarks != "" {
			body += "\n\nRemarks: " + ev.Remarks
		}
	case events.SubjectAttVerified:
		subject = "Your attendance for " + timeutil.DisplayISODate(ev.BusinessDate) + " was verified"
		body = fmt.Sprintf("Your supervisor verified your attendance (%s) for %s.", lower(ev.Decision), ev.BusinessDate)
		if ev.Reason != "" {
			body += "\n\nNote: " + ev.Reason
		}
	case events.SubjectAttOverridden:
		subject = "Your attendance for " + timeutil.DisplayISODate(ev.BusinessDate) + " was updated"
		body = fmt.Sprintf("Your attendance for %s was recorded as %s by your supervisor.\n\nReason: %s", timeutil.DisplayISODate(ev.BusinessDate), lower(ev.Decision), ev.Reason)
	default:
		return &PermanentError{Err: fmt.Errorf("unexpected subject %s", m.Subject)}
	}
	if len(ev.To) == 0 {
		n.Log.WarnContext(ctx, "attendance event has no recipients", "subject", m.Subject, "employee_id", ev.EmployeeID)
		return nil
	}
	return n.Mailer.Send(ctx, ev.To, subject, body+"\n\n-- HRMS")
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

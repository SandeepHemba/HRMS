package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SandeepHemba/HRMS/shared/events"
	"github.com/SandeepHemba/HRMS/shared/platform/nats"
)

// PayrollNotifier e-mails employees when their payslip is ready.
type PayrollNotifier struct {
	Mailer    Mailer
	Log       *slog.Logger
	PublicURL string
}

func (n *PayrollNotifier) Handle(ctx context.Context, m jetstream.Msg) error {
	var ev events.PayslipEvent
	if err := json.Unmarshal(m.Data(), &ev); err != nil {
		return &nats.TermError{Err: fmt.Errorf("decode %s: %w", m.Subject(), err)}
	}
	if m.Subject() != events.SubjectPayslipReady {
		return &nats.TermError{Err: fmt.Errorf("unexpected subject %s", m.Subject())}
	}
	if len(ev.To) == 0 {
		return nil
	}
	period := time.Date(ev.Year, time.Month(ev.Month), 1, 0, 0, 0, 0, time.UTC).Format("January 2006")
	subject := fmt.Sprintf("Your payslip for %s is ready", period)
	body := fmt.Sprintf("Hello %s,\n\nYour payslip for %s from %s is ready (net pay ₹%d.%02d).\n\nView and download it: %s/employee/payslips",
		ev.EmployeeName, period, ev.CompanyName, ev.NetPaise/100, ev.NetPaise%100, n.PublicURL)
	return n.Mailer.Send(ctx, ev.To, subject, body+"\n\n-- HRMS")
}

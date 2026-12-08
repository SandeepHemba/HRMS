package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SandeepHemba/HRMS/shared/events"
	"github.com/SandeepHemba/HRMS/shared/platform/nats"
)

// AuthNotifier turns hrms.auth.* events into e-mails. The code is never logged.
type AuthNotifier struct {
	Mailer Mailer
	Log    *slog.Logger
}

func (n *AuthNotifier) Handle(ctx context.Context, m jetstream.Msg) error {
	if m.Subject() != events.SubjectPasswordReset {
		return &nats.TermError{Err: fmt.Errorf("unexpected subject %s", m.Subject())}
	}
	var ev events.PasswordResetEvent
	if err := json.Unmarshal(m.Data(), &ev); err != nil {
		return &nats.TermError{Err: fmt.Errorf("decode %s: %w", m.Subject(), err)}
	}
	return n.Mailer.Send(ctx, recipients(ev.To), "Your HRMS password reset code",
		fmt.Sprintf("Hello %s,\n\nYour password reset code is %s. It is valid for %d minutes and can be used once.\n\nIf you did not request this, ignore this e-mail; your password has not changed.\n\n-- HRMS",
			ev.Name, ev.OTP, ev.TTLMinutes))
}

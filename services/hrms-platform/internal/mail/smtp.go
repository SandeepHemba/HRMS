// Package mail sends plain-text e-mail over SMTP (or logs and drops it when SMTP is not configured).
package mail

import (
	"context"
	"fmt"
	"log/slog"
	"net/mail"
	"strings"
	"time"

	"github.com/SandeepHemba/HRMS/services/hrms-platform/internal/domain/notification"
	"github.com/SandeepHemba/HRMS/shared/config"
	smtpx "github.com/SandeepHemba/HRMS/shared/platform/mail"
)

// SMTPMailer talks to an SMTP relay (STARTTLS optional, AUTH when credentials set).
type SMTPMailer struct {
	cfg config.SMTP
	log *slog.Logger
}

func NewMailer(cfg config.SMTP, log *slog.Logger) notification.Mailer {
	if cfg.Host == "" {
		return &noopMailer{log: log}
	}
	return &SMTPMailer{cfg: cfg, log: log}
}

type noopMailer struct{ log *slog.Logger }

func (n *noopMailer) Send(ctx context.Context, to []string, subject, _ string) error {
	n.log.WarnContext(ctx, "e-mail suppressed: SMTP_HOST not configured", "recipients", len(to), "subject", subject)
	return nil
}

func (m *SMTPMailer) Send(ctx context.Context, to []string, subject, body string) error {
	if len(to) == 0 {
		return nil
	}
	from, err := mail.ParseAddress(m.cfg.From)
	if err != nil {
		return fmt.Errorf("smtp: invalid SMTP_FROM: %w", err)
	}
	rcpts := make([]string, 0, len(to))
	for _, t := range to {
		a, err := mail.ParseAddress(t)
		if err != nil {
			continue // never fail a whole batch on one malformed address
		}
		rcpts = append(rcpts, a.Address)
	}
	if len(rcpts) == 0 {
		return nil
	}
	msg := strings.Join([]string{
		"From: " + from.String(),
		"To: " + strings.Join(rcpts, ", "),
		"Subject: " + headerSafe(subject),
		"Date: " + time.Now().UTC().Format(time.RFC1123Z),
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"", body,
	}, "\r\n")

	return smtpx.Deliver(ctx, m.cfg, from.Address, rcpts, []byte(msg))
}

// headerSafe strips CR/LF to prevent header injection.
func headerSafe(s string) string { return smtpx.HeaderSafe(s) }

package mail

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/SandeepHemba/HRMS/shared/config"
)

func TestNoSMTPHostFallsBackToLoggingNoop(t *testing.T) {
	m := NewMailer(config.SMTP{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := m.Send(context.Background(), []string{"a@x.co"}, "s", "b"); err != nil {
		t.Fatalf("noop mailer must not fail: %v", err)
	}
	if _, ok := NewMailer(config.SMTP{Host: "smtp.example.com", Port: 25}, nil).(*SMTPMailer); !ok {
		t.Fatal("a configured host must yield the SMTP mailer")
	}
}

func TestHeaderSafeStripsLineBreaks(t *testing.T) {
	if got := headerSafe("Hello\r\nBcc: evil@x.co"); got != "Hello  Bcc: evil@x.co" {
		t.Fatalf("header injection not neutralised: %q", got)
	}
}

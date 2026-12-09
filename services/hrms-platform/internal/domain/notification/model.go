// Package notification turns domain events into e-mails. It knows nothing about NATS or
// Postgres: messages arrive as plain subject and payload, and the platform-admin directory
// and the mailer are interfaces implemented elsewhere.
package notification

import (
	"context"
	"strings"
)

// Mailer sends a plain-text e-mail.
type Mailer interface {
	Send(ctx context.Context, to []string, subject, body string) error
}

// Message is one event as delivered by the transport.
type Message struct {
	Subject string
	Data    []byte
}

// Handler processes one message. Returning a *PermanentError tells the transport never to
// redeliver; any other error means "try again later".
type Handler interface {
	Handle(ctx context.Context, m Message) error
}

// PermanentError marks a message that can never be processed (undecodable, unknown subject).
type PermanentError struct{ Err error }

func (e *PermanentError) Error() string { return e.Err.Error() }
func (e *PermanentError) Unwrap() error { return e.Err }

// AdminDirectory resolves the platform administrators' e-mail addresses.
type AdminDirectory interface {
	PlatformAdminEmails(ctx context.Context) ([]string, error)
}

// recipients lower-cases, trims and de-duplicates addresses, dropping empties.
func recipients(addrs ...string) []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range addrs {
		a = strings.TrimSpace(strings.ToLower(a))
		if a != "" && !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	return out
}

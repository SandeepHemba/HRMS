package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/SandeepHemba/HRMS/backend/internal/db"
	"github.com/SandeepHemba/HRMS/backend/internal/events"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/nats"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/postgres"
)

// CompanyNotifier turns hrms.company.* events into e-mails.
type CompanyNotifier struct {
	DB        *postgres.DB
	Mailer    Mailer
	Log       *slog.Logger
	PublicURL string
	OpsEmail  string // optional fixed ops mailbox in addition to platform admins
}

func (n *CompanyNotifier) Handle(ctx context.Context, m jetstream.Msg) error {
	var ev events.CompanyEvent
	if err := json.Unmarshal(m.Data(), &ev); err != nil {
		return &nats.TermError{Err: fmt.Errorf("decode %s: %w", m.Subject(), err)}
	}
	switch m.Subject() {
	case events.SubjectCompanySubmitted:
		return n.submitted(ctx, ev)
	case events.SubjectCompanyApproved:
		return n.Mailer.Send(ctx, recipients(ev.AdminEmail, ev.ContactEmail),
			"Your HRMS company account is approved",
			fmt.Sprintf("Hello %s,\n\n%s has been approved. You can now sign in with company code %s and your e-mail or mobile number.\n\nSign in: %s\n\n-- HRMS",
				ev.AdminName, ev.LegalName, ev.CompanyCode, n.PublicURL))
	case events.SubjectCompanyRejected:
		return n.Mailer.Send(ctx, recipients(ev.AdminEmail, ev.ContactEmail),
			"Your HRMS company registration was not approved",
			fmt.Sprintf("Hello %s,\n\nThe registration of %s (GSTIN %s) was not approved.\n\nReason: %s\n\nYou may register again with corrected details.\n\n-- HRMS",
				ev.AdminName, ev.LegalName, ev.GSTIN, ev.Reason))
	default:
		return &nats.TermError{Err: fmt.Errorf("unexpected subject %s", m.Subject())}
	}
}

func (n *CompanyNotifier) submitted(ctx context.Context, ev events.CompanyEvent) error {
	if err := n.Mailer.Send(ctx, recipients(ev.AdminEmail),
		"We received your HRMS company registration",
		fmt.Sprintf("Hello %s,\n\nThank you for registering %s (company code %s). The platform team will review it and you will receive another e-mail once it is approved.\n\n-- HRMS",
			ev.AdminName, ev.LegalName, ev.CompanyCode)); err != nil {
		return err
	}
	var ops []string
	err := n.DB.WithSystemTx(ctx, func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		var e error
		ops, e = q.ListPlatformAdminEmails(ctx)
		return e
	})
	if err != nil {
		return err
	}
	if n.OpsEmail != "" {
		ops = append(ops, n.OpsEmail)
	}
	return n.Mailer.Send(ctx, ops,
		"Company registration awaiting approval: "+ev.LegalName,
		fmt.Sprintf("A new company registered and awaits approval.\n\nCompany: %s\nCode: %s\nGSTIN: %s\nAdmin: %s <%s>\n\nReview: %s/platform/companies/%s\n",
			ev.LegalName, ev.CompanyCode, ev.GSTIN, ev.AdminName, ev.AdminEmail, n.PublicURL, ev.CompanyID))
}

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

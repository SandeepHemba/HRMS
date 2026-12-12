package notification

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/SandeepHemba/HRMS/shared/events"
)

// CompanyNotifier turns hrms.company.* events into e-mails.
type CompanyNotifier struct {
	Admins    AdminDirectory
	Mailer    Mailer
	Log       *slog.Logger
	PublicURL string
	OpsEmail  string // optional fixed ops mailbox in addition to platform admins
}

func (n *CompanyNotifier) Handle(ctx context.Context, m Message) error {
	var ev events.CompanyEvent
	if err := json.Unmarshal(m.Data, &ev); err != nil {
		return &PermanentError{Err: fmt.Errorf("decode %s: %w", m.Subject, err)}
	}
	switch m.Subject {
	case events.SubjectCompanySubmitted:
		return n.submitted(ctx, ev)
	case events.SubjectCompanyApproved:
		return n.Mailer.Send(ctx, recipients(ev.AdminEmail, ev.ContactEmail),
			"Your HRMS company account is approved",
			fmt.Sprintf("Hello %s,\n\n%s has been approved. You can now sign in with company code %s and your e-mail or mobile number.\n\nSign in: %s/login\n\n-- HRMS",
				ev.AdminName, ev.LegalName, ev.CompanyCode, n.PublicURL))
	case events.SubjectCompanyRejected:
		return n.Mailer.Send(ctx, recipients(ev.AdminEmail, ev.ContactEmail),
			"Your HRMS company registration was not approved",
			fmt.Sprintf("Hello %s,\n\nThe registration of %s (GSTIN %s) was not approved.\n\nReason: %s\n\nYou may register again with corrected details.\n\n-- HRMS",
				ev.AdminName, ev.LegalName, ev.GSTIN, ev.Reason))
	default:
		return &PermanentError{Err: fmt.Errorf("unexpected subject %s", m.Subject)}
	}
}

func (n *CompanyNotifier) submitted(ctx context.Context, ev events.CompanyEvent) error {
	if err := n.Mailer.Send(ctx, recipients(ev.AdminEmail),
		"We received your HRMS company registration",
		fmt.Sprintf("Hello %s,\n\nThank you for registering %s (company code %s). The platform team will review it and you will receive another e-mail once it is approved.\n\n-- HRMS",
			ev.AdminName, ev.LegalName, ev.CompanyCode)); err != nil {
		return err
	}
	ops, err := n.Admins.PlatformAdminEmails(ctx)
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

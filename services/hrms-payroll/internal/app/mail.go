package app

import (
	"context"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
	"github.com/SandeepHemba/HRMS/shared/config"
	"github.com/SandeepHemba/HRMS/shared/platform/mail"
)

// payslipMailer gives the payroll service the SMTP client.
type payslipMailer struct{ cfg config.SMTP }

func (m payslipMailer) Send(ctx context.Context, p payroll.PayslipMail) error {
	return mail.Send(ctx, m.cfg, mail.Message{To: p.To, Subject: p.Subject, Body: p.Body,
		Attachments: []mail.Attachment{{Filename: p.Filename, ContentType: "application/pdf", Data: p.PDF}}})
}

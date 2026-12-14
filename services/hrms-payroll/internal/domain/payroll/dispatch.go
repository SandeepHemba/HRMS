package payroll

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/timeutil"
)

// Payslip e-mail dispatch. HR sends the payslips of a PAID run; the request claims them and they are mailed
// in the background, one by one, each recording SENT or FAILED. A SENT payslip is never sent again. If the
// process dies mid-way the claims lapse and the rest can be sent again.

const (
	DispatchNotSent = "NOT_SENT"
	DispatchSent    = "SENT"
	DispatchFailed  = "FAILED"

	maxPayslipBytes = 5 << 20
)

// PayslipMail is one payslip on its way to its employee.
type PayslipMail struct {
	To, Subject, Body, Filename string
	PDF                         []byte
}

// Mailer delivers a payslip; a nil error means the mail server accepted it.
type Mailer interface {
	Send(ctx context.Context, m PayslipMail) error
}

// DispatchItem is the e-mail state of one payslip of a run.
type DispatchItem struct {
	ItemID       uuid.UUID  `json:"item_id"`
	EmployeeID   uuid.UUID  `json:"employee_id"`
	EmpCode      string     `json:"emp_code"`
	Name         string     `json:"employee_name"`
	Email        string     `json:"email"`
	PayoutStatus string     `json:"payout_status"`
	Status       string     `json:"status"`
	Sending      bool       `json:"sending"`
	SentAt       *time.Time `json:"sent_at"`
	Error        string     `json:"error"`
	Attempts     int        `json:"attempts"`
	Key          string     `json:"-"` // stored payslip PDF
}

// DispatchView is the progress of a run's payslip e-mails.
type DispatchView struct {
	Configured bool           `json:"configured"` // an SMTP server is set up
	Recipients int            `json:"recipients"` // what "send" would mail now
	Sent       int            `json:"sent"`
	Failed     int            `json:"failed"`
	Sending    int            `json:"sending"`
	OnHold     int            `json:"on_hold"`  // held salaries are not mailed
	NoEmail    int            `json:"no_email"` // payable, but no address on file
	Items      []DispatchItem `json:"items"`
}

// DispatchInput narrows a send to the payslips that failed before.
type DispatchInput struct {
	OnlyFailed bool `json:"only_failed"`
}

// DispatchTx is the persistence of payslip e-mail dispatch.
type DispatchTx interface {
	DispatchItems(ctx context.Context, run uuid.UUID) ([]DispatchItem, error)
	// ClaimDispatch reserves the unsent payslips of these employees for the batch and returns the ones it got.
	ClaimDispatch(ctx context.Context, run, batch uuid.UUID, emps []uuid.UUID) ([]uuid.UUID, error)
	// HoldClaim renews the batch's claim just before sending; false means another batch took the payslip over.
	HoldClaim(ctx context.Context, run, batch, emp uuid.UUID) (bool, error)
	FinishDispatch(ctx context.Context, run, batch, emp uuid.UUID, status, to, errText string) error
}

// mailable tells whether a payslip's salary has been released to the employee.
func (i DispatchItem) mailable() bool {
	return i.PayoutStatus != PayoutOnHold && i.Email != "" && i.Key != ""
}

func dispatchView(configured bool, items []DispatchItem) DispatchView {
	v := DispatchView{Configured: configured, Items: items}
	for _, i := range items {
		switch {
		case i.Status == DispatchSent:
			v.Sent++
		case i.PayoutStatus == PayoutOnHold:
			v.OnHold++
		case i.Email == "":
			v.NoEmail++
		default:
			if i.Status == DispatchFailed {
				v.Failed++
			}
			if i.Sending {
				v.Sending++
			} else if i.mailable() {
				v.Recipients++
			}
		}
	}
	return v
}

func paidRun(ctx context.Context, tx Tx, runID uuid.UUID) (RunView, error) {
	run, err := tx.Run(ctx, runID)
	if err != nil {
		return run, err // no row becomes "payroll run not found"
	}
	if run.Status != "PAID" {
		return run, domerr.Conflict("payslips are e-mailed once the run is paid")
	}
	return run, nil
}

// DispatchStatus shows where the payslip e-mails of a paid run stand.
func (s *Service) DispatchStatus(ctx context.Context, a domain.Actor, runID uuid.UUID) (out DispatchView, err error) {
	err = s.do(ctx, a, "payroll run", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		if _, err := paidRun(ctx, tx, runID); err != nil {
			return err
		}
		items, err := tx.DispatchItems(ctx, runID)
		if err != nil {
			return err
		}
		out = dispatchView(s.Mail != nil, items)
		return nil
	})
	return
}

// DispatchPayslips mails the payslips of a paid run that have not been sent yet (or only the failed ones),
// leaving out held salaries. It returns as soon as they are queued.
func (s *Service) DispatchPayslips(ctx context.Context, a domain.Actor, runID uuid.UUID, in DispatchInput) (out DispatchView, err error) {
	if s.Mail == nil {
		return out, domerr.Conflict("e-mail is not set up on this server (SMTP_HOST)")
	}
	if _, ok := s.Store.(objectReader); !ok {
		return out, domerr.Conflict("file storage is not configured")
	}
	batch := uuid.New()
	var queued []DispatchItem
	var run RunView
	var company string
	err = s.do(ctx, a, "payroll run", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		if run, err = paidRun(ctx, tx, runID); err != nil {
			return err
		}
		co, err := tx.Company(ctx)
		if err != nil {
			return err
		}
		company = co.Name
		items, err := tx.DispatchItems(ctx, runID)
		if err != nil {
			return err
		}
		var emps []uuid.UUID
		for _, i := range items {
			if i.mailable() && i.Status != DispatchSent && !i.Sending && (!in.OnlyFailed || i.Status == DispatchFailed) {
				emps = append(emps, i.EmployeeID)
			}
		}
		if len(emps) == 0 {
			return domerr.Conflict("there is no payslip to send")
		}
		claimed, err := tx.ClaimDispatch(ctx, runID, batch, emps)
		if err != nil {
			return err
		}
		if len(claimed) == 0 {
			return domerr.Conflict("these payslips are already being sent")
		}
		got := map[uuid.UUID]bool{}
		for _, id := range claimed {
			got[id] = true
		}
		for _, i := range items {
			if got[i.EmployeeID] {
				queued = append(queued, i)
			}
		}
		if err := audit(ctx, tx, cid, "PAYSLIPS_DISPATCHED", "payroll_runs", runID.String(), nil, map[string]any{"queued": len(queued), "only_failed": in.OnlyFailed}, ""); err != nil {
			return err
		}
		items, err = tx.DispatchItems(ctx, runID)
		if err != nil {
			return err
		}
		out = dispatchView(true, items)
		return nil
	})
	if err != nil {
		return
	}
	// the request ends before the last mail does
	go s.deliver(context.WithoutCancel(ctx), a, run, company, batch, queued)
	return
}

func (s *Service) deliver(ctx context.Context, a domain.Actor, run RunView, company string, batch uuid.UUID, items []DispatchItem) {
	defer func() {
		if r := recover(); r != nil {
			slog.ErrorContext(ctx, "payslip dispatch stopped", "run", run.ID, "panic", r)
		}
	}()
	for _, i := range items {
		var mine bool
		var paidOn string
		err := s.do(ctx, a, "payslip", func(ctx context.Context, tx Tx, _ uuid.UUID) (err error) {
			if mine, err = tx.HoldClaim(ctx, run.ID, batch, i.EmployeeID); err != nil || !mine {
				return err
			}
			pays, err := tx.PayslipPayments(ctx, i.ItemID)
			for _, p := range pays {
				if p.Kind == "REGULAR_RUN" && p.PaidOn > paidOn {
					paidOn = p.PaidOn
				}
			}
			return err
		})
		if err != nil {
			slog.ErrorContext(ctx, "payslip dispatch", "run", run.ID, "employee", i.EmployeeID, "error", err)
			continue
		}
		if !mine {
			continue
		}
		status, errText := DispatchSent, ""
		if err := s.sendPayslip(ctx, run, company, i, paidOn); err != nil {
			status, errText = DispatchFailed, clip(err.Error(), 300)
		}
		if err := s.do(ctx, a, "payslip", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
			return tx.FinishDispatch(ctx, run.ID, batch, i.EmployeeID, status, i.Email, errText)
		}); err != nil {
			slog.ErrorContext(ctx, "payslip dispatch result not recorded", "run", run.ID, "employee", i.EmployeeID, "status", status, "error", err)
		}
	}
}

func (s *Service) sendPayslip(ctx context.Context, run RunView, company string, i DispatchItem, paidOn string) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	store, ok := s.Store.(objectReader)
	if !ok {
		return fmt.Errorf("file storage is not configured")
	}
	rc, err := store.Get(ctx, i.Key)
	if err != nil {
		return fmt.Errorf("the payslip file could not be read: %w", err)
	}
	defer rc.Close()
	pdf, err := io.ReadAll(io.LimitReader(rc, maxPayslipBytes))
	if err != nil {
		return fmt.Errorf("the payslip file could not be read: %w", err)
	}
	return s.Mail.Send(ctx, payslipMail(s.PublicURL, company, run.PayMonth, run.PayYear, i, paidOn, pdf))
}

func payslipMail(publicURL, company string, month, year int, i DispatchItem, paidOn string, pdf []byte) PayslipMail {
	period := fmt.Sprintf("%s %d", time.Month(month), year)
	name := fmt.Sprintf("payslip-%s-%d-%02d.pdf", i.EmpCode, year, month)
	paid := ""
	if paidOn != "" {
		paid = "Salary paid on: " + timeutil.DisplayISODate(paidOn) + "\n"
	}
	body := fmt.Sprintf("Dear %s,\n\nYour payslip for %s is attached to this e-mail (%s).\n%s\nSee all your payslips under My Payslips:\n%s/employee/payslips\n\nRegards,\n%s\n",
		i.Name, period, name, paid, publicURL, company)
	return PayslipMail{To: i.Email, Subject: "Payslip for " + period + " - " + company, Body: body, Filename: name, PDF: pdf}
}

// clip shortens a message without cutting a character in half.
func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return strings.ToValidUTF8(s, "")
}

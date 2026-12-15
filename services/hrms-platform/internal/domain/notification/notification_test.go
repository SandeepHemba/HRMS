package notification

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/events"
)

type sent struct {
	to            []string
	subject, body string
}
type mailerSpy struct{ out []sent }

func (m *mailerSpy) Send(_ context.Context, to []string, subject, body string) error {
	m.out = append(m.out, sent{to, subject, body})
	return nil
}

type admins []string

func (a admins) PlatformAdminEmails(context.Context) ([]string, error) { return a, nil }

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func msg(t *testing.T, subject string, v any) Message {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return Message{Subject: subject, Data: b}
}

func isPermanent(err error) bool { var p *PermanentError; return errors.As(err, &p) }

func TestCompanySubmittedMailsApplicantAndPlatformAdmins(t *testing.T) {
	m := &mailerSpy{}
	n := &CompanyNotifier{Admins: admins{"ops@hrms.io"}, Mailer: m, Log: quiet, PublicURL: "https://hrms.test", OpsEmail: "Boss@HRMS.io"}
	ev := events.CompanyEvent{CompanyCode: "ACME001", LegalName: "Acme Pvt Ltd", AdminName: "Priya", AdminEmail: "Priya@Acme.co"}
	if err := n.Handle(context.Background(), msg(t, events.SubjectCompanySubmitted, ev)); err != nil {
		t.Fatal(err)
	}
	if len(m.out) != 2 || m.out[0].to[0] != "priya@acme.co" || !strings.Contains(m.out[1].subject, "awaiting approval") {
		t.Fatalf("unexpected mails: %+v", m.out)
	}
	if got := m.out[1].to; len(got) != 2 || got[0] != "ops@hrms.io" || got[1] != "Boss@HRMS.io" {
		t.Fatalf("ops recipients: %v", got)
	}
}

func TestCompanyApprovedAndRejectedRecipientsAreDeduplicated(t *testing.T) {
	m := &mailerSpy{}
	n := &CompanyNotifier{Mailer: m, Log: quiet, PublicURL: "https://hrms.test"}
	ev := events.CompanyEvent{CompanyCode: "ACME001", AdminEmail: "A@x.co", ContactEmail: " a@X.co ", Reason: "GSTIN mismatch"}
	_ = n.Handle(context.Background(), msg(t, events.SubjectCompanyApproved, ev))
	_ = n.Handle(context.Background(), msg(t, events.SubjectCompanyRejected, ev))
	if len(m.out) != 2 || len(m.out[0].to) != 1 || m.out[0].to[0] != "a@x.co" || !strings.Contains(m.out[1].body, "GSTIN mismatch") {
		t.Fatalf("%+v", m.out)
	}
}

func TestBadPayloadAndUnknownSubjectAreNeverRedelivered(t *testing.T) {
	m := &mailerSpy{}
	hs := map[string]Handler{
		"company": &CompanyNotifier{Mailer: m, Log: quiet}, "attendance": &AttendanceNotifier{Mailer: m, Log: quiet},
		"leave": &LeaveNotifier{Mailer: m, Log: quiet}, "payroll": &PayrollNotifier{Mailer: m, Log: quiet}, "auth": &AuthNotifier{Mailer: m, Log: quiet},
	}
	for name, h := range hs {
		if err := h.Handle(context.Background(), Message{Subject: "hrms.x.y", Data: []byte("not json")}); !isPermanent(err) {
			t.Errorf("%s: undecodable payload must be permanent, got %v", name, err)
		}
		if err := h.Handle(context.Background(), msg(t, "hrms.unknown.subject", map[string]any{})); !isPermanent(err) {
			t.Errorf("%s: unknown subject must be permanent, got %v", name, err)
		}
	}
	if len(m.out) != 0 {
		t.Fatalf("nothing may be sent: %+v", m.out)
	}
}

func TestAttendanceLeavePayrollAndAuthMails(t *testing.T) {
	m := &mailerSpy{}
	ctx := context.Background()
	att := &AttendanceNotifier{Mailer: m, Log: quiet, PublicURL: "https://h"}
	if err := att.Handle(ctx, msg(t, events.SubjectAttAutoAbsent, events.AttendanceEvent{EmployeeName: "Tara", EmpCode: "OPR1", BusinessDate: "2026-03-11", CheckInAt: "a", DeadlineAt: "b", To: []string{"t@x.co"}})); err != nil {
		t.Fatal(err)
	}
	if err := att.Handle(ctx, msg(t, events.SubjectAttLate, events.AttendanceEvent{})); err != nil || len(m.out) != 1 {
		t.Fatalf("an event without recipients is acknowledged silently: %v %d", err, len(m.out))
	}
	lv := &LeaveNotifier{Mailer: m, Log: quiet, PublicURL: "https://h"}
	if err := lv.Handle(ctx, msg(t, events.SubjectLeaveDecided, events.LeaveEvent{EmployeeName: "Tara", EmpCode: "OPR1", LeaveType: "Casual", FromDate: "2026-03-10", ToDate: "2026-03-12", Days: 3, Decision: "APPROVED", Remarks: "enjoy", To: []string{"t@x.co"}})); err != nil {
		t.Fatal(err)
	}
	pay := &PayrollNotifier{Mailer: m, Log: quiet, PublicURL: "https://h"}
	if err := pay.Handle(ctx, msg(t, events.SubjectPayslipReady, events.PayslipEvent{EmployeeName: "Tara", CompanyName: "Acme", Year: 2026, Month: 3, NetPaise: 4567890, To: []string{"t@x.co"}})); err != nil {
		t.Fatal(err)
	}
	au := &AuthNotifier{Mailer: m, Log: quiet}
	if err := au.Handle(ctx, msg(t, events.SubjectPasswordReset, events.PasswordResetEvent{To: "T@x.co", Name: "Tara", OTP: "123456", TTLMinutes: 10})); err != nil {
		t.Fatal(err)
	}
	want := []string{"Marked absent automatically", "Leave approved: Casual (10-03-2026 to 12-03-2026)", "Your payslip for March 2026", "Your HRMS password reset code"}
	if len(m.out) != len(want) {
		t.Fatalf("%d mails: %+v", len(m.out), m.out)
	}
	for i, w := range want {
		if !strings.Contains(m.out[i].subject, w) {
			t.Errorf("mail %d subject %q, want %q", i, m.out[i].subject, w)
		}
	}
	if !strings.Contains(m.out[2].body, "₹45678.90") || !strings.Contains(m.out[3].body, "123456") || m.out[3].to[0] != "t@x.co" {
		t.Fatalf("bodies: %q / %q", m.out[2].body, m.out[3].body)
	}
}

type settleSpy struct {
	status, msg string
	calls       int
}

func (s *settleSpy) Settle(_ context.Context, _, _ uuid.UUID, status, msg string) error {
	s.status, s.msg = status, msg
	s.calls++
	return nil
}

type failingMailer struct{}

func (failingMailer) Send(context.Context, []string, string, string) error {
	return errors.New("smtp: connection refused")
}

func TestAttendanceNoticeSettlesTheDeliveryLog(t *testing.T) {
	ctx := context.Background()
	m, log := &mailerSpy{}, &settleSpy{}
	n := &AttendanceNotifier{Mailer: m, Log: quiet, Deliveries: log}
	ev := events.AttendanceNotice{CompanyID: uuid.New(), LogID: uuid.New(), To: []string{"a@x.co"}, Subject: "Reminder", Body: "hello"}
	if err := n.Handle(ctx, msg(t, events.SubjectAttNotice, ev)); err != nil || len(m.out) != 1 || log.status != "SENT" || log.msg != "" {
		t.Fatalf("sent: %v %+v %+v", err, m.out, log)
	}
	n.Mailer = failingMailer{}
	if err := n.Handle(ctx, msg(t, events.SubjectAttNotice, ev)); err == nil || log.status != "FAILED" || !strings.Contains(log.msg, "connection refused") {
		t.Fatalf("a failed send is recorded and retried: %v %+v", err, log)
	}
	if err := n.Handle(ctx, Message{Subject: events.SubjectAttNotice, Data: []byte("{")}); !isPermanent(err) {
		t.Fatalf("undecodable is permanent: %v", err)
	}
}

//go:build integration

package e2e

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SandeepHemba/HRMS/shared/config"
)

// smtpCapture is a minimal SMTP server that keeps what it accepts and refuses the addresses it is told to.
type smtpCapture struct {
	mu     sync.Mutex
	refuse map[string]bool
	got    map[string][][]byte // recipient -> raw messages
}

func startSMTP(t *testing.T) (*smtpCapture, string, int) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	s := &smtpCapture{refuse: map[string]bool{}, got: map[string][][]byte{}}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(textproto.NewConn(c))
		}
	}()
	addr := l.Addr().(*net.TCPAddr)
	return s, "127.0.0.1", addr.Port
}

func (s *smtpCapture) serve(c *textproto.Conn) {
	defer c.Close()
	say := func(line string) { _ = c.PrintfLine("%s", line) }
	say("220 capture")
	to := ""
	for {
		line, err := c.ReadLine()
		if err != nil {
			return
		}
		switch verb := strings.ToUpper(line); {
		case strings.HasPrefix(verb, "RCPT TO:"):
			to = strings.Trim(line[len("RCPT TO:"):], "<> ")
			s.mu.Lock()
			no := s.refuse[to]
			s.mu.Unlock()
			if no {
				say("550 mailbox unavailable")
				continue
			}
			say("250 ok")
		case verb == "DATA":
			say("354 go on")
			raw, err := c.ReadDotBytes()
			if err != nil {
				return
			}
			s.mu.Lock()
			s.got[to] = append(s.got[to], raw)
			s.mu.Unlock()
			say("250 ok")
		case verb == "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func (s *smtpCapture) mails(to string) [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]byte(nil), s.got[to]...)
}

func (s *smtpCapture) block(to string, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refuse[to] = on
}

// parts returns the text body and the attachment of a captured message.
func parts(t *testing.T, raw []byte) (body, filename string, file []byte) {
	t.Helper()
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	r := multipart.NewReader(m.Body, params["boundary"])
	text, err := r.NextPart() // quoted-printable is decoded by the reader
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(text)
	att, err := r.NextPart()
	if err != nil {
		t.Fatal("no attachment: ", err)
	}
	file, err = io.ReadAll(base64.NewDecoder(base64.StdEncoding, att))
	if err != nil {
		t.Fatal(err)
	}
	return string(b), att.FileName(), file
}

func TestPayslipsAreMailedOnceAndFailuresRetried(t *testing.T) {
	server, host, port := startSMTP(t)
	s := newHardSetup(t, func(c *config.Config) {
		c.SMTP = config.SMTP{Host: host, Port: port, From: "HR <hr@acme.co>"}
		c.PublicURL = "https://hrms.acme.test"
	})
	p := s.p
	const pb = "/api/v1/admin/payroll"

	// a second and third employee with a salary, one more without an e-mail address
	staff := items(t, p.must("GET", "/api/v1/employees?page_size=50", p.admin, nil, 200), "items")
	ids := map[string]string{}
	for _, e := range staff {
		ids[str(e, "first_name")] = str(e, "id")
	}
	ref := p.must("GET", "/api/v1/employees/"+s.empID, p.admin, nil, 200)
	quiet := p.hire("Nila", "", "EMPLOYEE", ids["Sita"], str(ref, "shift_id"), str(ref, "designation_id"), "")
	for _, id := range []string{ids["Sita"], ids["Omar"], str(quiet, "id")} {
		p.must("POST", pb+"/employees/"+id+"/structure", p.admin, map[string]any{"effective_from": "2026-01-05", "components": []any{
			map[string]any{"head_code": "BASIC", "amount_paise": 2000000}, map[string]any{"head_code": "HRA"}}}, 201)
	}
	s.present(2026, 10)

	rid := str(p.must("POST", pb+"/runs", p.admin, map[string]any{"month": 10, "year": 2026}, 201)["run"].(map[string]any), "id")
	run := pb + "/runs/" + rid
	for _, it := range items(t, p.must("GET", run, p.admin, nil, 200), "items") {
		if str(it, "employee_id") == ids["Omar"] {
			p.must("POST", run+"/items/"+str(it, "id")+"/hold", p.admin, map[string]any{"reason": "clearance pending"}, 200)
		}
	}
	p.must("POST", run+"/process", p.admin, nil, 200)
	p.must("POST", run+"/lock", p.admin, nil, 200)
	p.must("POST", run+"/dispatch-payslips", p.admin, nil, 409) // not paid yet
	p.must("GET", run+"/dispatch", p.admin, nil, 409)
	p.must("POST", run+"/mark-paid", p.admin, nil, 200)

	view := func() map[string]any { return p.must("GET", run+"/dispatch", p.admin, nil, 200) }
	v := view()
	if v["configured"] != true || num(v, "recipients") != 2 || num(v, "on_hold") != 1 || num(v, "no_email") != 1 || num(v, "sent") != 0 {
		t.Fatalf("before sending: %v", v)
	}
	p.must("POST", run+"/dispatch-payslips", s.empTok, nil, 403)

	state := func(v map[string]any, emp string) map[string]any {
		for _, i := range items(t, v, "items") {
			if str(i, "employee_id") == emp {
				return i
			}
		}
		t.Fatalf("no dispatch row for %s: %v", emp, v)
		return nil
	}
	settle := func() map[string]any {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(100 * time.Millisecond) {
			v := view()
			if num(v, "sending") == 0 {
				return v
			}
			if time.Now().After(deadline) {
				t.Fatalf("still sending: %v", v)
			}
		}
	}

	server.block("sita@acme.co", true)
	p.must("POST", run+"/dispatch-payslips", p.admin, nil, 202)
	v = settle()
	ravi, sita := state(v, s.empID), state(v, ids["Sita"])
	if ravi["status"] != "SENT" || ravi["sent_at"] == nil || sita["status"] != "FAILED" || !strings.Contains(str(sita, "error"), "550") || num(v, "failed") != 1 {
		t.Fatalf("after the first send: %v / %v", ravi, sita)
	}
	if state(v, ids["Omar"])["status"] != "NOT_SENT" || len(server.mails("omar@acme.co")) != 0 {
		t.Fatal("a held salary must not be mailed")
	}

	got := server.mails("ravi@acme.co")
	if len(got) != 1 {
		t.Fatalf("mails to Ravi: %d", len(got))
	}
	body, name, pdf := parts(t, got[0])
	paidOn := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC).Format("02-01-2006") // the clock of this test
	for _, want := range []string{"Your payslip for October 2026", "Salary paid on: " + paidOn, "https://hrms.acme.test/employee/payslips"} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %q: %s", want, body)
		}
	}
	if !strings.HasPrefix(name, "payslip-") || !strings.HasSuffix(name, "-2026-10.pdf") || !bytes.HasPrefix(pdf, []byte("%PDF")) {
		t.Fatalf("attachment %q (%d bytes)", name, len(pdf))
	}
	if text := pdfText(pdf); !strings.Contains(text, "05-01-2026") || strings.Contains(text, "2026-01-05") {
		t.Errorf("dates in the payslip must read DD-MM-YYYY")
	}

	// retry only the failed one; nobody already served is mailed again
	server.block("sita@acme.co", false)
	p.must("POST", run+"/dispatch-payslips", p.admin, map[string]any{"only_failed": true}, 202)
	v = settle()
	sita = state(v, ids["Sita"])
	if sita["status"] != "SENT" || str(sita, "error") != "" || strconv.Itoa(int(num(sita, "attempts"))) != "2" {
		t.Fatalf("retry: %v", sita)
	}
	p.must("POST", run+"/dispatch-payslips", p.admin, nil, 409)
	if len(server.mails("ravi@acme.co")) != 1 || len(server.mails("sita@acme.co")) != 1 {
		t.Fatalf("each employee gets one mail: %d %d", len(server.mails("ravi@acme.co")), len(server.mails("sita@acme.co")))
	}
	if p.auditCount("PAYSLIPS_DISPATCHED") != 2 {
		t.Fatal("both sends must be audited")
	}
}

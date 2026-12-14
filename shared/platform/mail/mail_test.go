package mail

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/SandeepHemba/HRMS/shared/config"
)

func TestBuildCarriesTextAndAttachment(t *testing.T) {
	pdf := bytes.Repeat([]byte("%PDF-1.4 payslip "), 40)
	from, to := &mail.Address{Address: "hr@x.co"}, &mail.Address{Address: "a@x.co"}
	raw, err := build(from, to, Message{Subject: "Payslip — May\r\nBcc: evil@x.co", Body: "Paid on 05-06-2026", Attachments: []Attachment{{Filename: "payslip.pdf", ContentType: "application/pdf", Data: pdf}}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if m.Header.Get("Bcc") != "" {
		t.Fatal("header injection")
	}
	if subject, _ := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject")); !strings.HasPrefix(subject, "Payslip — May") {
		t.Fatalf("subject %q", subject)
	}
	_, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	r := multipart.NewReader(m.Body, params["boundary"])
	text, err := r.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(text); string(b) != "Paid on 05-06-2026" {
		t.Fatalf("body %q", b)
	}
	file, err := r.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, file))
	if err != nil || file.FileName() != "payslip.pdf" || !bytes.Equal(got, pdf) {
		t.Fatalf("attachment %q %v", file.FileName(), err)
	}
}

func TestSendRefusesWithoutAServerOrAddress(t *testing.T) {
	if err := Send(context.Background(), config.SMTP{}, Message{To: "a@x.co"}); err == nil {
		t.Fatal("no host must not look sent")
	}
	if err := Send(context.Background(), config.SMTP{Host: "h", From: "hr@x.co"}, Message{To: "not an address"}); err == nil {
		t.Fatal("a bad address must fail")
	}
}

package logger

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestRedaction(t *testing.T) {
	var buf bytes.Buffer
	l := New(&buf, "debug")
	l.Info("login",
		"password", "hunter2hunter2", "refresh_token", "abc", "PAN", "ABCDE1234F",
		"account_no", "123456789012", "company_id", "c-1", "note", "pan is ABCDE1234F and Bearer eyJhbGciOi.x.y",
		"aadhaar_note", "x")
	out := buf.String()
	for _, secret := range []string{"hunter2hunter2", "abc\"", "ABCDE1234F", "123456789012", "eyJhbGciOi"} {
		if strings.Contains(out, secret) {
			t.Errorf("log leaked %q: %s", secret, out)
		}
	}
	if !strings.Contains(out, `"company_id":"c-1"`) {
		t.Errorf("safe key company_id was redacted: %s", out)
	}
	_ = slog.LevelInfo
}

// Package logger builds the structured JSON logger (log/slog) with automatic
// redaction of secrets and government identifiers.
package logger

import (
	"io"
	"log/slog"
	"regexp"
	"strings"
)

const redacted = "[REDACTED]"

// Attribute keys (case-insensitive substring match) whose values are never logged.
var sensitiveKeys = []string{
	"password", "passwd", "secret", "token", "authorization", "cookie", "api_key", "apikey",
	"pan", "aadhaar", "aadhar", "account_no", "account_number", "accountno", "ifsc_account",
	"totp", "otp", "card", "cvv", "private_key", "refresh", "jwt", "dl_no", "passport",
}

// Keys that contain a sensitive substring but are safe (e.g. "company", "expand").
var safeKeys = map[string]bool{
	"company": true, "company_id": true, "expand": true, "span": true, "company_code": true,
	"token_type": true, "totp_enabled": true, "totp_required": true, "otp_sent": true,
}

var (
	panValue     = regexp.MustCompile(`\b[A-Z]{5}[0-9]{4}[A-Z]\b`)
	aadhaarValue = regexp.MustCompile(`\b[2-9][0-9]{3}\s?[0-9]{4}\s?[0-9]{4}\b`)
	bearerValue  = regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._\-]+`)
)

func isSensitiveKey(k string) bool {
	lk := strings.ToLower(k)
	if safeKeys[lk] {
		return false
	}
	for _, s := range sensitiveKeys {
		if strings.Contains(lk, s) {
			return true
		}
	}
	return false
}

func scrub(s string) string {
	s = bearerValue.ReplaceAllString(s, "Bearer "+redacted)
	s = panValue.ReplaceAllString(s, redacted)
	return aadhaarValue.ReplaceAllString(s, redacted)
}

func replaceAttr(_ []string, a slog.Attr) slog.Attr {
	if a.Key == slog.TimeKey || a.Key == slog.LevelKey || a.Key == slog.MessageKey {
		return a
	}
	if isSensitiveKey(a.Key) {
		return slog.String(a.Key, redacted)
	}
	if a.Value.Kind() == slog.KindString {
		return slog.String(a.Key, scrub(a.Value.String()))
	}
	return a
}

// New returns a JSON logger writing to w.
func New(w io.Writer, level string) *slog.Logger {
	var lv slog.Level
	if err := lv.UnmarshalText([]byte(level)); err != nil {
		lv = slog.LevelInfo
	}
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: lv, ReplaceAttr: replaceAttr}))
}

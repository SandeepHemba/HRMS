package auth

import (
	"net/mail"
	"regexp"
	"strings"
	"unicode"
)

var mobileDigits = regexp.MustCompile(`^[6-9][0-9]{9}$`)

// NormalizeMobile converts common Indian mobile notations (9876543210, 09876543210,
// 91 98765 43210, +91-98765-43210) to +919876543210.
func NormalizeMobile(s string) (string, bool) {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		} else if r != ' ' && r != '-' && r != '+' && r != '(' && r != ')' {
			return "", false
		}
	}
	d := b.String()
	switch {
	case len(d) == 12 && strings.HasPrefix(d, "91"):
		d = d[2:]
	case len(d) == 11 && strings.HasPrefix(d, "0"):
		d = d[1:]
	}
	if !mobileDigits.MatchString(d) {
		return "", false
	}
	return "+91" + d, true
}

// NormalizeEmail returns the lower-cased address, or false if malformed.
func NormalizeEmail(s string) (string, bool) {
	s = strings.TrimSpace(s)
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || len(s) > 254 {
		return "", false
	}
	return strings.ToLower(a.Address), true
}

// ValidatePassword enforces length 10..128 and at least three of four character classes.
func ValidatePassword(p string) string {
	if len([]rune(p)) < 10 {
		return "must be at least 10 characters"
	}
	if len(p) > 128 {
		return "must be at most 128 characters"
	}
	var lower, upper, digit, other bool
	for _, r := range p {
		switch {
		case unicode.IsLower(r):
			lower = true
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsDigit(r):
			digit = true
		default:
			other = true
		}
	}
	n := 0
	for _, b := range []bool{lower, upper, digit, other} {
		if b {
			n++
		}
	}
	if n < 3 {
		return "must mix at least three of: lower-case, upper-case, digits, symbols"
	}
	return ""
}

// identifier kinds accepted by login.
type identifier struct {
	email   *string
	mobile  *string
	empCode *string
	kind    string // "email" | "mobile" | "employee_code"
}

// parseIdentifier classifies a login identifier. A string that is a valid mobile
// number is looked up as mobile *and* employee code (digit-only employee IDs exist).
func parseIdentifier(raw string) (identifier, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 254 {
		return identifier{}, false
	}
	if strings.Contains(raw, "@") {
		e, ok := NormalizeEmail(raw)
		if !ok {
			return identifier{}, false
		}
		return identifier{email: &e, kind: "email"}, true
	}
	id := identifier{kind: "employee_code"}
	code := strings.ToUpper(raw)
	id.empCode = &code
	if m, ok := NormalizeMobile(raw); ok {
		id.mobile = &m
		id.kind = "mobile"
	}
	return id, true
}

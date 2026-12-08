// Package identity holds the input normalisation rules for e-mail, mobile and
// password that every service applies identically.
package identity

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

// ValidatePasswordFor applies ValidatePassword and additionally rejects passwords that contain
// (case-insensitively) the user's e-mail, e-mail local part, employee code or mobile number.
func ValidatePasswordFor(p string, email, empCode, mobile *string) string {
	if msg := ValidatePassword(p); msg != "" {
		return msg
	}
	lp := strings.ToLower(p)
	const personal = "must not contain your e-mail, employee code or mobile number"
	hit := func(v string) bool { return len(v) >= 3 && strings.Contains(lp, strings.ToLower(v)) }
	if email != nil {
		if hit(*email) {
			return personal
		}
		if at := strings.IndexByte(*email, '@'); at > 0 && hit((*email)[:at]) {
			return personal
		}
	}
	if empCode != nil && hit(*empCode) {
		return personal
	}
	if mobile != nil && *mobile != "" {
		digits := strings.TrimPrefix(strings.TrimPrefix(*mobile, "+"), "91")
		if hit(*mobile) || (len(digits) >= 10 && strings.Contains(lp, digits)) {
			return personal
		}
	}
	return ""
}

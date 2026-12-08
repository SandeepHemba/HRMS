package identity

import "testing"

func TestNormalizeMobile(t *testing.T) {
	for in, want := range map[string]string{
		"9876543210": "+919876543210", "09876543210": "+919876543210", "919876543210": "+919876543210",
		"+91 98765-43210": "+919876543210", "(+91) 9876543210": "+919876543210",
	} {
		if got, ok := NormalizeMobile(in); !ok || got != want {
			t.Errorf("NormalizeMobile(%q) = %q,%v want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "12345", "5876543210", "98765432101", "98765abcde", "+1 415 555 2671"} {
		if got, ok := NormalizeMobile(in); ok {
			t.Errorf("NormalizeMobile(%q) accepted as %q", in, got)
		}
	}
}

func TestNormalizeEmail(t *testing.T) {
	if got, ok := NormalizeEmail(" Admin@Example.COM "); !ok || got != "admin@example.com" {
		t.Fatalf("got %q %v", got, ok)
	}
	for _, in := range []string{"", "no-at", "a@b@c", "Name <a@b.co>", "a@"} {
		if _, ok := NormalizeEmail(in); ok {
			t.Errorf("accepted %q", in)
		}
	}
}

func TestValidatePassword(t *testing.T) {
	for _, bad := range []string{"short1A!", "alllowercaseletters", "ALLUPPERCASELETTERS", "1234567890123"} {
		if ValidatePassword(bad) == "" {
			t.Errorf("accepted weak password %q", bad)
		}
	}
	for _, ok := range []string{"Correct-Horse-9", "abcdEFGH1234", "lower upper 12"} {
		if m := ValidatePassword(ok); m != "" {
			t.Errorf("rejected %q: %s", ok, m)
		}
	}
}

func TestValidatePasswordForRejectsPersonalData(t *testing.T) {
	email, code, mobile := "ravi.kumar@acme.co", "SUP26-00042", "+919811111111"
	bad := []string{
		"xRAVI.KUMAR@acme.co1A", "Ravi.Kumar#2026x", "sup26-00042-Aa1x", "Aa1-9811111111-zz", "Aa1-+919811111111",
	}
	for _, p := range bad {
		if msg := ValidatePasswordFor(p, &email, &code, &mobile); msg == "" {
			t.Errorf("%q must be rejected", p)
		}
	}
	if msg := ValidatePasswordFor("Correct-Horse-9", &email, &code, &mobile); msg != "" {
		t.Errorf("unrelated password rejected: %s", msg)
	}
	if msg := ValidatePasswordFor("Correct-Horse-9", nil, nil, nil); msg != "" {
		t.Errorf("nil context rejected: %s", msg)
	}
}

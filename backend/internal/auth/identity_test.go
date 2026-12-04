package auth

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

func TestParseIdentifier(t *testing.T) {
	id, ok := parseIdentifier("User@Example.com")
	if !ok || id.kind != "email" || *id.email != "user@example.com" || id.mobile != nil {
		t.Fatalf("email: %+v", id)
	}
	id, ok = parseIdentifier("98765 43210")
	if !ok || id.kind != "mobile" || *id.mobile != "+919876543210" || id.empCode == nil {
		t.Fatalf("mobile (also tried as employee code): %+v", id)
	}
	id, ok = parseIdentifier("sup26-00042")
	if !ok || id.kind != "employee_code" || *id.empCode != "SUP26-00042" || id.mobile != nil {
		t.Fatalf("employee code: %+v", id)
	}
	if _, ok := parseIdentifier("   "); ok {
		t.Fatal("blank identifier accepted")
	}
}

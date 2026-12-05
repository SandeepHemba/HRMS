package auth

import "testing"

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

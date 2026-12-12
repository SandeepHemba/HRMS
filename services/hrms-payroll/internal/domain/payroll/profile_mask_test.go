package payroll

import "testing"

func TestMaskedKeepsOnlyTheTail(t *testing.T) {
	str := func(s string) *string { return &s }
	if got := masked(str("ABCDE1234F")); got == nil || *got != "XXXXXX234F" {
		t.Errorf("PAN: %v", got)
	}
	if got := masked(str("100200300400")); got == nil || *got != "XXXXXXXX0400" {
		t.Errorf("UAN: %v", got)
	}
	if masked(nil) != nil || masked(str("")) != nil || prefixed(nil) != nil {
		t.Error("nothing stored shows nothing")
	}
	if got := prefixed(str("6789")); got == nil || *got != "XXXX6789" {
		t.Errorf("account: %v", got)
	}
}

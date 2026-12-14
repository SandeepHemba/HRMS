package payroll

import "testing"

func TestLandlordPANIsNeededAboveOneLakhRent(t *testing.T) {
	for _, c := range []struct {
		name string
		rent int64
		pan  string
		ok   bool
	}{
		{"no rent", 0, "", true},
		{"below the threshold", 99_999_00, "", true},
		{"exactly one lakh", 100_000_00, "", true},
		{"one paisa above", 100_000_00 + 1, "", false},
		{"above with a PAN", 240_000_00, "ABCPE1234F", true},
		{"above with a malformed PAN", 240_000_00, "1234567890", false},
		{"below with a malformed PAN", 50_000_00, "ABC123", false},
	} {
		if err := checkLandlordPAN(DeclDoc{HRARentAnnual: c.rent, LandlordPAN: c.pan}); (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

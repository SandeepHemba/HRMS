package auth

import (
	"strings"

	"github.com/SandeepHemba/HRMS/shared/identity"
)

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
		e, ok := identity.NormalizeEmail(raw)
		if !ok {
			return identifier{}, false
		}
		return identifier{email: &e, kind: "email"}, true
	}
	id := identifier{kind: "employee_code"}
	code := strings.ToUpper(raw)
	id.empCode = &code
	if m, ok := identity.NormalizeMobile(raw); ok {
		id.mobile = &m
		id.kind = "mobile"
	}
	return id, true
}

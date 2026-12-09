package company

import "github.com/SandeepHemba/HRMS/shared/domerr"

// Typed business errors repositories and the service raise.
var (
	// ErrGSTINTaken is returned when a company with the GSTIN already exists or is onboarding.
	ErrGSTINTaken = domerr.Conflict("a company with this GSTIN is already registered or onboarding is in progress")
	// ErrContactInUse is returned when the administrator's e-mail or mobile is already registered.
	ErrContactInUse = domerr.Conflict("this e-mail or mobile number is already in use")
)

func errOnboardingExpired() error {
	return domerr.Unauthorized("onboarding session is invalid or has expired; start again")
}

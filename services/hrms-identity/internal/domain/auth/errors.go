package auth

import "github.com/SandeepHemba/HRMS/shared/domerr"

// genericAuthMsg is returned for every failed sign-in (unknown user, wrong password, inactive, locked)
// so the response never reveals whether an account exists or is locked.
const genericAuthMsg = "Invalid credentials or account temporarily locked. Try again later or contact your administrator."

// ErrInvalidCredentials is the single answer to every failed sign-in.
func ErrInvalidCredentials() error { return domerr.Unauthorized(genericAuthMsg) }

// ErrBadResetCode is the single answer to every failed password-reset code.
func ErrBadResetCode() error { return domerr.BadRequest("Invalid or expired reset code") }

func errTooMany(retryAfterSeconds string) error {
	return domerr.RateLimited("too many requests", map[string]string{"retry_after": retryAfterSeconds})
}

// internalUnlessTyped passes typed domain errors through and wraps anything else as internal.
func internalUnlessTyped(err error) error {
	if _, ok := domerr.As(err); ok {
		return err
	}
	return domerr.Internal(err)
}

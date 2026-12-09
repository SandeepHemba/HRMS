package attendance

import "github.com/SandeepHemba/HRMS/shared/domerr"

// ErrAlreadyCheckedIn is returned when an employee already has an open session.
func ErrAlreadyCheckedIn() error {
	return domerr.Conflict("you are already checked in; check out first")
}

// ErrRegularizationPending is returned when a request for the same date is still pending.
func ErrRegularizationPending() error {
	return domerr.Conflict("a regularization for this date is already pending")
}

func errNoProfile() error { return domerr.Forbidden("your account has no employee profile") }

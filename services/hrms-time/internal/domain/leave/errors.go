package leave

import "github.com/SandeepHemba/HRMS/shared/domerr"

// ErrSlotTaken is returned when a day/slot of the request already carries leave.
func ErrSlotTaken() error { return domerr.Conflict("you already have leave on some of these dates") }

func errNoProfile() error { return domerr.Forbidden("your account has no employee profile") }

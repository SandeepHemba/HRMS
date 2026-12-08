package org

import "github.com/SandeepHemba/HRMS/shared/domerr"

// ErrCompanyRequired is returned when a caller without a company tries to manage masters.
func ErrCompanyRequired() error { return domerr.Forbidden("a company context is required") }

// ErrParentCycle is returned when a department's parent chain would loop.
func ErrParentCycle() error {
	return domerr.Validation(map[string]string{"parent_id": "would create a cycle"})
}

// ErrUnknownParent is returned when a department's parent does not exist.
func ErrUnknownParent() error {
	return domerr.Validation(map[string]string{"parent_id": "unknown department"})
}

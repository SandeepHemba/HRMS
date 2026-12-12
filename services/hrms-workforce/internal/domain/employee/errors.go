package employee

import "github.com/SandeepHemba/HRMS/shared/domerr"

// Typed business errors raised by the employee rules.
func ErrCompanyRequired() error { return domerr.Forbidden("a company context is required") }
func ErrNoProfile() error       { return domerr.Forbidden("your account has no employee profile") }
func ErrExitedNotEditable() error {
	return domerr.Conflict("an exited employee cannot be edited")
}
func ErrJoiningDateLocked() error {
	return domerr.Validation(map[string]string{"doj": "the joining date cannot change once attendance, leave, salary or loan records exist"})
}
func ErrSupervisorHasReports() error {
	return domerr.Conflict("this supervisor still has direct reports; reassign them first")
}
func ErrSelfStatusChange() error {
	return domerr.Forbidden("you cannot change your own employment status")
}
func ErrExitedNotChangeable() error {
	return domerr.Conflict("an exited employee cannot be changed (re-hire is not supported)")
}
func ErrAlreadyInStatus(status string) error { return domerr.Conflict("employee is already " + status) }
func ErrHasActiveReports() error {
	return domerr.Conflict("this employee still has active direct reports; reassign them first")
}
func ErrEmployeeExited() error { return domerr.Conflict("employee has exited") }
func ErrIDTemplate(err error) error {
	return domerr.Validation(map[string]string{"employee_id_template": err.Error()})
}

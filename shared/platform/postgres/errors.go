package postgres

import (
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/httpx"
)

// constraintMessages gives the constraints a user can actually trip a message that names the
// field, so the API never answers with a database identifier for them.
var constraintMessages = map[string]string{
	"users_company_email_uq":            "Email address is already registered",
	"users_platform_email_uq":           "Email address is already registered",
	"users_company_mobile_uq":           "Mobile number is already registered",
	"users_company_code_uq":             "Employee code is already in use",
	"employees_company_id_emp_code_key": "Employee code is already in use",
	"companies_gstin_uq":                "A company with this GSTIN is already registered",
	"companies_gstin_format":            "Invalid GSTIN format",
	"companies_pan_matches_gstin":       "The PAN does not match the GSTIN",
	"companies_state_matches_gstin":     "The GST state code does not match the GSTIN",
	"inv_parties_gstin_uq":              "A supplier or party with this GSTIN is already registered",
	"inv_parties_gstin_check":           "Invalid GSTIN format",
	"inv_parties_check1":                "The state code does not match the GSTIN",
}

func conflictMessage(what, constraint string) string {
	if m, ok := constraintMessages[constraint]; ok {
		return m
	}
	return what + " conflicts with an existing record (" + constraint + ")"
}

func checkMessage(what, constraint string) string {
	if m, ok := constraintMessages[constraint]; ok {
		return m
	}
	return what + " violates a business rule (" + constraint + ")"
}

// MapError converts a data-layer error into the API error envelope. what names the
// entity for messages ("employee", "department"). Typed API errors pass through.
func MapError(err error, what string) error {
	if err == nil {
		return nil
	}
	var he *httpx.Error
	if errors.As(err, &he) {
		return err
	}
	if de, ok := domerr.As(err); ok {
		return httpx.FromDomain(de)
	}
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, domain.ErrNoRows) {
		return httpx.NotFound(what + " not found")
	}
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		switch pe.Code {
		case CodeUniqueViolation:
			return httpx.Conflict(conflictMessage(what, pe.ConstraintName))
		case CodeFKViolation:
			return httpx.Conflict("a referenced record does not exist or the " + what + " is still in use")
		case CodeCheckViolation:
			return httpx.BadRequest(checkMessage(what, pe.ConstraintName))
		}
	}
	return httpx.Internal(err)
}

// MapDomainError is MapError for layers that must not depend on HTTP types: it converts a
// data-layer error into a *domerr.Error with the same kind and message MapError would give
// the API caller. Domain errors (and already-typed API errors) pass through unchanged.
func MapDomainError(err error, what string) error {
	if err == nil {
		return nil
	}
	if _, ok := domerr.As(err); ok {
		return err
	}
	var he *httpx.Error
	if errors.As(err, &he) {
		return err
	}
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, domain.ErrNoRows) {
		return domerr.NotFound(what + " not found")
	}
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		switch pe.Code {
		case CodeUniqueViolation:
			return domerr.Conflict(conflictMessage(what, pe.ConstraintName))
		case CodeFKViolation:
			return domerr.Conflict("a referenced record does not exist or the " + what + " is still in use")
		case CodeCheckViolation:
			return domerr.BadRequest(checkMessage(what, pe.ConstraintName))
		}
	}
	return domerr.Internal(err)
}

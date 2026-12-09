package postgres

import (
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/httpx"
)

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
			return httpx.Conflict(what + " conflicts with an existing record (" + pe.ConstraintName + ")")
		case CodeFKViolation:
			return httpx.Conflict("a referenced record does not exist or the " + what + " is still in use")
		case CodeCheckViolation:
			return httpx.BadRequest(what + " violates a business rule (" + pe.ConstraintName + ")")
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
			return domerr.Conflict(what + " conflicts with an existing record (" + pe.ConstraintName + ")")
		case CodeFKViolation:
			return domerr.Conflict("a referenced record does not exist or the " + what + " is still in use")
		case CodeCheckViolation:
			return domerr.BadRequest(what + " violates a business rule (" + pe.ConstraintName + ")")
		}
	}
	return domerr.Internal(err)
}

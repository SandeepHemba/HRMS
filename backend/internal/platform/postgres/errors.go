package postgres

import (
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/SandeepHemba/HRMS/backend/internal/httpx"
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
	if errors.Is(err, pgx.ErrNoRows) {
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

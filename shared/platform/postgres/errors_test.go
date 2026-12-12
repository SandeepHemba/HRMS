package postgres

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/httpx"
)

// MapDomainError must give the same message as MapError for every storage failure.
func TestMapDomainErrorMatchesMapError(t *testing.T) {
	cases := []error{
		pgx.ErrNoRows,
		domain.ErrNoRows,
		&pgconn.PgError{Code: CodeUniqueViolation, ConstraintName: "uq_x"},
		&pgconn.PgError{Code: CodeFKViolation},
		&pgconn.PgError{Code: CodeCheckViolation, ConstraintName: "ck_y"},
		errors.New("boom"),
	}
	for _, c := range cases {
		he := httpx.Normalize(MapError(c, "employee"))
		de := httpx.Normalize(MapDomainError(c, "employee"))
		if he.Status != de.Status || he.Code != de.Code || he.Message != de.Message {
			t.Errorf("%v: api %d/%s/%q vs domain %d/%s/%q", c, he.Status, he.Code, he.Message, de.Status, de.Code, de.Message)
		}
	}
}

func TestMapErrorNamesTheDuplicateField(t *testing.T) {
	for constraint, want := range map[string]string{
		"users_company_email_uq":  "Email address is already registered",
		"users_company_mobile_uq": "Mobile number is already registered",
		"inv_parties_gstin_check": "Invalid GSTIN format",
	} {
		got := httpx.Normalize(MapError(&pgconn.PgError{Code: CodeUniqueViolation, ConstraintName: constraint}, "employee")).Message
		if got != want {
			t.Errorf("%s: %q", constraint, got)
		}
	}
}

func TestMapDomainErrorPassThrough(t *testing.T) {
	d := domerr.Conflict("x")
	if got := MapDomainError(fmt.Errorf("w: %w", d), "e"); !errors.Is(got, domerr.ErrConflict) {
		t.Fatal("domain error not preserved")
	}
	if MapDomainError(nil, "e") != nil {
		t.Fatal("nil must stay nil")
	}
}

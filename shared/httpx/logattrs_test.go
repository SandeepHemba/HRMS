package httpx

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestLogAttrsDropsSubmittedValues(t *testing.T) {
	err := fmt.Errorf("insert: %w", &pgconn.PgError{Code: "23505", ConstraintName: "users_email_key", TableName: "users",
		Message: `duplicate key value violates unique constraint "users_email_key"`, Detail: "Key (email)=(secret@example.com) already exists."})
	got := fmt.Sprint(logAttrs(err)...)
	if strings.Contains(got, "secret@example.com") || !strings.Contains(got, "23505") || !strings.Contains(got, "users_email_key") {
		t.Fatalf("log attrs: %q", got)
	}
	if plain := logAttrs(fmt.Errorf("boom")); len(plain) != 2 || plain[0] != "error" {
		t.Fatalf("non-pg errors keep their message: %v", plain)
	}
}

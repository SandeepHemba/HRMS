package domerr

import (
	"errors"
	"fmt"
	"testing"
)

func TestKindMatching(t *testing.T) {
	err := fmt.Errorf("wrap: %w", Conflict("x"))
	if !errors.Is(err, ErrConflict) || errors.Is(err, ErrNotFound) {
		t.Fatal("kind matching broken")
	}
	if e, ok := As(err); !ok || e.Message != "x" {
		t.Fatal("As failed")
	}
	if v := Validation(map[string]string{"a": "b"}); v.Details["a"] != "b" || v.Message != "validation failed" {
		t.Fatal("validation shape")
	}
}

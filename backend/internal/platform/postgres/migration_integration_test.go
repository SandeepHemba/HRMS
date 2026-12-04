//go:build integration

package postgres_test

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/SandeepHemba/HRMS/backend/internal/testutil"
)

// TestMigrationRoundTrip applies every down migration (newest first) and expects an
// empty schema, then re-applies every up migration.
func TestMigrationRoundTrip(t *testing.T) {
	ctx := context.Background()
	env := testutil.Start(t)
	read := func(pattern string, reverse bool) []string {
		files, _ := filepath.Glob(filepath.Join("..", "..", "..", "db", "migrations", pattern))
		sort.Strings(files)
		if reverse {
			for i, j := 0, len(files)-1; i < j; i, j = i+1, j-1 {
				files[i], files[j] = files[j], files[i]
			}
		}
		if len(files) == 0 {
			t.Fatalf("no files for %s", pattern)
		}
		return files
	}
	for _, f := range read("*.down.sql", true) {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := env.Owner.Exec(ctx, string(b)); err != nil {
			t.Fatalf("down %s: %v", filepath.Base(f), err)
		}
	}
	var n int
	if err := env.Owner.QueryRow(ctx, `SELECT count(*) FROM pg_tables WHERE schemaname='public'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("down left %d tables (err=%v)", n, err)
	}
	for _, f := range read("*.up.sql", false) {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := env.Owner.Exec(ctx, string(b)); err != nil {
			t.Fatalf("re-up %s: %v", filepath.Base(f), err)
		}
	}
}

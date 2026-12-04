//go:build integration

// Package testutil starts a real PostgreSQL (embedded, no Docker) for integration tests,
// applies the production migrations and exposes both the owner and the RLS-bound app pool.
package testutil

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	embedded "github.com/fergusstrange/embedded-postgres"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SandeepHemba/HRMS/backend/internal/config"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/postgres"
)

type Env struct {
	Owner   *pgxpool.Pool // superuser/owner: DDL, fixtures, trigger/grant checks
	App     *postgres.DB  // hrms_app: what the API uses; RLS applies
	AppPool *pgxpool.Pool
}

func freePort(t *testing.T) uint32 {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return uint32(l.Addr().(*net.TCPAddr).Port)
}

// Start boots PostgreSQL 16, creates the hrms_app role and applies all *.up.sql.
func Start(t *testing.T) *Env {
	t.Helper()
	ctx := context.Background()
	port := freePort(t)
	dir := t.TempDir()
	pg := embedded.NewDatabase(embedded.DefaultConfig().
		Version(embedded.V16).Port(port).
		DataPath(filepath.Join(dir, "data")).RuntimePath(filepath.Join(dir, "run")).
		Username("postgres").Password("postgres").Database("hrms").
		Logger(nil))
	if err := pg.Start(); err != nil {
		t.Fatalf("start embedded postgres: %v", err)
	}
	t.Cleanup(func() { _ = pg.Stop() })

	ownerURL := fmt.Sprintf("postgres://postgres:postgres@127.0.0.1:%d/hrms?sslmode=disable", port)
	owner, err := pgxpool.New(ctx, ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(owner.Close)
	if _, err := owner.Exec(ctx, `CREATE ROLE hrms_app LOGIN NOSUPERUSER NOBYPASSRLS PASSWORD 'app'`); err != nil {
		t.Fatalf("create app role: %v", err)
	}
	files, _ := filepath.Glob(filepath.Join("..", "..", "db", "migrations", "*.up.sql"))
	if len(files) == 0 {
		files, _ = filepath.Glob(filepath.Join("..", "..", "..", "db", "migrations", "*.up.sql"))
	}
	if len(files) == 0 {
		t.Fatal("no migrations found")
	}
	sort.Strings(files)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := owner.Exec(ctx, string(b)); err != nil {
			t.Fatalf("apply %s: %v", f, err)
		}
	}
	appURL := strings.Replace(ownerURL, "postgres:postgres", "hrms_app:app", 1)
	app, err := postgres.New(ctx, config.Postgres{URL: appURL, MaxConns: 8, MinConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	return &Env{Owner: owner, App: app, AppPool: app.Pool}
}

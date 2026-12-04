//go:build integration

package postgres_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/backend/internal/db"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/postgres"
	"github.com/SandeepHemba/HRMS/backend/internal/testutil"
)

const insCompany = `INSERT INTO companies (id, code, legal_name, trade_name, gstin, pan, gst_state_code, registered_address, contact_email, contact_mobile, status)
VALUES ($1,$2,'Legal','Trade',$3,$4,$5,'1 Main Road, City','a@b.co','+919876543210','ACTIVE')`

func count(t *testing.T, ctx context.Context, tn postgres.Tenant, d *postgres.DB, table string) int {
	t.Helper()
	var n int
	err := d.WithTenantTx(ctx, tn, func(ctx context.Context, tx pgx.Tx, _ *db.Queries) error {
		return tx.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&n)
	})
	if err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func TestRLSAndAuditGuarantees(t *testing.T) {
	ctx := context.Background()
	env := testutil.Start(t)
	a, b := uuid.New(), uuid.New()
	for _, c := range []struct {
		id                   uuid.UUID
		code, gstin, pan, st string
	}{{a, "ALPHA111", "07AAGFF2194N1Z1", "AAGFF2194N", "07"}, {b, "BRAVO222", "27AAPFU0939F1ZV", "AAPFU0939F", "27"}} {
		if _, err := env.Owner.Exec(ctx, insCompany, c.id, c.code, c.gstin, c.pan, c.st); err != nil {
			t.Fatal(err)
		}
	}
	ua, ub := uuid.New(), uuid.New()
	for _, u := range []struct {
		id, co uuid.UUID
		email  string
	}{{ua, a, "ua@a.co"}, {ub, b, "ub@b.co"}} {
		if _, err := env.Owner.Exec(ctx, `INSERT INTO users (id, company_id, role, full_name, email, password_hash) VALUES ($1,$2,'COMPANY_ADMIN','U',$3,'x')`, u.id, u.co, u.email); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := env.Owner.Exec(ctx, `INSERT INTO users (role, full_name, email, password_hash) VALUES ('PLATFORM_ADMIN','P','p@x.co','x')`); err != nil {
		t.Fatal(err)
	}

	t.Run("no context sees nothing", func(t *testing.T) {
		var n int
		if err := env.AppPool.QueryRow(ctx, `SELECT count(*) FROM companies`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("n=%d err=%v", n, err)
		}
		if err := env.AppPool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("users n=%d err=%v", n, err)
		}
	})

	t.Run("tenant sees only its rows", func(t *testing.T) {
		ta := postgres.TenantFor(a, &ua, "COMPANY_ADMIN")
		if n := count(t, ctx, ta, env.App, "companies"); n != 1 {
			t.Fatalf("companies visible to A = %d", n)
		}
		if n := count(t, ctx, ta, env.App, "users"); n != 1 {
			t.Fatalf("users visible to A = %d (platform admin / B leaked)", n)
		}
	})

	t.Run("platform sees all", func(t *testing.T) {
		pt := postgres.PlatformTenant(nil)
		if n := count(t, ctx, pt, env.App, "companies"); n != 2 {
			t.Fatalf("companies = %d", n)
		}
		if n := count(t, ctx, pt, env.App, "users"); n != 3 {
			t.Fatalf("users = %d", n)
		}
	})

	t.Run("tenant cannot write into another tenant", func(t *testing.T) {
		ta := postgres.TenantFor(a, &ua, "COMPANY_ADMIN")
		err := env.App.WithTenantTx(ctx, ta, func(ctx context.Context, tx pgx.Tx, _ *db.Queries) error {
			_, err := tx.Exec(ctx, `INSERT INTO users (company_id, role, full_name, email, password_hash) VALUES ($1,'EMPLOYEE','X','x@b.co','x')`, b)
			return err
		})
		if err == nil || !strings.Contains(err.Error(), "row-level security") {
			t.Fatalf("cross-tenant insert must be rejected by RLS, got %v", err)
		}
		var affected int64
		_ = env.App.WithTenantTx(ctx, ta, func(ctx context.Context, tx pgx.Tx, _ *db.Queries) error {
			tag, err := tx.Exec(ctx, `UPDATE companies SET trade_name='pwned' WHERE id=$1`, b)
			affected = tag.RowsAffected()
			return err
		})
		if affected != 0 {
			t.Fatalf("cross-tenant update touched %d rows", affected)
		}
	})

	t.Run("context does not leak across pooled connections", func(t *testing.T) {
		_ = count(t, ctx, postgres.TenantFor(a, &ua, "COMPANY_ADMIN"), env.App, "companies")
		for i := 0; i < 20; i++ { // hit every pooled connection
			var n int
			if err := env.AppPool.QueryRow(ctx, `SELECT count(*) FROM companies`).Scan(&n); err != nil || n != 0 {
				t.Fatalf("leak: n=%d err=%v", n, err)
			}
		}
	})

	t.Run("audit log is append-only", func(t *testing.T) {
		ta := postgres.TenantFor(a, &ua, "COMPANY_ADMIN")
		err := env.App.WithTenantTx(ctx, ta, func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
			return q.InsertAuditLog(ctx, db.InsertAuditLogParams{CompanyID: &a, ActorType: db.ActorTypeUSER, ActorUserID: &ua, ActorRole: "COMPANY_ADMIN",
				Action: "X", EntityType: "t", EntityID: "1", NewValues: []byte(`{"k":1}`)})
		})
		if err != nil {
			t.Fatalf("insert audit: %v", err)
		}
		// another tenant's audit row is rejected
		err = env.App.WithTenantTx(ctx, ta, func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
			return q.InsertAuditLog(ctx, db.InsertAuditLogParams{CompanyID: &b, ActorType: db.ActorTypeUSER, ActorRole: "COMPANY_ADMIN", Action: "X", EntityType: "t", EntityID: "1"})
		})
		if err == nil {
			t.Fatal("audit insert for another tenant must fail")
		}
		for _, stmt := range []string{`UPDATE audit_logs SET action='Y'`, `DELETE FROM audit_logs`, `TRUNCATE audit_logs`} {
			if _, err := env.Owner.Exec(ctx, stmt); err == nil || !strings.Contains(err.Error(), "append-only") {
				t.Errorf("owner %q must hit the immutability trigger, got %v", stmt, err)
			}
			if err := env.App.WithTenantTx(ctx, ta, func(ctx context.Context, tx pgx.Tx, _ *db.Queries) error {
				_, e := tx.Exec(ctx, stmt)
				return e
			}); err == nil {
				t.Errorf("app role %q must be refused", stmt)
			}
		}
		if n := count(t, ctx, ta, env.App, "audit_logs"); n != 1 {
			t.Fatalf("audit rows visible = %d", n)
		}
	})

	t.Run("integrity constraints", func(t *testing.T) {
		bad := map[string]string{
			"platform admin with company": `INSERT INTO users (company_id, role, full_name, email, password_hash) VALUES ('` + a.String() + `','PLATFORM_ADMIN','x','q1@x.co','x')`,
			"employee without company":    `INSERT INTO users (role, full_name, email, password_hash) VALUES ('EMPLOYEE','x','q2@x.co','x')`,
			"user without identifier":     `INSERT INTO users (company_id, role, full_name, password_hash) VALUES ('` + a.String() + `','EMPLOYEE','x','x')`,
			"bad mobile":                  `INSERT INTO users (company_id, role, full_name, mobile, password_hash) VALUES ('` + a.String() + `','EMPLOYEE','x','12345','x')`,
			"duplicate email in company":  `INSERT INTO users (company_id, role, full_name, email, password_hash) VALUES ('` + a.String() + `','EMPLOYEE','x','UA@a.co','x')`,
			"pan not matching gstin":      `UPDATE companies SET pan='ZZZZZ9999Z' WHERE id='` + a.String() + `'`,
			"bad gstin format":            `UPDATE companies SET gstin='NOTAGSTIN' WHERE id='` + a.String() + `'`,
		}
		for name, stmt := range bad {
			if _, err := env.Owner.Exec(ctx, stmt); err == nil {
				t.Errorf("%s: accepted", name)
			}
		}
		// same e-mail in different companies is allowed
		if _, err := env.Owner.Exec(ctx, `INSERT INTO users (company_id, role, full_name, email, password_hash) VALUES ($1,'EMPLOYEE','x','ua@a.co','x')`, b); err != nil {
			t.Errorf("same e-mail in another company must be allowed: %v", err)
		}
	})

}

package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	pg "github.com/SandeepHemba/HRMS/shared/platform/postgres"
)

// Admins resolves platform administrator e-mail addresses.
type Admins struct{ DB *pg.DB }

func (a Admins) PlatformAdminEmails(ctx context.Context) (out []string, err error) {
	err = a.DB.WithSystemTx(ctx, func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		var e error
		out, e = q.ListPlatformAdminEmails(ctx)
		return e
	})
	return out, err
}

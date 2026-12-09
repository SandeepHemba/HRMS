package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/outbox"
	pg "github.com/SandeepHemba/HRMS/shared/platform/postgres"
)

// Housekeeping deletes expired sessions and old published outbox rows.
type Housekeeping struct{ DB *pg.DB }

func (h Housekeeping) PurgeExpiredSessions(ctx context.Context) (n int64, err error) {
	err = h.DB.WithSystemTx(ctx, func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		var e error
		n, e = q.DeleteExpiredSessions(ctx)
		return e
	})
	return n, err
}

func (h Housekeeping) PurgePublishedOutbox(ctx context.Context, olderThan time.Duration) (int64, error) {
	return outbox.Purge(ctx, h.DB, olderThan)
}

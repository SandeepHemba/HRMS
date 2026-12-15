package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	pg "github.com/SandeepHemba/HRMS/shared/platform/postgres"
)

// AttendanceLog settles rows of attendance_notification_logs after the mailer has answered.
type AttendanceLog struct{ DB *pg.DB }

// Settle sets a row's outcome. SENT stamps sent_at; a later SENT may replace an earlier FAILED (redelivery).
func (a AttendanceLog) Settle(ctx context.Context, companyID, logID uuid.UUID, status, errMsg string) error {
	return a.DB.WithSystemTx(ctx, func(ctx context.Context, tx pgx.Tx, _ *db.Queries) error {
		_, err := tx.Exec(ctx, `UPDATE attendance_notification_logs
			SET status = $3, error_message = $4, sent_at = CASE WHEN $3 = 'SENT' THEN now() ELSE sent_at END
			WHERE company_id = $1 AND id = $2 AND status IN ('PENDING', 'FAILED')`, companyID, logID, status, errMsg)
		return err
	})
}

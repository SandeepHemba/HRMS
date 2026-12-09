package attendance

import (
	"context"
	"time"

	"github.com/SandeepHemba/HRMS/shared/events"
)

// DefaultBatch is how many rows the monitor claims per transaction.
const DefaultBatch = 100

// SendReminders claims up to limit sessions whose check-out reminder is due, marks them
// sent and raises the reminder event, all in one transaction. Rows are claimed with
// FOR UPDATE SKIP LOCKED, so several workers can run it at once.
func (s *Service) SendReminders(ctx context.Context, limit int) (int, error) {
	n := 0
	err := s.UoW.System(ctx, func(ctx context.Context, tx Tx) error {
		rows, err := tx.ClaimReminderSessions(ctx, limit)
		if err != nil {
			return err
		}
		for _, sess := range rows {
			if err := tx.MarkReminderSent(ctx, sess.ID); err != nil {
				return err
			}
			emp, err := tx.EmployeeByID(ctx, sess.EmployeeID)
			if err != nil {
				return err
			}
			ev := baseEvent(emp, sess.BusinessDate)
			ev.CheckInAt, ev.DeadlineAt = sess.CheckInAt.UTC().Format(time.RFC3339), sess.DeadlineAt.UTC().Format(time.RFC3339)
			ev.To = tx.Recipients(ctx, emp, true, false, false)
			if err := tx.Publish(ctx, sess.CompanyID, events.SubjectAttReminder, ev); err != nil {
				return err
			}
		}
		n = len(rows)
		return nil
	})
	return n, err
}

// MarkExpired claims up to limit open sessions past their deadline and applies the
// 24-hour auto-absent rule to each in the same transaction.
func (s *Service) MarkExpired(ctx context.Context, limit int) (int, error) {
	n := 0
	err := s.UoW.System(ctx, func(ctx context.Context, tx Tx) error {
		rows, err := tx.ClaimExpiredSessions(ctx, limit)
		if err != nil {
			return err
		}
		for _, sess := range rows {
			if err := autoAbsent(ctx, tx, sess); err != nil {
				return err
			}
		}
		n = len(rows)
		return nil
	})
	return n, err
}

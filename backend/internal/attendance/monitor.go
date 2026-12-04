package attendance

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/backend/internal/audit"
	"github.com/SandeepHemba/HRMS/backend/internal/db"
	"github.com/SandeepHemba/HRMS/backend/internal/events"
	"github.com/SandeepHemba/HRMS/backend/internal/outbox"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/postgres"
)

// Monitor enforces the auto-absent rule and raises check-out reminders. Every pass is
// idempotent and safe to run on several workers at once: rows are claimed with
// FOR UPDATE SKIP LOCKED and a session leaves the OPEN state in the same transaction
// that raises its event.
type Monitor struct {
	DB       *postgres.DB
	Log      *slog.Logger
	Interval time.Duration
	Batch    int32
	Now      func() time.Time
}

func (m *Monitor) Run(ctx context.Context) {
	iv := m.Interval
	if iv <= 0 {
		iv = 30 * time.Second
	}
	t := time.NewTicker(iv)
	defer t.Stop()
	for {
		if r, a, err := m.RunOnce(ctx); err != nil {
			m.Log.ErrorContext(ctx, "attendance monitor", "error", err)
		} else if r+a > 0 {
			m.Log.InfoContext(ctx, "attendance monitor", "reminders", r, "auto_absent", a)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// RunOnce drains all due reminders and expired sessions and reports the counts.
func (m *Monitor) RunOnce(ctx context.Context) (reminders, marked int, err error) {
	batch := m.Batch
	if batch <= 0 {
		batch = 100
	}
	for {
		n := 0
		err = m.DB.WithSystemTx(ctx, func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
			ctx = audit.WithMeta(ctx, audit.System(""))
			rows, e := q.ClaimReminderSessions(ctx, batch)
			if e != nil {
				return e
			}
			for _, s := range rows {
				if e := q.MarkReminderSent(ctx, s.ID); e != nil {
					return e
				}
				emp, e := q.GetEmployeeByID(ctx, s.EmployeeID)
				if e != nil {
					return e
				}
				ev := baseEvent(emp, s.BusinessDate)
				ev.CheckInAt, ev.DeadlineAt = s.CheckInAt.UTC().Format(time.RFC3339), s.DeadlineAt.UTC().Format(time.RFC3339)
				ev.To = recipients(ctx, q, emp, true, false, false)
				if e := outbox.Enqueue(ctx, q, &s.CompanyID, events.SubjectAttReminder, ev); e != nil {
					return e
				}
			}
			n = len(rows)
			return nil
		})
		if err != nil {
			return
		}
		reminders += n
		if n < int(batch) {
			break
		}
	}
	for {
		n := 0
		err = m.DB.WithSystemTx(ctx, func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
			ctx = audit.WithMeta(ctx, audit.System(""))
			rows, e := q.ClaimExpiredSessions(ctx, batch)
			if e != nil {
				return e
			}
			for _, s := range rows {
				if e := autoAbsent(ctx, q, s); e != nil {
					return e
				}
			}
			n = len(rows)
			return nil
		})
		if err != nil {
			return
		}
		marked += n
		if n < int(batch) {
			break
		}
	}
	return
}

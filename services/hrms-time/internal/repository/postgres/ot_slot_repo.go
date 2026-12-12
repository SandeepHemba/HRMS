package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/domain/attendance"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	pg "github.com/SandeepHemba/HRMS/shared/platform/postgres"
)

const otSlotSelect = `SELECT s.id, s.company_id, s.employee_id, e.emp_code, trim(e.first_name || ' ' || e.last_name), s.business_date, s.starts_at, s.ends_at,
	s.max_minutes, s.reason, s.status, s.created_by, CASE WHEN s.status = 'APPROVED' THEN att_ot_minutes(s.employee_id, s.business_date) ELSE 0 END
	FROM att_ot_slots s JOIN employees e ON e.id = s.employee_id`

func scanOTSlot(r pgx.Row) (s attendance.OTSlot, err error) {
	err = r.Scan(&s.ID, &s.CompanyID, &s.EmployeeID, &s.EmpCode, &s.EmployeeName, &s.BusinessDate, &s.StartsAt, &s.EndsAt,
		&s.MaxMinutes, &s.Reason, &s.Status, &s.CreatedBy, &s.PayableMinutes)
	return
}

func (t *attTx) InsertOTSlot(ctx context.Context, s attendance.OTSlot) (attendance.OTSlot, error) {
	var id uuid.UUID
	err := t.tx.QueryRow(ctx, `INSERT INTO att_ot_slots (company_id, employee_id, business_date, starts_at, ends_at, max_minutes, reason, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, s.CompanyID, s.EmployeeID, s.BusinessDate, s.StartsAt, s.EndsAt, s.MaxMinutes, s.Reason, s.CreatedBy).Scan(&id)
	if c, ok := pg.UniqueViolation(err); ok && c == "att_ot_slots_one_uq" {
		return s, domerr.Conflict("an overtime slot is already approved for that employee and date; cancel it first")
	}
	if err != nil {
		return s, err
	}
	return t.OTSlotByID(ctx, id)
}

func (t *attTx) OTSlotByID(ctx context.Context, id uuid.UUID) (attendance.OTSlot, error) {
	s, err := scanOTSlot(t.tx.QueryRow(ctx, otSlotSelect+` WHERE s.id = $1`, id))
	return s, nr(err)
}

func (t *attTx) CancelOTSlot(ctx context.Context, id, by uuid.UUID) (bool, error) {
	tag, err := t.tx.Exec(ctx, `UPDATE att_ot_slots SET status = 'CANCELLED', cancelled_by = $2, cancelled_at = now() WHERE id = $1 AND status = 'APPROVED'`, id, by)
	return tag.RowsAffected() == 1, err
}

func (t *attTx) ListOTSlots(ctx context.Context, f attendance.OTSlotFilter) ([]attendance.OTSlot, error) {
	rows, err := t.tx.Query(ctx, otSlotSelect+` WHERE s.status = 'APPROVED' AND s.business_date BETWEEN $1 AND $2
		AND ($3::uuid IS NULL OR s.employee_id = $3) AND ($4::uuid IS NULL OR e.supervisor_id = $4)
		ORDER BY s.business_date DESC, e.emp_code LIMIT 500`, f.From, f.To, f.EmployeeID, f.ScopeSupervisor)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (attendance.OTSlot, error) { return scanOTSlot(r) })
}

func (t *attTx) RestDay(ctx context.Context, employeeID uuid.UUID, date time.Time) (rest bool, err error) {
	err = t.tx.QueryRow(ctx, `SELECT EXTRACT(dow FROM $2::date)::smallint = ANY (COALESCE(sh.weekly_off, '{0}'::smallint[]))
		OR EXISTS (SELECT 1 FROM holidays h WHERE h.company_id = e.company_id AND h.holiday_date = $2 AND h.kind = 'PUBLIC'
			AND (h.location_id IS NULL OR h.location_id = e.location_id))
		FROM employees e LEFT JOIN shifts sh ON sh.id = e.shift_id WHERE e.id = $1`, employeeID, date).Scan(&rest)
	return rest, nr(err)
}

func (t *attTx) PayrollClosed(ctx context.Context, date time.Time) (closed bool, err error) {
	err = t.tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM payroll_runs WHERE status IN ('PROCESSED', 'LOCKED', 'PAID')
		AND $1::date BETWEEN cutoff_start_date AND cutoff_end_date)`, date).Scan(&closed)
	return closed, err
}

// fillOT sets the payable overtime of the listed days; only days with an approved slot can have any.
func (t *attTx) fillOT(ctx context.Context, days []attendance.DailyRecord, from, to time.Time, employeeID *uuid.UUID) error {
	rows, err := t.tx.Query(ctx, `SELECT employee_id, business_date, att_ot_minutes(employee_id, business_date) FROM att_ot_slots
		WHERE status = 'APPROVED' AND business_date BETWEEN $1 AND $2 AND ($3::uuid IS NULL OR employee_id = $3)`, from, to, employeeID)
	if err != nil {
		return err
	}
	type key struct {
		emp uuid.UUID
		day string
	}
	got := map[key]int{}
	var (
		emp  uuid.UUID
		day  time.Time
		mins int
	)
	if _, err := pgx.ForEachRow(rows, []any{&emp, &day, &mins}, func() error {
		got[key{emp, day.Format(time.DateOnly)}] = mins
		return nil
	}); err != nil {
		return err
	}
	for i := range days {
		days[i].ApprovedOTMin = got[key{days[i].EmployeeID, days[i].BusinessDate.Format(time.DateOnly)}]
	}
	return nil
}

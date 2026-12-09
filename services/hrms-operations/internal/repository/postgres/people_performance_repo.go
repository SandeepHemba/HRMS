package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/domain/people"
)

const cycleSelect = `SELECT c.id, c.name, to_char(c.period_start,'YYYY-MM-DD'), to_char(c.period_end,'YYYY-MM-DD'), to_char(c.self_review_deadline,'YYYY-MM-DD'),
	to_char(c.manager_review_deadline,'YYYY-MM-DD'), c.status,
	(SELECT count(*) FROM performance_reviews r WHERE r.company_id=c.company_id AND r.cycle_id=c.id),
	(SELECT count(*) FROM performance_reviews r WHERE r.company_id=c.company_id AND r.cycle_id=c.id AND r.status='COMPLETED')
	FROM review_cycles c`

func scanCycle(r pgx.Row) (v people.CycleView, err error) {
	err = r.Scan(&v.ID, &v.Name, &v.PeriodStart, &v.PeriodEnd, &v.SelfReviewDeadline, &v.ManagerReviewDeadline, &v.Status, &v.Reviews, &v.Completed)
	return
}

func (t *peopleTx) ListCycles(ctx context.Context, size, offset int) ([]people.CycleView, error) {
	rows, err := t.tx.Query(ctx, cycleSelect+` WHERE c.company_id=$1 ORDER BY c.period_start DESC, c.name LIMIT $2 OFFSET $3`, t.cid, size, offset)
	return collect(rows, err, scanCycle)
}

func (t *peopleTx) InsertCycle(ctx context.Context, w people.CycleWrite, by uuid.UUID) (id uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `INSERT INTO review_cycles (company_id, name, period_start, period_end, self_review_deadline, manager_review_deadline, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, t.cid, w.Name, w.Start, w.End, w.SelfDeadline, w.ManagerDeadline, by).Scan(&id)
	return
}

func (t *peopleTx) CycleStatusForUpdate(ctx context.Context, id uuid.UUID) (status string, err error) {
	err = t.tx.QueryRow(ctx, `SELECT status FROM review_cycles WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, t.cid).Scan(&status)
	return status, nr(err)
}

func (t *peopleTx) UpdateCycle(ctx context.Context, id uuid.UUID, w people.CycleWrite) error {
	_, err := t.tx.Exec(ctx, `UPDATE review_cycles SET name=$3, period_start=$4, period_end=$5, self_review_deadline=$6, manager_review_deadline=$7 WHERE id=$1 AND company_id=$2`,
		id, t.cid, w.Name, w.Start, w.End, w.SelfDeadline, w.ManagerDeadline)
	return err
}

func (t *peopleTx) SetCycleStatus(ctx context.Context, id uuid.UUID, status string) error {
	_, err := t.tx.Exec(ctx, `UPDATE review_cycles SET status=$3 WHERE id=$1 AND company_id=$2`, id, t.cid, status)
	return err
}

func (t *peopleTx) Cycle(ctx context.Context, id uuid.UUID) (people.CycleView, error) {
	v, err := scanCycle(t.tx.QueryRow(ctx, cycleSelect+` WHERE c.id=$1 AND c.company_id=$2`, id, t.cid))
	return v, nr(err)
}

func (t *peopleTx) CycleWindow(ctx context.Context, id uuid.UUID) (w people.CycleWindow, err error) {
	err = t.tx.QueryRow(ctx, `SELECT status, self_review_deadline, manager_review_deadline FROM review_cycles WHERE id=$1 AND company_id=$2`, id, t.cid).Scan(&w.Status, &w.SelfDeadline, &w.MgrDeadline)
	return w, nr(err)
}

func (t *peopleTx) CreateCycleReviews(ctx context.Context, cycleID uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO performance_reviews (company_id, cycle_id, employee_id, reviewer_id)
		SELECT company_id, $2, id, supervisor_id FROM employees WHERE company_id=$1 AND status IN ('ACTIVE','ON_NOTICE')
		ON CONFLICT (company_id, cycle_id, employee_id) DO NOTHING`, t.cid, cycleID)
	return err
}

// EnsureReviews creates the missing review rows of ACTIVE cycles for employees who joined
// or were moved under a supervisor after the cycle was activated, so they can still
// self-appraise and be scored. Idempotent.
func (t *peopleTx) EnsureReviews(ctx context.Context, employeeID, supervisorID *uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO performance_reviews (company_id, cycle_id, employee_id, reviewer_id)
		SELECT e.company_id, c.id, e.id, e.supervisor_id FROM employees e JOIN review_cycles c ON c.company_id=e.company_id AND c.status='ACTIVE'
		WHERE e.company_id=$1 AND e.status IN ('ACTIVE','ON_NOTICE') AND ($2::uuid IS NULL OR e.id=$2) AND ($3::uuid IS NULL OR e.supervisor_id=$3)
		ON CONFLICT (company_id, cycle_id, employee_id) DO NOTHING`, t.cid, employeeID, supervisorID)
	return err
}

const reviewSelect = `SELECT r.id, r.cycle_id, c.name, r.employee_id, e.emp_code, trim(e.first_name||' '||e.last_name), r.reviewer_id, r.self_rating, r.self_comments,
	r.manager_rating, r.manager_comments, r.final_rating, r.status, r.submitted_at, r.reviewed_at
	FROM performance_reviews r JOIN review_cycles c ON c.company_id=r.company_id AND c.id=r.cycle_id
	JOIN employees e ON e.company_id=r.company_id AND e.id=r.employee_id`

func scanReview(r pgx.Row) (v people.ReviewView, err error) {
	err = r.Scan(&v.ID, &v.CycleID, &v.CycleName, &v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.ReviewerID, &v.SelfRating, &v.SelfComments,
		&v.ManagerRating, &v.ManagerComments, &v.FinalRating, &v.Status, &v.SubmittedAt, &v.ReviewedAt)
	return
}

func (t *peopleTx) CycleReviews(ctx context.Context, cycleID uuid.UUID, size, offset int) ([]people.ReviewView, error) {
	rows, err := t.tx.Query(ctx, reviewSelect+` WHERE r.company_id=$1 AND r.cycle_id=$2 ORDER BY e.emp_code LIMIT $3 OFFSET $4`, t.cid, cycleID, size, offset)
	return collect(rows, err, scanReview)
}

func (t *peopleTx) TeamReviews(ctx context.Context, cycleID, supervisor uuid.UUID) ([]people.ReviewView, error) {
	rows, err := t.tx.Query(ctx, reviewSelect+` WHERE r.company_id=$1 AND r.cycle_id=$2 AND e.supervisor_id=$3 AND (e.status<>'EXITED' OR r.status='COMPLETED') ORDER BY e.emp_code`, t.cid, cycleID, supervisor)
	return collect(rows, err, scanReview)
}

func (t *peopleTx) EmployeeReviews(ctx context.Context, employeeID uuid.UUID) ([]people.ReviewView, error) {
	rows, err := t.tx.Query(ctx, reviewSelect+` WHERE r.company_id=$1 AND r.employee_id=$2 ORDER BY c.period_start DESC`, t.cid, employeeID)
	return collect(rows, err, scanReview)
}

func (t *peopleTx) Review(ctx context.Context, id uuid.UUID) (people.ReviewView, error) {
	v, err := scanReview(t.tx.QueryRow(ctx, reviewSelect+` WHERE r.id=$1 AND r.company_id=$2`, id, t.cid))
	return v, nr(err)
}

func (t *peopleTx) ReviewForUpdate(ctx context.Context, id uuid.UUID) (s people.ReviewState, err error) {
	err = t.tx.QueryRow(ctx, `SELECT cycle_id, employee_id, status FROM performance_reviews WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, t.cid).Scan(&s.CycleID, &s.EmployeeID, &s.Status)
	return s, nr(err)
}

func (t *peopleTx) ScoreReview(ctx context.Context, id, reviewer uuid.UUID, rating int, comments string, at time.Time) error {
	_, err := t.tx.Exec(ctx, `UPDATE performance_reviews SET reviewer_id=$3, manager_rating=$4, manager_comments=$5, final_rating=$4, status='COMPLETED', reviewed_at=$6 WHERE id=$1 AND company_id=$2`,
		id, t.cid, reviewer, rating, comments, at)
	return err
}

func (t *peopleTx) SelfReviewForUpdate(ctx context.Context, cycleID, employeeID uuid.UUID) (id uuid.UUID, status string, err error) {
	err = t.tx.QueryRow(ctx, `SELECT id, status FROM performance_reviews WHERE company_id=$1 AND cycle_id=$2 AND employee_id=$3 FOR UPDATE`, t.cid, cycleID, employeeID).Scan(&id, &status)
	return id, status, nr(err)
}

func (t *peopleTx) SubmitSelfReview(ctx context.Context, id uuid.UUID, rating int, comments string, at time.Time) error {
	_, err := t.tx.Exec(ctx, `UPDATE performance_reviews SET self_rating=$3, self_comments=$4, status='PENDING_MANAGER', submitted_at=$5 WHERE id=$1 AND company_id=$2`, id, t.cid, rating, comments, at)
	return err
}

// ---- goals ----

const goalCols = `id, cycle_id, employee_id, title, description, target_metric, weightage_pct, progress_pct, status`

func scanGoal(r pgx.Row) (g people.GoalView, err error) {
	err = r.Scan(&g.ID, &g.CycleID, &g.EmployeeID, &g.Title, &g.Description, &g.TargetMetric, &g.WeightagePct, &g.ProgressPct, &g.Status)
	return
}

func (t *peopleTx) Goals(ctx context.Context, cycleID, employeeID uuid.UUID) ([]people.GoalView, error) {
	rows, err := t.tx.Query(ctx, `SELECT `+goalCols+` FROM employee_goals WHERE company_id=$1 AND cycle_id=$2 AND employee_id=$3 ORDER BY created_at, id`, t.cid, cycleID, employeeID)
	return collect(rows, err, scanGoal)
}

func (t *peopleTx) GoalWeightUsed(ctx context.Context, cycleID, employeeID uuid.UUID) (used int, err error) {
	err = t.tx.QueryRow(ctx, `SELECT COALESCE(sum(weightage_pct),0) FROM employee_goals WHERE company_id=$1 AND cycle_id=$2 AND employee_id=$3 AND status<>'CANCELLED'`, t.cid, cycleID, employeeID).Scan(&used)
	return
}

func (t *peopleTx) InsertGoal(ctx context.Context, g people.NewGoal) (id uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `INSERT INTO employee_goals (company_id, cycle_id, employee_id, assigned_by, title, description, target_metric, weightage_pct)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, t.cid, g.CycleID, g.EmployeeID, g.AssignedBy, g.Title, g.Description, g.Metric, g.WeightagePct).Scan(&id)
	return
}

func (t *peopleTx) Goal(ctx context.Context, id uuid.UUID) (people.GoalView, error) {
	g, err := scanGoal(t.tx.QueryRow(ctx, `SELECT `+goalCols+` FROM employee_goals WHERE id=$1 AND company_id=$2`, id, t.cid))
	return g, nr(err)
}

func (t *peopleTx) GoalForUpdate(ctx context.Context, id uuid.UUID) (g people.GoalState, err error) {
	err = t.tx.QueryRow(ctx, `SELECT cycle_id, employee_id, status, progress_pct FROM employee_goals WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, t.cid).Scan(&g.CycleID, &g.EmployeeID, &g.Status, &g.Progress)
	return g, nr(err)
}

func (t *peopleTx) UpdateGoal(ctx context.Context, id uuid.UUID, progress int, status string) error {
	_, err := t.tx.Exec(ctx, `UPDATE employee_goals SET progress_pct=$3, status=$4 WHERE id=$1 AND company_id=$2`, id, t.cid, progress, status)
	return err
}

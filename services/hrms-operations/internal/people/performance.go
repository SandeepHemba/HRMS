package people

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

type CycleInput struct {
	Name                  string `json:"name" binding:"required,min=1,max=120"`
	PeriodStart           string `json:"period_start" binding:"required"`
	PeriodEnd             string `json:"period_end" binding:"required"`
	SelfReviewDeadline    string `json:"self_review_deadline" binding:"required"`
	ManagerReviewDeadline string `json:"manager_review_deadline" binding:"required"`
}

type CycleView struct {
	ID                    uuid.UUID `json:"id"`
	Name                  string    `json:"name"`
	PeriodStart           string    `json:"period_start"`
	PeriodEnd             string    `json:"period_end"`
	SelfReviewDeadline    string    `json:"self_review_deadline"`
	ManagerReviewDeadline string    `json:"manager_review_deadline"`
	Status                string    `json:"status"`
	Reviews               int       `json:"reviews"`
	Completed             int       `json:"completed"`
}

type GoalInput struct {
	CycleID      uuid.UUID `json:"cycle_id" binding:"required"`
	EmployeeID   uuid.UUID `json:"employee_id" binding:"required"`
	Title        string    `json:"title" binding:"required,min=1,max=160"`
	Description  string    `json:"description" binding:"max=2000"`
	TargetMetric string    `json:"target_metric" binding:"max=200"`
	WeightagePct int       `json:"weightage_pct" binding:"required,min=1,max=100"`
}

type GoalUpdate struct {
	ProgressPct *int   `json:"progress_pct" binding:"omitempty,min=0,max=100"`
	Status      string `json:"status" binding:"omitempty,oneof=IN_PROGRESS COMPLETED CANCELLED"`
}

type ProgressInput struct {
	ProgressPct int `json:"progress_pct" binding:"min=0,max=100"`
}

type GoalView struct {
	ID           uuid.UUID `json:"id"`
	CycleID      uuid.UUID `json:"cycle_id"`
	EmployeeID   uuid.UUID `json:"employee_id"`
	Title        string    `json:"title"`
	Description  string    `json:"description"`
	TargetMetric string    `json:"target_metric"`
	WeightagePct int       `json:"weightage_pct"`
	ProgressPct  int       `json:"progress_pct"`
	Status       string    `json:"status"`
}

type SelfInput struct {
	Rating   int    `json:"self_rating" binding:"required,min=1,max=5"`
	Comments string `json:"self_comments" binding:"max=4000"`
}

type ScoreInput struct {
	Rating   int    `json:"manager_rating" binding:"required,min=1,max=5"`
	Comments string `json:"manager_comments" binding:"max=4000"`
}

type ReviewView struct {
	ID              uuid.UUID  `json:"id"`
	CycleID         uuid.UUID  `json:"cycle_id"`
	CycleName       string     `json:"cycle_name"`
	EmployeeID      uuid.UUID  `json:"employee_id"`
	EmpCode         string     `json:"emp_code"`
	EmployeeName    string     `json:"employee_name"`
	ReviewerID      *uuid.UUID `json:"reviewer_id"`
	SelfRating      *int       `json:"self_rating"`
	SelfComments    string     `json:"self_comments"`
	ManagerRating   *int       `json:"manager_rating"`
	ManagerComments string     `json:"manager_comments"`
	FinalRating     *int       `json:"final_rating"`
	Status          string     `json:"status"`
	SubmittedAt     *time.Time `json:"submitted_at"`
	ReviewedAt      *time.Time `json:"reviewed_at"`
	Goals           []GoalView `json:"goals,omitempty"`
	GoalScorePct    *int       `json:"goal_score_pct,omitempty"`
}

const cycleSelect = `SELECT c.id, c.name, to_char(c.period_start,'YYYY-MM-DD'), to_char(c.period_end,'YYYY-MM-DD'), to_char(c.self_review_deadline,'YYYY-MM-DD'),
	to_char(c.manager_review_deadline,'YYYY-MM-DD'), c.status,
	(SELECT count(*) FROM performance_reviews r WHERE r.company_id=c.company_id AND r.cycle_id=c.id),
	(SELECT count(*) FROM performance_reviews r WHERE r.company_id=c.company_id AND r.cycle_id=c.id AND r.status='COMPLETED')
	FROM review_cycles c`

func scanCycle(r pgx.Row) (v CycleView, err error) {
	err = r.Scan(&v.ID, &v.Name, &v.PeriodStart, &v.PeriodEnd, &v.SelfReviewDeadline, &v.ManagerReviewDeadline, &v.Status, &v.Reviews, &v.Completed)
	return
}

func (in CycleInput) parse() (dates [4]time.Time, err error) {
	for i, f := range []struct{ name, v string }{{"period_start", in.PeriodStart}, {"period_end", in.PeriodEnd}, {"self_review_deadline", in.SelfReviewDeadline}, {"manager_review_deadline", in.ManagerReviewDeadline}} {
		if dates[i], err = parseDate(f.name, f.v); err != nil {
			return
		}
	}
	switch {
	case dates[1].Before(dates[0]):
		err = httpx.Validation(map[string]string{"period_end": "must not be before the period start"})
	case dates[2].Before(dates[0]):
		err = httpx.Validation(map[string]string{"self_review_deadline": "must not be before the period start"})
	case dates[3].Before(dates[2]):
		err = httpx.Validation(map[string]string{"manager_review_deadline": "must not be before the self-review deadline"})
	}
	return
}

func (s *Service) ListCycles(ctx context.Context, p middleware.Principal, page, size int) (out []CycleView, err error) {
	out = []CycleView{}
	err = s.tx(ctx, p, "review cycle", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		rows, err := tx.Query(ctx, cycleSelect+` WHERE c.company_id=$1 ORDER BY c.period_start DESC, c.name LIMIT $2 OFFSET $3`, cid, size, (page-1)*size)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v, err := scanCycle(rows)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

func (s *Service) SaveCycle(ctx context.Context, p middleware.Principal, id *uuid.UUID, in CycleInput) (out CycleView, err error) {
	in.Name = clean(in.Name)
	d, err := in.parse()
	if err != nil {
		return out, err
	}
	err = s.tx(ctx, p, "review cycle", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		var rid uuid.UUID
		if id == nil {
			if err := tx.QueryRow(ctx, `INSERT INTO review_cycles (company_id, name, period_start, period_end, self_review_deadline, manager_review_deadline, created_by)
				VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, cid, in.Name, d[0], d[1], d[2], d[3], p.UserID).Scan(&rid); err != nil {
				return err
			}
			if err := auditLog(ctx, q, cid, "performance.cycle.create", "review_cycle", rid.String(), nil, in, ""); err != nil {
				return err
			}
		} else {
			rid = *id
			var status string
			if err := tx.QueryRow(ctx, `SELECT status FROM review_cycles WHERE id=$1 AND company_id=$2 FOR UPDATE`, rid, cid).Scan(&status); err != nil {
				if err == pgx.ErrNoRows {
					return httpx.NotFound("review cycle not found")
				}
				return err
			}
			if status == "CLOSED" {
				return httpx.Conflict("a closed cycle cannot be edited")
			}
			if _, err := tx.Exec(ctx, `UPDATE review_cycles SET name=$3, period_start=$4, period_end=$5, self_review_deadline=$6, manager_review_deadline=$7 WHERE id=$1 AND company_id=$2`,
				rid, cid, in.Name, d[0], d[1], d[2], d[3]); err != nil {
				return err
			}
			if err := auditLog(ctx, q, cid, "performance.cycle.update", "review_cycle", rid.String(), nil, in, ""); err != nil {
				return err
			}
		}
		out, err = scanCycle(tx.QueryRow(ctx, cycleSelect+` WHERE c.id=$1 AND c.company_id=$2`, rid, cid))
		return err
	})
	return
}

// ensureReviews creates the missing review rows of ACTIVE cycles for employees who joined or were moved under a
// supervisor after the cycle was activated, so they can still self-appraise and be scored. Idempotent.
func ensureReviews(ctx context.Context, tx pgx.Tx, cid uuid.UUID, employeeID, supervisorID *uuid.UUID) error {
	_, err := tx.Exec(ctx, `INSERT INTO performance_reviews (company_id, cycle_id, employee_id, reviewer_id)
		SELECT e.company_id, c.id, e.id, e.supervisor_id FROM employees e JOIN review_cycles c ON c.company_id=e.company_id AND c.status='ACTIVE'
		WHERE e.company_id=$1 AND e.status IN ('ACTIVE','ON_NOTICE') AND ($2::uuid IS NULL OR e.id=$2) AND ($3::uuid IS NULL OR e.supervisor_id=$3)
		ON CONFLICT (company_id, cycle_id, employee_id) DO NOTHING`, cid, employeeID, supervisorID)
	return err
}

// SetCycleStatus moves a cycle DRAFT -> ACTIVE (creating one review per working employee) or ACTIVE -> CLOSED.
func (s *Service) SetCycleStatus(ctx context.Context, p middleware.Principal, id uuid.UUID, to string) (out CycleView, err error) {
	err = s.tx(ctx, p, "review cycle", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM review_cycles WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, cid).Scan(&status); err != nil {
			if err == pgx.ErrNoRows {
				return httpx.NotFound("review cycle not found")
			}
			return err
		}
		if (to == "ACTIVE" && status != "DRAFT") || (to == "CLOSED" && status != "ACTIVE") {
			return httpx.Conflict("a cycle moves DRAFT, then ACTIVE, then CLOSED")
		}
		if _, err := tx.Exec(ctx, `UPDATE review_cycles SET status=$3 WHERE id=$1 AND company_id=$2`, id, cid, to); err != nil {
			return err
		}
		if to == "ACTIVE" {
			if _, err := tx.Exec(ctx, `INSERT INTO performance_reviews (company_id, cycle_id, employee_id, reviewer_id)
				SELECT company_id, $2, id, supervisor_id FROM employees WHERE company_id=$1 AND status IN ('ACTIVE','ON_NOTICE')
				ON CONFLICT (company_id, cycle_id, employee_id) DO NOTHING`, cid, id); err != nil {
				return err
			}
		}
		if err := auditLog(ctx, q, cid, "performance.cycle."+map[string]string{"ACTIVE": "activate", "CLOSED": "close"}[to], "review_cycle", id.String(), map[string]string{"status": status}, map[string]string{"status": to}, ""); err != nil {
			return err
		}
		out, err = scanCycle(tx.QueryRow(ctx, cycleSelect+` WHERE c.id=$1 AND c.company_id=$2`, id, cid))
		return err
	})
	return
}

const reviewSelect = `SELECT r.id, r.cycle_id, c.name, r.employee_id, e.emp_code, trim(e.first_name||' '||e.last_name), r.reviewer_id, r.self_rating, r.self_comments,
	r.manager_rating, r.manager_comments, r.final_rating, r.status, r.submitted_at, r.reviewed_at
	FROM performance_reviews r JOIN review_cycles c ON c.company_id=r.company_id AND c.id=r.cycle_id
	JOIN employees e ON e.company_id=r.company_id AND e.id=r.employee_id`

func scanReview(r pgx.Row) (v ReviewView, err error) {
	err = r.Scan(&v.ID, &v.CycleID, &v.CycleName, &v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.ReviewerID, &v.SelfRating, &v.SelfComments,
		&v.ManagerRating, &v.ManagerComments, &v.FinalRating, &v.Status, &v.SubmittedAt, &v.ReviewedAt)
	return
}

func goalsFor(ctx context.Context, tx pgx.Tx, cid, cycle, emp uuid.UUID) ([]GoalView, *int, error) {
	rows, err := tx.Query(ctx, `SELECT id, cycle_id, employee_id, title, description, target_metric, weightage_pct, progress_pct, status
		FROM employee_goals WHERE company_id=$1 AND cycle_id=$2 AND employee_id=$3 ORDER BY created_at, id`, cid, cycle, emp)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out := []GoalView{}
	var w, wp int
	for rows.Next() {
		var g GoalView
		if err := rows.Scan(&g.ID, &g.CycleID, &g.EmployeeID, &g.Title, &g.Description, &g.TargetMetric, &g.WeightagePct, &g.ProgressPct, &g.Status); err != nil {
			return nil, nil, err
		}
		if g.Status != "CANCELLED" {
			w += g.WeightagePct
			wp += g.WeightagePct * g.ProgressPct
		}
		out = append(out, g)
	}
	if w == 0 {
		return out, nil, rows.Err()
	}
	score := (wp + w/2) / w
	return out, &score, rows.Err()
}

// Overview is the admin's company-wide appraisal status for one cycle.
func (s *Service) Overview(ctx context.Context, p middleware.Principal, id uuid.UUID, page, size int) (cycle CycleView, rows []ReviewView, err error) {
	rows = []ReviewView{}
	err = s.tx(ctx, p, "review cycle", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		var e error
		if e = ensureReviews(ctx, tx, cid, nil, nil); e != nil {
			return e
		}
		if cycle, e = scanCycle(tx.QueryRow(ctx, cycleSelect+` WHERE c.id=$1 AND c.company_id=$2`, id, cid)); e == pgx.ErrNoRows {
			return httpx.NotFound("review cycle not found")
		} else if e != nil {
			return e
		}
		rs, e := tx.Query(ctx, reviewSelect+` WHERE r.company_id=$1 AND r.cycle_id=$2 ORDER BY e.emp_code LIMIT $3 OFFSET $4`, cid, id, size, (page-1)*size)
		if e != nil {
			return e
		}
		defer rs.Close()
		for rs.Next() {
			v, e := scanReview(rs)
			if e != nil {
				return e
			}
			rows = append(rows, v)
		}
		return rs.Err()
	})
	return
}

// activeCycle loads a cycle that is open for goal and review work.
func activeCycle(ctx context.Context, tx pgx.Tx, cid, id uuid.UUID) (self, mgr time.Time, err error) {
	var status string
	err = tx.QueryRow(ctx, `SELECT status, self_review_deadline, manager_review_deadline FROM review_cycles WHERE id=$1 AND company_id=$2`, id, cid).Scan(&status, &self, &mgr)
	if err == pgx.ErrNoRows {
		return self, mgr, httpx.NotFound("review cycle not found")
	}
	if err == nil && status != "ACTIVE" {
		err = httpx.Conflict("this review cycle is not active")
	}
	return
}

func (s *Service) today() time.Time {
	n := s.now().UTC()
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// Team lists the supervisor's direct reports with their goals and review for a cycle.
func (s *Service) Team(ctx context.Context, p middleware.Principal, cycle uuid.UUID) (out []ReviewView, err error) {
	out = []ReviewView{}
	err = s.tx(ctx, p, "review", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		me, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		if err := ensureReviews(ctx, tx, cid, nil, &me); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, reviewSelect+` WHERE r.company_id=$1 AND r.cycle_id=$2 AND e.supervisor_id=$3 AND (e.status<>'EXITED' OR r.status='COMPLETED') ORDER BY e.emp_code`, cid, cycle, me)
		if err != nil {
			return err
		}
		var list []ReviewView
		for rows.Next() {
			v, err := scanReview(rows)
			if err != nil {
				rows.Close()
				return err
			}
			list = append(list, v)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for i := range list {
			if list[i].Goals, list[i].GoalScorePct, err = goalsFor(ctx, tx, cid, cycle, list[i].EmployeeID); err != nil {
				return err
			}
		}
		out = append(out, list...)
		return nil
	})
	return
}

func (s *Service) AssignGoal(ctx context.Context, p middleware.Principal, in GoalInput) (out GoalView, err error) {
	in.Title = clean(in.Title)
	if in.Title == "" {
		return out, httpx.Validation(map[string]string{"title": "title is required"})
	}
	err = s.tx(ctx, p, "goal", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		me, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		if ok, err := reportsTo(ctx, tx, cid, me, in.EmployeeID); err != nil {
			return err
		} else if !ok {
			return httpx.NotFound("employee not found in your team")
		}
		if _, _, err := activeCycle(ctx, tx, cid, in.CycleID); err != nil {
			return err
		}
		if err := ensureReviews(ctx, tx, cid, &in.EmployeeID, nil); err != nil {
			return err
		}
		var used int
		if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(weightage_pct),0) FROM employee_goals WHERE company_id=$1 AND cycle_id=$2 AND employee_id=$3 AND status<>'CANCELLED'`, cid, in.CycleID, in.EmployeeID).Scan(&used); err != nil {
			return err
		}
		if used+in.WeightagePct > 100 {
			return httpx.Validation(map[string]string{"weightage_pct": "goal weightages for one employee cannot add up to more than 100"})
		}
		var id uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO employee_goals (company_id, cycle_id, employee_id, assigned_by, title, description, target_metric, weightage_pct)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, cid, in.CycleID, in.EmployeeID, me, in.Title, clean(in.Description), clean(in.TargetMetric), in.WeightagePct).Scan(&id); err != nil {
			return err
		}
		if err := auditLog(ctx, q, cid, "performance.goal.assign", "employee_goal", id.String(), nil, in, ""); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT id, cycle_id, employee_id, title, description, target_metric, weightage_pct, progress_pct, status FROM employee_goals WHERE id=$1 AND company_id=$2`, id, cid).
			Scan(&out.ID, &out.CycleID, &out.EmployeeID, &out.Title, &out.Description, &out.TargetMetric, &out.WeightagePct, &out.ProgressPct, &out.Status)
	})
	return
}

// UpdateGoal changes progress/status. A supervisor may update goals of their reports; an employee only their own
// goals and only progress (never status), while the cycle is active.
func (s *Service) UpdateGoal(ctx context.Context, p middleware.Principal, id uuid.UUID, in GoalUpdate, asTeam bool) (out GoalView, err error) {
	if in.ProgressPct == nil && in.Status == "" {
		return out, httpx.Validation(map[string]string{"progress_pct": "set a progress or a status"})
	}
	err = s.tx(ctx, p, "goal", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		me, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		var cycle, emp uuid.UUID
		var status string
		var progress int
		if err := tx.QueryRow(ctx, `SELECT cycle_id, employee_id, status, progress_pct FROM employee_goals WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, cid).Scan(&cycle, &emp, &status, &progress); err != nil {
			if err == pgx.ErrNoRows {
				return httpx.NotFound("goal not found")
			}
			return err
		}
		if asTeam {
			if ok, err := reportsTo(ctx, tx, cid, me, emp); err != nil {
				return err
			} else if !ok {
				return httpx.NotFound("goal not found")
			}
		} else {
			if emp != me {
				return httpx.NotFound("goal not found")
			}
			if in.Status != "" {
				return httpx.Forbidden("only your supervisor can change a goal's status")
			}
		}
		if _, _, err := activeCycle(ctx, tx, cid, cycle); err != nil {
			return err
		}
		if status == "CANCELLED" {
			return httpx.Conflict("a cancelled goal cannot be updated")
		}
		np, ns := progress, status
		if in.ProgressPct != nil {
			np = *in.ProgressPct
			if np == 100 {
				ns = "COMPLETED"
			} else if status == "COMPLETED" {
				ns = "IN_PROGRESS"
			}
		}
		if in.Status != "" {
			ns = in.Status
		}
		if _, err := tx.Exec(ctx, `UPDATE employee_goals SET progress_pct=$3, status=$4 WHERE id=$1 AND company_id=$2`, id, cid, np, ns); err != nil {
			return err
		}
		if err := auditLog(ctx, q, cid, "performance.goal.update", "employee_goal", id.String(), map[string]any{"progress": progress, "status": status}, map[string]any{"progress": np, "status": ns}, ""); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT id, cycle_id, employee_id, title, description, target_metric, weightage_pct, progress_pct, status FROM employee_goals WHERE id=$1 AND company_id=$2`, id, cid).
			Scan(&out.ID, &out.CycleID, &out.EmployeeID, &out.Title, &out.Description, &out.TargetMetric, &out.WeightagePct, &out.ProgressPct, &out.Status)
	})
	return
}

// Score records the manager rating on a review of a direct report. The manager rating is the final rating.
func (s *Service) Score(ctx context.Context, p middleware.Principal, review uuid.UUID, in ScoreInput) (out ReviewView, err error) {
	err = s.tx(ctx, p, "review", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		me, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		var cycle, emp uuid.UUID
		var status string
		if err := tx.QueryRow(ctx, `SELECT cycle_id, employee_id, status FROM performance_reviews WHERE id=$1 AND company_id=$2 FOR UPDATE`, review, cid).Scan(&cycle, &emp, &status); err != nil {
			if err == pgx.ErrNoRows {
				return httpx.NotFound("review not found")
			}
			return err
		}
		if ok, err := reportsTo(ctx, tx, cid, me, emp); err != nil {
			return err
		} else if !ok {
			return httpx.NotFound("review not found")
		}
		_, mgr, err := activeCycle(ctx, tx, cid, cycle)
		if err != nil {
			return err
		}
		if status != "PENDING_MANAGER" {
			return httpx.Conflict("the employee has not submitted a self-appraisal yet, or the review is already complete")
		}
		if s.today().After(mgr) {
			return httpx.Conflict("the manager review deadline has passed")
		}
		if _, err := tx.Exec(ctx, `UPDATE performance_reviews SET reviewer_id=$3, manager_rating=$4, manager_comments=$5, final_rating=$4, status='COMPLETED', reviewed_at=$6 WHERE id=$1 AND company_id=$2`,
			review, cid, me, in.Rating, clean(in.Comments), s.now()); err != nil {
			return err
		}
		if err := auditLog(ctx, q, cid, "performance.review.score", "performance_review", review.String(), nil, map[string]any{"manager_rating": in.Rating}, ""); err != nil {
			return err
		}
		out, err = scanReview(tx.QueryRow(ctx, reviewSelect+` WHERE r.id=$1 AND r.company_id=$2`, review, cid))
		return err
	})
	return
}

// MyPerformance returns the caller's reviews with goals; manager feedback stays hidden until the review is complete.
func (s *Service) MyPerformance(ctx context.Context, p middleware.Principal) (out []ReviewView, err error) {
	out = []ReviewView{}
	err = s.tx(ctx, p, "review", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		me, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		if err := ensureReviews(ctx, tx, cid, &me, nil); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, reviewSelect+` WHERE r.company_id=$1 AND r.employee_id=$2 ORDER BY c.period_start DESC`, cid, me)
		if err != nil {
			return err
		}
		var list []ReviewView
		for rows.Next() {
			v, err := scanReview(rows)
			if err != nil {
				rows.Close()
				return err
			}
			list = append(list, v)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for i := range list {
			if list[i].Status != "COMPLETED" {
				list[i].ManagerRating, list[i].FinalRating, list[i].ManagerComments = nil, nil, ""
			}
			if list[i].Goals, list[i].GoalScorePct, err = goalsFor(ctx, tx, cid, list[i].CycleID, me); err != nil {
				return err
			}
		}
		out = append(out, list...)
		return nil
	})
	return
}

func (s *Service) SubmitSelf(ctx context.Context, p middleware.Principal, cycle uuid.UUID, in SelfInput) (out ReviewView, err error) {
	err = s.tx(ctx, p, "review", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		me, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		self, _, err := activeCycle(ctx, tx, cid, cycle)
		if err != nil {
			return err
		}
		var id uuid.UUID
		var status string
		if err := tx.QueryRow(ctx, `SELECT id, status FROM performance_reviews WHERE company_id=$1 AND cycle_id=$2 AND employee_id=$3 FOR UPDATE`, cid, cycle, me).Scan(&id, &status); err != nil {
			if err == pgx.ErrNoRows {
				return httpx.NotFound("you have no review in this cycle")
			}
			return err
		}
		if status != "PENDING_SELF" {
			return httpx.Conflict("your self-appraisal has already been submitted")
		}
		if s.today().After(self) {
			return httpx.Conflict("the self-review deadline has passed")
		}
		if _, err := tx.Exec(ctx, `UPDATE performance_reviews SET self_rating=$3, self_comments=$4, status='PENDING_MANAGER', submitted_at=$5 WHERE id=$1 AND company_id=$2`,
			id, cid, in.Rating, clean(in.Comments), s.now()); err != nil {
			return err
		}
		if err := auditLog(ctx, q, cid, "performance.review.self", "performance_review", id.String(), nil, map[string]any{"self_rating": in.Rating}, ""); err != nil {
			return err
		}
		out, err = scanReview(tx.QueryRow(ctx, reviewSelect+` WHERE r.id=$1 AND r.company_id=$2`, id, cid))
		return err
	})
	return
}

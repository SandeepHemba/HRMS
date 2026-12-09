package people

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// write validates the cycle's dates and their order.
func (in CycleInput) write() (CycleWrite, error) {
	w := CycleWrite{Name: clean(in.Name)}
	var dates [4]time.Time
	var err error
	for i, f := range []struct{ name, v string }{{"period_start", in.PeriodStart}, {"period_end", in.PeriodEnd}, {"self_review_deadline", in.SelfReviewDeadline}, {"manager_review_deadline", in.ManagerReviewDeadline}} {
		if dates[i], err = parseDate(f.name, f.v); err != nil {
			return w, err
		}
	}
	switch {
	case dates[1].Before(dates[0]):
		err = domerr.Validation(map[string]string{"period_end": "must not be before the period start"})
	case dates[2].Before(dates[0]):
		err = domerr.Validation(map[string]string{"self_review_deadline": "must not be before the period start"})
	case dates[3].Before(dates[2]):
		err = domerr.Validation(map[string]string{"manager_review_deadline": "must not be before the self-review deadline"})
	}
	w.Start, w.End, w.SelfDeadline, w.ManagerDeadline = dates[0], dates[1], dates[2], dates[3]
	return w, err
}

// goalScore is the weighted progress of the non-cancelled goals, rounded half-up, or nil
// when no goal carries weight.
func goalScore(goals []GoalView) *int {
	var w, wp int
	for _, g := range goals {
		if g.Status != "CANCELLED" {
			w += g.WeightagePct
			wp += g.WeightagePct * g.ProgressPct
		}
	}
	if w == 0 {
		return nil
	}
	score := (wp + w/2) / w
	return &score
}

// cycleTransitionOK reports whether a cycle may move to the target status: DRAFT, then
// ACTIVE, then CLOSED.
func cycleTransitionOK(status, to string) bool {
	return !((to == "ACTIVE" && status != "DRAFT") || (to == "CLOSED" && status != "ACTIVE"))
}

// goalStatus derives the status after a progress/status update: 100% completes a goal,
// lowering a completed goal's progress reopens it, and an explicit status wins.
func goalStatus(current string, progress int, in GoalUpdate) (newProgress int, newStatus string) {
	newProgress, newStatus = progress, current
	if in.ProgressPct != nil {
		newProgress = *in.ProgressPct
		if newProgress == 100 {
			newStatus = "COMPLETED"
		} else if current == "COMPLETED" {
			newStatus = "IN_PROGRESS"
		}
	}
	if in.Status != "" {
		newStatus = in.Status
	}
	return
}

func (s *Service) ListCycles(ctx context.Context, a domain.Actor, page, size int) (out []CycleView, err error) {
	err = s.do(ctx, a, "review cycle", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		out, err = tx.ListCycles(ctx, size, (page-1)*size)
		return err
	})
	return nonNil(out), err
}

func (s *Service) SaveCycle(ctx context.Context, a domain.Actor, id *uuid.UUID, in CycleInput) (out CycleView, err error) {
	in.Name = clean(in.Name)
	w, err := in.write()
	if err != nil {
		return out, err
	}
	err = s.do(ctx, a, "review cycle", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		var rid uuid.UUID
		if id == nil {
			var err error
			if rid, err = tx.InsertCycle(ctx, w, a.UserID); err != nil {
				return err
			}
			if err := audit(ctx, tx, cid, "performance.cycle.create", "review_cycle", rid.String(), nil, in, ""); err != nil {
				return err
			}
		} else {
			rid = *id
			status, err := tx.CycleStatusForUpdate(ctx, rid)
			if err != nil {
				if noRows(err) {
					return domerr.NotFound("review cycle not found")
				}
				return err
			}
			if status == "CLOSED" {
				return domerr.Conflict("a closed cycle cannot be edited")
			}
			if err := tx.UpdateCycle(ctx, rid, w); err != nil {
				return err
			}
			if err := audit(ctx, tx, cid, "performance.cycle.update", "review_cycle", rid.String(), nil, in, ""); err != nil {
				return err
			}
		}
		out, err = tx.Cycle(ctx, rid)
		return err
	})
	return
}

// SetCycleStatus moves a cycle DRAFT -> ACTIVE (creating one review per working employee)
// or ACTIVE -> CLOSED.
func (s *Service) SetCycleStatus(ctx context.Context, a domain.Actor, id uuid.UUID, to string) (out CycleView, err error) {
	err = s.do(ctx, a, "review cycle", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		status, err := tx.CycleStatusForUpdate(ctx, id)
		if err != nil {
			if noRows(err) {
				return domerr.NotFound("review cycle not found")
			}
			return err
		}
		if !cycleTransitionOK(status, to) {
			return domerr.Conflict("a cycle moves DRAFT, then ACTIVE, then CLOSED")
		}
		if err := tx.SetCycleStatus(ctx, id, to); err != nil {
			return err
		}
		if to == "ACTIVE" {
			if err := tx.CreateCycleReviews(ctx, id); err != nil {
				return err
			}
		}
		if err := audit(ctx, tx, cid, "performance.cycle."+map[string]string{"ACTIVE": "activate", "CLOSED": "close"}[to], "review_cycle", id.String(), map[string]string{"status": status}, map[string]string{"status": to}, ""); err != nil {
			return err
		}
		out, err = tx.Cycle(ctx, id)
		return err
	})
	return
}

// Overview is the admin's company-wide appraisal status for one cycle.
func (s *Service) Overview(ctx context.Context, a domain.Actor, id uuid.UUID, page, size int) (cycle CycleView, rows []ReviewView, err error) {
	err = s.do(ctx, a, "review cycle", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		if err := tx.EnsureReviews(ctx, nil, nil); err != nil {
			return err
		}
		c, err := tx.Cycle(ctx, id)
		if noRows(err) {
			return domerr.NotFound("review cycle not found")
		} else if err != nil {
			return err
		}
		cycle = c
		rows, err = tx.CycleReviews(ctx, id, size, (page-1)*size)
		return err
	})
	return cycle, nonNil(rows), err
}

// activeCycle loads a cycle that is open for goal and review work.
func activeCycle(ctx context.Context, tx Tx, id uuid.UUID) (CycleWindow, error) {
	w, err := tx.CycleWindow(ctx, id)
	if noRows(err) {
		return w, domerr.NotFound("review cycle not found")
	}
	if err == nil && w.Status != "ACTIVE" {
		err = domerr.Conflict("this review cycle is not active")
	}
	return w, err
}

// Team lists the supervisor's direct reports with their goals and review for a cycle.
func (s *Service) Team(ctx context.Context, a domain.Actor, cycle uuid.UUID) (out []ReviewView, err error) {
	err = s.do(ctx, a, "review", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		me, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		if err := tx.EnsureReviews(ctx, nil, &me); err != nil {
			return err
		}
		list, err := tx.TeamReviews(ctx, cycle, me)
		if err != nil {
			return err
		}
		for i := range list {
			if list[i].Goals, err = tx.Goals(ctx, cycle, list[i].EmployeeID); err != nil {
				return err
			}
			list[i].GoalScorePct = goalScore(list[i].Goals)
		}
		out = list
		return nil
	})
	return nonNil(out), err
}

// AssignGoal lets a supervisor set a weighted goal for a direct report in an active cycle.
func (s *Service) AssignGoal(ctx context.Context, a domain.Actor, in GoalInput) (out GoalView, err error) {
	in.Title = clean(in.Title)
	if in.Title == "" {
		return out, domerr.Validation(map[string]string{"title": "title is required"})
	}
	err = s.do(ctx, a, "goal", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		me, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		if ok, err := tx.ReportsTo(ctx, me, in.EmployeeID); err != nil {
			return err
		} else if !ok {
			return domerr.NotFound("employee not found in your team")
		}
		if _, err := activeCycle(ctx, tx, in.CycleID); err != nil {
			return err
		}
		if err := tx.EnsureReviews(ctx, &in.EmployeeID, nil); err != nil {
			return err
		}
		used, err := tx.GoalWeightUsed(ctx, in.CycleID, in.EmployeeID)
		if err != nil {
			return err
		}
		if used+in.WeightagePct > 100 {
			return domerr.Validation(map[string]string{"weightage_pct": "goal weightages for one employee cannot add up to more than 100"})
		}
		id, err := tx.InsertGoal(ctx, NewGoal{CycleID: in.CycleID, EmployeeID: in.EmployeeID, AssignedBy: me, Title: in.Title, Description: clean(in.Description), Metric: clean(in.TargetMetric), WeightagePct: in.WeightagePct})
		if err != nil {
			return err
		}
		if err := audit(ctx, tx, cid, "performance.goal.assign", "employee_goal", id.String(), nil, in, ""); err != nil {
			return err
		}
		out, err = tx.Goal(ctx, id)
		return err
	})
	return
}

// UpdateGoal changes progress/status. A supervisor may update goals of their reports; an
// employee only their own goals and only progress (never status), while the cycle is active.
func (s *Service) UpdateGoal(ctx context.Context, a domain.Actor, id uuid.UUID, in GoalUpdate, asTeam bool) (out GoalView, err error) {
	if in.ProgressPct == nil && in.Status == "" {
		return out, domerr.Validation(map[string]string{"progress_pct": "set a progress or a status"})
	}
	err = s.do(ctx, a, "goal", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		me, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		g, err := tx.GoalForUpdate(ctx, id)
		if err != nil {
			if noRows(err) {
				return domerr.NotFound("goal not found")
			}
			return err
		}
		if asTeam {
			if ok, err := tx.ReportsTo(ctx, me, g.EmployeeID); err != nil {
				return err
			} else if !ok {
				return domerr.NotFound("goal not found")
			}
		} else {
			if g.EmployeeID != me {
				return domerr.NotFound("goal not found")
			}
			if in.Status != "" {
				return domerr.Forbidden("only your supervisor can change a goal's status")
			}
		}
		if _, err := activeCycle(ctx, tx, g.CycleID); err != nil {
			return err
		}
		if g.Status == "CANCELLED" {
			return domerr.Conflict("a cancelled goal cannot be updated")
		}
		np, ns := goalStatus(g.Status, g.Progress, in)
		if err := tx.UpdateGoal(ctx, id, np, ns); err != nil {
			return err
		}
		if err := audit(ctx, tx, cid, "performance.goal.update", "employee_goal", id.String(), map[string]any{"progress": g.Progress, "status": g.Status}, map[string]any{"progress": np, "status": ns}, ""); err != nil {
			return err
		}
		out, err = tx.Goal(ctx, id)
		return err
	})
	return
}

// Score records the manager rating on a review of a direct report. The manager rating is
// the final rating.
func (s *Service) Score(ctx context.Context, a domain.Actor, review uuid.UUID, in ScoreInput) (out ReviewView, err error) {
	err = s.do(ctx, a, "review", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		me, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		r, err := tx.ReviewForUpdate(ctx, review)
		if err != nil {
			if noRows(err) {
				return domerr.NotFound("review not found")
			}
			return err
		}
		if ok, err := tx.ReportsTo(ctx, me, r.EmployeeID); err != nil {
			return err
		} else if !ok {
			return domerr.NotFound("review not found")
		}
		w, err := activeCycle(ctx, tx, r.CycleID)
		if err != nil {
			return err
		}
		if r.Status != "PENDING_MANAGER" {
			return domerr.Conflict("the employee has not submitted a self-appraisal yet, or the review is already complete")
		}
		if s.today().After(w.MgrDeadline) {
			return domerr.Conflict("the manager review deadline has passed")
		}
		if err := tx.ScoreReview(ctx, review, me, in.Rating, clean(in.Comments), s.now()); err != nil {
			return err
		}
		if err := audit(ctx, tx, cid, "performance.review.score", "performance_review", review.String(), nil, map[string]any{"manager_rating": in.Rating}, ""); err != nil {
			return err
		}
		out, err = tx.Review(ctx, review)
		return err
	})
	return
}

// MyPerformance returns the caller's reviews with goals; manager feedback stays hidden
// until the review is complete.
func (s *Service) MyPerformance(ctx context.Context, a domain.Actor) (out []ReviewView, err error) {
	err = s.do(ctx, a, "review", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		me, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		if err := tx.EnsureReviews(ctx, &me, nil); err != nil {
			return err
		}
		list, err := tx.EmployeeReviews(ctx, me)
		if err != nil {
			return err
		}
		for i := range list {
			hideManagerFeedback(&list[i])
			if list[i].Goals, err = tx.Goals(ctx, list[i].CycleID, me); err != nil {
				return err
			}
			list[i].GoalScorePct = goalScore(list[i].Goals)
		}
		out = list
		return nil
	})
	return nonNil(out), err
}

// hideManagerFeedback withholds the manager's rating and comments until the review is complete.
func hideManagerFeedback(r *ReviewView) {
	if r.Status != "COMPLETED" {
		r.ManagerRating, r.FinalRating, r.ManagerComments = nil, nil, ""
	}
}

// SubmitSelf records the employee's self-appraisal before the self-review deadline.
func (s *Service) SubmitSelf(ctx context.Context, a domain.Actor, cycle uuid.UUID, in SelfInput) (out ReviewView, err error) {
	err = s.do(ctx, a, "review", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		me, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		w, err := activeCycle(ctx, tx, cycle)
		if err != nil {
			return err
		}
		id, status, err := tx.SelfReviewForUpdate(ctx, cycle, me)
		if err != nil {
			if noRows(err) {
				return domerr.NotFound("you have no review in this cycle")
			}
			return err
		}
		if status != "PENDING_SELF" {
			return domerr.Conflict("your self-appraisal has already been submitted")
		}
		if s.today().After(w.SelfDeadline) {
			return domerr.Conflict("the self-review deadline has passed")
		}
		if err := tx.SubmitSelfReview(ctx, id, in.Rating, clean(in.Comments), s.now()); err != nil {
			return err
		}
		if err := audit(ctx, tx, cid, "performance.review.self", "performance_review", id.String(), nil, map[string]any{"self_rating": in.Rating}, ""); err != nil {
			return err
		}
		out, err = tx.Review(ctx, id)
		return err
	})
	return
}

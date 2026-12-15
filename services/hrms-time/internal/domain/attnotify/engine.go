package attnotify

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/events"
	"github.com/SandeepHemba/HRMS/shared/timeutil"
)

// Evaluate decides, for one company at one instant, which notifications are due, writes a delivery-log row for every
// recipient that has not been told yet this cycle, and queues the e-mails. Calling it again for the same instant (or a
// minute later) sends nothing new: the log's unique dedupe key is the guard, so several workers may run it at once.
func Evaluate(ctx context.Context, tx Tx, co Company, now time.Time) (Result, error) {
	loc, err := time.LoadLocation(co.Timezone)
	if err != nil {
		loc = time.FixedZone("IST", 5*3600+1800)
	}
	stored, err := tx.Rules(ctx, co.ID)
	if err != nil {
		return Result{}, err
	}
	run := &runCtx{tx: tx, co: co, loc: loc, now: now, facts: map[string][]EmpDay{}}
	y, m, d := now.In(loc).Date()
	run.today = time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	run.minute = now.In(loc).Hour()*60 + now.In(loc).Minute()
	for i, r := range effective(stored) {
		if !r.Enabled {
			continue
		}
		meta := Catalog()[i]
		var err error
		switch meta.Timing {
		case TimingShiftStart, TimingShiftEnd, TimingCheckIn:
			err = run.perEmployee(ctx, r, meta)
		default:
			if run.due(r) {
				err = run.clockRule(ctx, r)
			}
		}
		if err != nil {
			return run.res, fmt.Errorf("%s: %w", r.Type, err)
		}
	}
	return run.res, nil
}

type runCtx struct {
	tx     Tx
	co     Company
	loc    *time.Location
	now    time.Time
	today  time.Time // the company-local calendar date, as midnight UTC
	minute int       // minutes since local midnight
	facts  map[string][]EmpDay
	admins []string
	loaded bool
	res    Result
}

func iso(t time.Time) string { return t.Format(time.DateOnly) }

// at is the instant of minute-of-day min on the local calendar date.
func (r *runCtx) at(date time.Time, min int) time.Time {
	return time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, r.loc).Add(time.Duration(min) * time.Minute)
}

func (r *runCtx) day(ctx context.Context, date time.Time) ([]EmpDay, error) {
	if f, ok := r.facts[iso(date)]; ok {
		return f, nil
	}
	f, err := r.tx.DayFacts(ctx, r.co.ID, date)
	if err != nil {
		return nil, err
	}
	r.facts[iso(date)] = f
	return f, nil
}

func (r *runCtx) adminEmails(ctx context.Context) ([]string, error) {
	if !r.loaded {
		a, err := r.tx.AdminEmails(ctx, r.co.ID)
		if err != nil {
			return nil, err
		}
		r.admins, r.loaded = a, true
	}
	return r.admins, nil
}

// due reports whether a clock-timed rule is past its send time on a day it applies to.
func (r *runCtx) due(rule Rule) bool {
	if r.minute < rule.SendMinute {
		return false
	}
	switch rule.Frequency {
	case Weekly:
		return int(r.today.Weekday()) == rule.WeekDay
	case Monthly:
		return r.today.Day() >= rule.MonthDay
	}
	return true
}

// ---- per-employee rules (shift-relative) ----------------------------------------------------------------------------

func (r *runCtx) perEmployee(ctx context.Context, rule Rule, meta Meta) error {
	dates := []time.Time{r.today.AddDate(0, 0, -1), r.today}
	if meta.Timing == TimingCheckIn {
		dates = dates[1:]
	}
	for _, date := range dates {
		facts, err := r.day(ctx, date)
		if err != nil {
			return err
		}
		for _, e := range facts {
			event, ok := r.triggered(rule, e, date)
			if !ok {
				continue
			}
			if err := r.notifyEmployee(ctx, rule, e, date, event); err != nil {
				return err
			}
		}
	}
	return nil
}

// triggered applies the rule's condition to one employee-day and names the trigger event when it holds.
func (r *runCtx) triggered(rule Rule, e EmpDay, date time.Time) (string, bool) {
	start := r.at(date, e.ShiftStartMin)
	endDate := date
	if e.Overnight {
		endDate = date.AddDate(0, 0, 1)
	}
	end := r.at(endDate, e.ShiftEndMin)
	off := time.Duration(rule.OffsetMin) * time.Minute
	switch rule.Type {
	case CheckinReminder:
		if e.Working() && !e.HasSession && e.DailyStatus == "" && !r.now.Before(start.Add(off)) && r.now.Before(end) {
			return fmt.Sprintf("No check-in %d min after shift start", rule.OffsetMin), true
		}
	case CheckoutReminder:
		if e.OpenSession && !r.now.Before(end.Add(off)) {
			return fmt.Sprintf("Still checked in %d min after shift end", rule.OffsetMin), true
		}
	case MissingPunch:
		if e.OpenSession && !r.now.Before(end.Add(off)) {
			return fmt.Sprintf("Check-out missing %d min after shift end", rule.OffsetMin), true
		}
	case LateArrival:
		if e.HasSession && e.LateMin > 0 {
			return fmt.Sprintf("Checked in %d min late", e.LateMin), true
		}
	case Absent:
		if e.Working() && !e.HasSession && e.DailyStatus == "" && !r.now.Before(end.Add(off)) && r.now.Before(end.Add(24*time.Hour)) {
			return "No attendance on a working day", true
		}
	}
	return "", false
}

func (r *runCtx) notifyEmployee(ctx context.Context, rule Rule, e EmpDay, date time.Time, event string) error {
	subject, body := r.employeeMessage(rule.Type, e, date)
	for _, role := range rule.Recipients {
		var to []string
		switch role {
		case RoleEmployee:
			to = []string{e.Email}
		case RoleSupervisor:
			to = []string{e.SupervisorEmail}
		case RoleAdmin:
			a, err := r.adminEmails(ctx)
			if err != nil {
				return err
			}
			to = a
			if len(to) == 0 {
				to = []string{""}
			}
		}
		for _, addr := range to {
			sub, text := subject, body
			if role != RoleEmployee {
				sub, text = r.thirdPerson(rule.Type, e, date)
			}
			if err := r.send(ctx, rule.Type, event, role, addr, &e.EmployeeID, &date, "emp:"+e.EmployeeID.String()+"|"+iso(date), sub, text); err != nil {
				return err
			}
		}
	}
	return nil
}

func who(e EmpDay) string { return fmt.Sprintf("%s (%s)", e.Name, e.EmpCode) }

func (r *runCtx) employeeMessage(t Type, e EmpDay, date time.Time) (string, string) {
	d := timeutil.DisplayDate(date)
	shift := fmt.Sprintf("%s to %s", timeutil.DisplayClock(e.ShiftStartMin), timeutil.DisplayClock(e.ShiftEndMin))
	switch t {
	case CheckinReminder:
		return "Reminder: you have not checked in", fmt.Sprintf("Hello %s,\n\nYour shift on %s runs %s and no check-in is recorded yet. Please check in, or ask your supervisor to record your attendance.", e.Name, d, shift)
	case CheckoutReminder:
		return "Reminder: please check out", fmt.Sprintf("Hello %s,\n\nYour shift on %s ended at %s and you are still checked in. Please check out. A session still open 24 hours after check-in is marked absent automatically.", e.Name, d, timeutil.DisplayClock(e.ShiftEndMin))
	case MissingPunch:
		return "Missing check-out on " + d, fmt.Sprintf("Hello %s,\n\nYour check-out for %s is missing. Please request a regularization from the attendance page before the 24-hour limit.", e.Name, d)
	case LateArrival:
		return "Late check-in on " + d, fmt.Sprintf("Hello %s,\n\nYou checked in %d minute(s) after the allowed start on %s (shift %s).", e.Name, e.LateMin, d, shift)
	default: // Absent
		return "No attendance recorded for " + d, fmt.Sprintf("Hello %s,\n\nNo attendance is recorded for %s (shift %s). If you worked, please request a regularization.", e.Name, d, shift)
	}
}

func (r *runCtx) thirdPerson(t Type, e EmpDay, date time.Time) (string, string) {
	d := timeutil.DisplayDate(date)
	w := who(e)
	switch t {
	case CheckinReminder:
		return "Not checked in: " + w, fmt.Sprintf("%s has not checked in for %s (shift %s to %s).", w, d, timeutil.DisplayClock(e.ShiftStartMin), timeutil.DisplayClock(e.ShiftEndMin))
	case CheckoutReminder:
		return "Still checked in: " + w, fmt.Sprintf("%s is still checked in after the shift ended at %s on %s.", w, timeutil.DisplayClock(e.ShiftEndMin), d)
	case MissingPunch:
		return "Missing check-out: " + w, fmt.Sprintf("%s has no check-out for %s. The session will be marked absent automatically 24 hours after check-in unless it is regularized.", w, d)
	case LateArrival:
		return "Late check-in: " + w, fmt.Sprintf("%s checked in %d minute(s) after the allowed start on %s.", w, e.LateMin, d)
	default:
		return "No attendance: " + w, fmt.Sprintf("%s has no attendance recorded for %s.", w, d)
	}
}

// ---- clock-timed rules ----------------------------------------------------------------------------------------------

func (r *runCtx) clockRule(ctx context.Context, rule Rule) error {
	switch rule.Type {
	case RegReminder:
		return r.regReminder(ctx, rule)
	case PendingApproval:
		return r.pendingApproval(ctx, rule)
	}
	// reports
	from, to, label := r.today, r.today, "for "+timeutil.DisplayDate(r.today)
	cycle := iso(r.today)
	switch rule.Frequency {
	case Weekly:
		from = r.today.AddDate(0, 0, -6)
		label = fmt.Sprintf("for %s to %s", timeutil.DisplayDate(from), timeutil.DisplayDate(to))
	case Monthly:
		first := time.Date(r.today.Year(), r.today.Month(), 1, 0, 0, 0, 0, time.UTC)
		from, to = first.AddDate(0, -1, 0), first.AddDate(0, 0, -1)
		label = "for " + from.Format("January 2006")
		cycle = from.Format("2006-01")
	}
	rows, err := r.tx.Report(ctx, r.co.ID, from, to)
	if err != nil {
		return err
	}
	work := 0
	for _, x := range rows {
		work += x.WorkDays
	}
	if work == 0 { // a day off for everyone (weekly off or holiday): nothing to report
		return nil
	}
	event := fmt.Sprintf("%s schedule %s", strings.ToLower(rule.Frequency), label)
	if rule.Type == SupervisorSummary {
		groups := map[uuid.UUID][]ReportRow{}
		var order []uuid.UUID
		for _, x := range rows {
			if x.SupervisorID == nil {
				continue
			}
			if _, ok := groups[*x.SupervisorID]; !ok {
				order = append(order, *x.SupervisorID)
			}
			groups[*x.SupervisorID] = append(groups[*x.SupervisorID], x)
		}
		for _, sid := range order {
			g := groups[sid]
			subject := "Team attendance " + label
			body := fmt.Sprintf("Team attendance %s\n\n%s\n%s", label, totals(g), lines(g))
			if err := r.send(ctx, rule.Type, event, RoleSupervisor, g[0].SupervisorEmail, nil, &to, "sup:"+sid.String()+"|"+cycle, subject, body); err != nil {
				return err
			}
		}
		return nil
	}
	// admin reports
	subject := "Attendance report " + label
	body := fmt.Sprintf("Company attendance %s\n\n%s\n\nBy team\n%s", label, totals(rows), teamLines(rows))
	admins, err := r.adminEmails(ctx)
	if err != nil {
		return err
	}
	if len(admins) == 0 {
		admins = []string{""}
	}
	for _, a := range admins {
		if err := r.send(ctx, rule.Type, event, RoleAdmin, a, nil, &to, "company|"+cycle, subject, body); err != nil {
			return err
		}
	}
	return nil
}

func totals(rows []ReportRow) string {
	var p, h, a, l, lv, n, w int
	for _, x := range rows {
		p, h, a, l, lv, n, w = p+x.Present, h+x.HalfDay, a+x.Absent, l+x.Late, lv+x.Leave, n+x.NoRecord, w+x.WorkDays
	}
	return fmt.Sprintf("Employees: %d · working days: %d\nPresent: %d · Half day: %d · Absent: %d · Late: %d · On leave: %d · No record: %d", len(rows), w, p, h, a, l, lv, n)
}

func lines(rows []ReportRow) string {
	rows = slices.Clone(rows)
	sort.Slice(rows, func(i, j int) bool { return rows[i].EmpCode < rows[j].EmpCode })
	var b strings.Builder
	for _, x := range rows {
		fmt.Fprintf(&b, "- %s (%s): present %d, half day %d, absent %d, late %d, leave %d, no record %d\n", x.Name, x.EmpCode, x.Present, x.HalfDay, x.Absent, x.Late, x.Leave, x.NoRecord)
	}
	return b.String()
}

func teamLines(rows []ReportRow) string {
	by := map[string][]ReportRow{}
	for _, x := range rows {
		k := x.SupervisorName
		if k == "" {
			k = "No supervisor"
		}
		by[k] = append(by[k], x)
	}
	keys := make([]string, 0, len(by))
	for k := range by {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "%s: %s\n", k, strings.ReplaceAll(totals(by[k]), "\n", " · "))
	}
	return b.String()
}

func (r *runCtx) regReminder(ctx context.Context, rule Rule) error {
	gaps, err := r.tx.RegGaps(ctx, r.co.ID, r.today.AddDate(0, 0, -7), r.today)
	if err != nil {
		return err
	}
	byEmp := map[uuid.UUID][]Gap{}
	var order []uuid.UUID
	for _, g := range gaps {
		if _, ok := byEmp[g.EmployeeID]; !ok {
			order = append(order, g.EmployeeID)
		}
		byEmp[g.EmployeeID] = append(byEmp[g.EmployeeID], g)
	}
	admins, err := r.adminEmails(ctx)
	if err != nil {
		return err
	}
	event := "Auto-absent days without a regularization request"
	for _, id := range order {
		gs := byEmp[id]
		var days []string
		for _, g := range gs {
			days = append(days, timeutil.DisplayDate(g.Date))
		}
		list := strings.Join(days, ", ")
		for _, role := range rule.Recipients {
			to := []string{gs[0].Email}
			subject, body := "Regularization reminder: "+list, fmt.Sprintf("Hello %s,\n\nThese days were marked absent without a regularization request: %s.\nIf you worked, please request a regularization from the attendance page.", gs[0].Name, list)
			switch role {
			case RoleSupervisor:
				to = []string{gs[0].SupervisorEmail}
				subject, body = "Regularization reminder for "+gs[0].Name, fmt.Sprintf("%s (%s) has days marked absent with no regularization request: %s.", gs[0].Name, gs[0].EmpCode, list)
			case RoleAdmin:
				to = admins
				if len(to) == 0 {
					to = []string{""}
				}
				subject, body = "Regularization reminder for "+gs[0].Name, fmt.Sprintf("%s (%s) has days marked absent with no regularization request: %s.", gs[0].Name, gs[0].EmpCode, list)
			}
			for _, a := range to {
				if err := r.send(ctx, rule.Type, event, role, a, &id, &r.today, "emp:"+id.String()+"|"+iso(r.today), subject, body); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (r *runCtx) pendingApproval(ctx context.Context, rule Rule) error {
	pend, err := r.tx.PendingRegs(ctx, r.co.ID)
	if err != nil {
		return err
	}
	var due []PendingReg
	for _, p := range pend {
		if r.now.Sub(p.CreatedAt) >= time.Duration(rule.OffsetMin)*time.Minute {
			due = append(due, p)
		}
	}
	if len(due) == 0 {
		return nil
	}
	list := func(ps []PendingReg) string {
		var b strings.Builder
		for _, p := range ps {
			fmt.Fprintf(&b, "- %s (%s): %s, requested %s\n", p.Name, p.EmpCode, timeutil.DisplayDate(p.Date), timeutil.DisplayDate(p.CreatedAt.In(r.loc)))
		}
		return b.String()
	}
	event := "Regularization requests awaiting a decision"
	for _, role := range rule.Recipients {
		switch role {
		case RoleSupervisor:
			groups := map[string][]PendingReg{}
			var order []string
			for _, p := range due {
				if _, ok := groups[p.SupervisorEmail]; !ok {
					order = append(order, p.SupervisorEmail)
				}
				groups[p.SupervisorEmail] = append(groups[p.SupervisorEmail], p)
			}
			for _, e := range order {
				g := groups[e]
				if err := r.send(ctx, rule.Type, event, role, e, nil, &r.today, "pending|"+iso(r.today), fmt.Sprintf("%d regularization request(s) awaiting your decision", len(g)),
					"These regularization requests are waiting for a decision:\n\n"+list(g)); err != nil {
					return err
				}
			}
		case RoleAdmin:
			admins, err := r.adminEmails(ctx)
			if err != nil {
				return err
			}
			if len(admins) == 0 {
				admins = []string{""}
			}
			for _, a := range admins {
				if err := r.send(ctx, rule.Type, event, role, a, nil, &r.today, "pending|"+iso(r.today), fmt.Sprintf("%d regularization request(s) awaiting a decision", len(due)),
					"These regularization requests are waiting for a decision:\n\n"+list(due)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// ---- delivery -------------------------------------------------------------------------------------------------------

// send records one recipient's notification and queues the e-mail. The dedupe key is what keeps a cycle from repeating.
func (r *runCtx) send(ctx context.Context, t Type, event, role, email string, emp *uuid.UUID, date *time.Time, cycle, subject, body string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	e := LogEntry{CompanyID: r.co.ID, Type: t, Trigger: event, Email: email, Role: role, EmployeeID: emp, Date: date, Subject: subject, Status: "PENDING",
		DedupeKey: strings.Join([]string{string(t), role, email, cycle}, "|")}
	if email == "" {
		e.Status, e.Error = "SKIPPED", "no e-mail address on file for this recipient"
	}
	id, created, err := r.tx.InsertLog(ctx, e)
	if err != nil {
		return err
	}
	switch {
	case !created:
		r.res.Duplicates++
	case e.Status == "SKIPPED":
		r.res.Skipped++
	default:
		r.res.Queued++
		return r.tx.Publish(ctx, r.co.ID, events.SubjectAttNotice, events.AttendanceNotice{CompanyID: r.co.ID, LogID: id, To: []string{email}, Subject: subject, Body: body + "\n\n-- HRMS"})
	}
	return nil
}

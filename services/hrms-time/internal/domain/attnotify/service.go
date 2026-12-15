package attnotify

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// Service is the admin API (rules, delivery log, run now) and the worker entry point of the engine.
type Service struct {
	Repo  Repo
	Clock func() time.Time
}

func (s *Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock()
	}
	return time.Now()
}

// RuleView is a rule with its catalogue entry, as the settings screen shows it.
type RuleView struct {
	Meta
	Enabled    bool      `json:"enabled"`
	Frequency  string    `json:"frequency"`
	SendTime   string    `json:"send_time"` // HH:MM, 24-hour
	OffsetMin  int       `json:"offset_min"`
	WeekDay    int       `json:"week_day"`
	MonthDay   int       `json:"month_day"`
	Recipients []string  `json:"recipients"`
	IsDefault  bool      `json:"is_default"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// RuleInput is the editable part of a rule.
type RuleInput struct {
	Enabled    bool     `json:"enabled"`
	Frequency  string   `json:"frequency" binding:"required"`
	SendTime   string   `json:"send_time"`
	OffsetMin  int      `json:"offset_min"`
	WeekDay    int      `json:"week_day"`
	MonthDay   int      `json:"month_day"`
	Recipients []string `json:"recipients" binding:"max=3"`
}

// effective is the company's rule for every type: the stored row, or the default.
func effective(stored []Rule) []Rule {
	by := map[Type]Rule{}
	for _, r := range stored {
		by[r.Type] = r
	}
	var out []Rule
	for _, m := range Catalog() {
		if r, ok := by[m.Type]; ok {
			out = append(out, r)
		} else {
			out = append(out, m.Default)
		}
	}
	return out
}

func view(m Meta, r Rule) RuleView {
	return RuleView{Meta: m, Enabled: r.Enabled, Frequency: r.Frequency, SendTime: fmt.Sprintf("%02d:%02d", r.SendMinute/60, r.SendMinute%60),
		OffsetMin: r.OffsetMin, WeekDay: r.WeekDay, MonthDay: r.MonthDay, Recipients: r.Recipients, IsDefault: r.IsDefault, UpdatedAt: r.UpdatedAt}
}

// Rules lists every notification type with the company's current setting.
func (s *Service) Rules(ctx context.Context, a domain.Actor) ([]RuleView, error) {
	var out []RuleView
	err := s.Repo.Do(ctx, a, "notification rules", func(ctx context.Context, tx Tx) error {
		stored, err := tx.Rules(ctx, *a.CompanyID)
		if err != nil {
			return err
		}
		for i, r := range effective(stored) {
			out = append(out, view(Catalog()[i], r))
		}
		return nil
	})
	return out, err
}

// SaveRule validates and stores one type's setting and audits the change.
func (s *Service) SaveRule(ctx context.Context, a domain.Actor, t Type, in RuleInput) (RuleView, error) {
	meta, ok := MetaOf(t)
	if !ok || a.CompanyID == nil {
		return RuleView{}, domerr.NotFound("unknown notification type")
	}
	r, err := build(meta, in)
	if err != nil {
		return RuleView{}, err
	}
	var out RuleView
	err = s.Repo.Do(ctx, a, "notification rule", func(ctx context.Context, tx Tx) error {
		stored, err := tx.Rules(ctx, *a.CompanyID)
		if err != nil {
			return err
		}
		prev := effective(stored)[slices.IndexFunc(Catalog(), func(m Meta) bool { return m.Type == t })]
		if err := tx.SaveRule(ctx, *a.CompanyID, r, a.UserID); err != nil {
			return err
		}
		if err := tx.Audit(ctx, domain.AuditEntry{CompanyID: a.CompanyID, Action: "ATTENDANCE_NOTIFICATION_RULE_UPDATED", EntityType: "attendance_notification_rule", EntityID: string(t),
			Previous: summary(prev), New: summary(r)}); err != nil {
			return err
		}
		r.UpdatedAt = s.now()
		r.IsDefault = false
		out = view(meta, r)
		return nil
	})
	return out, err
}

func summary(r Rule) map[string]any {
	return map[string]any{"enabled": r.Enabled, "frequency": r.Frequency, "send_minute": r.SendMinute, "offset_min": r.OffsetMin, "week_day": r.WeekDay, "month_day": r.MonthDay, "recipients": r.Recipients}
}

func build(m Meta, in RuleInput) (Rule, error) {
	bad := map[string]string{}
	in.Frequency = strings.ToUpper(strings.TrimSpace(in.Frequency))
	if !slices.Contains(m.Frequencies, in.Frequency) {
		bad["frequency"] = "choose one of " + strings.ToLower(strings.Join(m.Frequencies, ", "))
	}
	minute := m.Default.SendMinute
	if in.MonthDay == 0 {
		in.MonthDay = 1
	}
	if m.Timing == TimingClock && in.SendTime != "" {
		t, err := time.Parse("15:04", in.SendTime)
		if err != nil {
			bad["send_time"] = "enter a time such as 18:30"
		} else {
			minute = t.Hour()*60 + t.Minute()
		}
	}
	if in.OffsetMin < 0 || in.OffsetMin > 720 || (m.Timing != TimingShiftStart && m.Timing != TimingShiftEnd && m.Timing != TimingClock && in.OffsetMin != 0) {
		bad["offset_min"] = "must be between 0 and 720 minutes"
	}
	if in.WeekDay < 0 || in.WeekDay > 6 {
		bad["week_day"] = "must be 0 (Sunday) to 6 (Saturday)"
	}
	if in.MonthDay < 1 || in.MonthDay > 28 {
		bad["month_day"] = "must be between 1 and 28"
	}
	seen := map[string]bool{}
	var rec []string
	for _, r := range in.Recipients {
		r = strings.ToUpper(strings.TrimSpace(r))
		if !slices.Contains(m.Roles, r) {
			bad["recipients"] = "this notification cannot be sent to " + strings.ToLower(r)
			break
		}
		if !seen[r] {
			seen[r] = true
			rec = append(rec, r)
		}
	}
	if in.Enabled && len(rec) == 0 && bad["recipients"] == "" {
		bad["recipients"] = "choose at least one recipient"
	}
	if len(bad) > 0 {
		return Rule{}, domerr.Validation(bad)
	}
	if rec == nil {
		rec = []string{}
	}
	return Rule{Type: m.Type, Enabled: in.Enabled, Frequency: in.Frequency, SendMinute: minute, OffsetMin: in.OffsetMin, WeekDay: in.WeekDay, MonthDay: in.MonthDay, Recipients: rec}, nil
}

// LogPage is one page of the delivery log.
type LogPage struct {
	Items []LogRow `json:"items"`
	Total int      `json:"total"`
}

// Logs lists the company's delivery log, newest first.
func (s *Service) Logs(ctx context.Context, a domain.Actor, f LogFilter) (LogPage, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	var out LogPage
	err := s.Repo.Do(ctx, a, "notification log", func(ctx context.Context, tx Tx) error {
		var err error
		out.Items, out.Total, err = tx.Logs(ctx, *a.CompanyID, f)
		return err
	})
	if out.Items == nil {
		out.Items = []LogRow{}
	}
	return out, err
}

// Result counts what one evaluation did.
type Result struct {
	Queued     int `json:"queued"`
	Skipped    int `json:"skipped"`
	Duplicates int `json:"duplicates"`
}

func (r *Result) add(o Result) {
	r.Queued += o.Queued
	r.Skipped += o.Skipped
	r.Duplicates += o.Duplicates
}

// RunNow evaluates the caller's company immediately. The delivery log's de-duplication makes it safe to press repeatedly.
func (s *Service) RunNow(ctx context.Context, a domain.Actor) (Result, error) {
	var res Result
	if a.CompanyID == nil {
		return res, domerr.Forbidden("no company")
	}
	err := s.Repo.Do(ctx, a, "notification run", func(ctx context.Context, tx Tx) error {
		co, err := tx.Company(ctx, *a.CompanyID)
		if err != nil {
			return err
		}
		res, err = Evaluate(ctx, tx, co, s.now())
		return err
	})
	return res, err
}

// RunAll evaluates every active company; the background worker calls it every minute or so.
func (s *Service) RunAll(ctx context.Context) (Result, error) {
	var total Result
	cos, err := s.Repo.Companies(ctx)
	if err != nil {
		return total, err
	}
	for _, co := range cos {
		err := s.Repo.System(ctx, func(ctx context.Context, tx Tx) error {
			r, err := Evaluate(ctx, tx, co, s.now())
			total.add(r)
			return err
		})
		if err != nil {
			return total, fmt.Errorf("company %s: %w", co.ID, err)
		}
	}
	return total, nil
}

// Package leave implements leave types, the holiday calendar, applications with
// half-day slots, an append-only balance ledger and scheduled accrual.
package leave

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/backend/internal/audit"
	"github.com/SandeepHemba/HRMS/backend/internal/db"
	"github.com/SandeepHemba/HRMS/backend/internal/httpx"
	"github.com/SandeepHemba/HRMS/backend/internal/middleware"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/postgres"
)

const dateLayout = "2006-01-02"

type Service struct {
	DB  *postgres.DB
	Now func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) run(ctx context.Context, p middleware.Principal, what string, fn func(ctx context.Context, q *db.Queries) error) error {
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error { return fn(ctx, q) })
	return postgres.MapError(err, what)
}

func companyOf(p middleware.Principal) (uuid.UUID, error) {
	if p.CompanyID == nil {
		return uuid.Nil, httpx.Forbidden("a company context is required")
	}
	return *p.CompanyID, nil
}

func dateOnly(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

var codeRe = regexp.MustCompile(`^[A-Z0-9_-]{1,10}$`)

// ---------------------------------------------------------------------------
// Leave types
// ---------------------------------------------------------------------------

type TypeInput struct {
	Code               string   `json:"code" binding:"max=10"` // required on create only
	Name               string   `json:"name" binding:"required,max=80"`
	Paid               *bool    `json:"paid"`
	Tracked            *bool    `json:"tracked"`
	Accrual            string   `json:"accrual" binding:"omitempty,oneof=YEARLY MONTHLY NONE"`
	AnnualDays         *float64 `json:"annual_days"`
	CarryForwardMax    *float64 `json:"carry_forward_max"`
	HalfDayAllowed     *bool    `json:"half_day_allowed"`
	Gender             string   `json:"gender" binding:"omitempty,oneof=MALE FEMALE OTHER"`
	MaxConsecutiveDays *int     `json:"max_consecutive_days"`
	CountWeeklyOffs    *bool    `json:"count_weekly_offs"`
	Active             *bool    `json:"active"`
}

type TypeView struct {
	ID                 uuid.UUID `json:"id"`
	Code               string    `json:"code"`
	Name               string    `json:"name"`
	Paid               bool      `json:"paid"`
	Tracked            bool      `json:"tracked"`
	Accrual            string    `json:"accrual"`
	AnnualDays         float64   `json:"annual_days"`
	CarryForwardMax    float64   `json:"carry_forward_max"`
	HalfDayAllowed     bool      `json:"half_day_allowed"`
	Gender             *string   `json:"gender,omitempty"`
	MaxConsecutiveDays *int32    `json:"max_consecutive_days,omitempty"`
	CountWeeklyOffs    bool      `json:"count_weekly_offs"`
	Active             bool      `json:"active"`
}

func typeView(t db.LeaveType) TypeView {
	var g *string
	if t.Gender != nil {
		s := string(*t.Gender)
		g = &s
	}
	return TypeView{ID: t.ID, Code: t.Code, Name: t.Name, Paid: t.Paid, Tracked: t.Tracked, Accrual: string(t.Accrual), AnnualDays: t.AnnualDays,
		CarryForwardMax: t.CarryForwardMax, HalfDayAllowed: t.HalfDayAllowed, Gender: g, MaxConsecutiveDays: t.MaxConsecutiveDays,
		CountWeeklyOffs: t.CountWeeklyOffs, Active: t.Active}
}

func (in TypeInput) resolve(base *db.LeaveType) (db.CreateLeaveTypeParams, error) {
	v := map[string]string{}
	r := db.CreateLeaveTypeParams{Paid: true, Tracked: true, Accrual: db.LeaveAccrualYEARLY, HalfDayAllowed: true}
	if base != nil {
		r = db.CreateLeaveTypeParams{Code: base.Code, Paid: base.Paid, Tracked: base.Tracked, Accrual: base.Accrual, AnnualDays: base.AnnualDays,
			CarryForwardMax: base.CarryForwardMax, HalfDayAllowed: base.HalfDayAllowed, Gender: base.Gender,
			MaxConsecutiveDays: base.MaxConsecutiveDays, CountWeeklyOffs: base.CountWeeklyOffs}
	}
	if base == nil {
		r.Code = strings.ToUpper(strings.TrimSpace(in.Code))
		if !codeRe.MatchString(r.Code) {
			v["code"] = "1-10 characters: A-Z, 0-9, _ or -"
		}
	}
	r.Name = strings.TrimSpace(in.Name)
	if n := len([]rune(r.Name)); n < 1 || n > 80 {
		v["name"] = "must be 1-80 characters"
	}
	if in.Paid != nil {
		r.Paid = *in.Paid
	}
	if in.Tracked != nil {
		r.Tracked = *in.Tracked
	}
	if in.Accrual != "" {
		r.Accrual = db.LeaveAccrual(in.Accrual)
	}
	if in.AnnualDays != nil {
		r.AnnualDays = *in.AnnualDays
	}
	if in.CarryForwardMax != nil {
		r.CarryForwardMax = *in.CarryForwardMax
	}
	if in.HalfDayAllowed != nil {
		r.HalfDayAllowed = *in.HalfDayAllowed
	}
	if in.CountWeeklyOffs != nil {
		r.CountWeeklyOffs = *in.CountWeeklyOffs
	}
	if in.Gender != "" {
		g := db.Gender(in.Gender)
		r.Gender = &g
	}
	if in.MaxConsecutiveDays != nil {
		if *in.MaxConsecutiveDays < 1 {
			v["max_consecutive_days"] = "must be at least 1"
		} else {
			m := int32(*in.MaxConsecutiveDays)
			r.MaxConsecutiveDays = &m
		}
	}
	if r.AnnualDays < 0 || r.AnnualDays > 366 || r.CarryForwardMax < 0 {
		v["annual_days"] = "must be between 0 and 366 (carry-forward cannot be negative)"
	}
	if r.Accrual != db.LeaveAccrualNONE && (!r.Tracked || r.AnnualDays <= 0) {
		v["accrual"] = "a YEARLY or MONTHLY type must be tracked and have annual_days > 0"
	}
	if !r.Tracked && r.Accrual != db.LeaveAccrualNONE {
		v["tracked"] = "an untracked (unlimited) type cannot accrue"
	}
	if len(v) > 0 {
		return r, httpx.Validation(v)
	}
	return r, nil
}

func (s *Service) ListTypes(ctx context.Context, p middleware.Principal) (out []TypeView, err error) {
	err = s.run(ctx, p, "leave type", func(ctx context.Context, q *db.Queries) error {
		rows, e := q.ListLeaveTypes(ctx)
		for _, r := range rows {
			out = append(out, typeView(r))
		}
		return e
	})
	return out, err
}

func (s *Service) CreateType(ctx context.Context, p middleware.Principal, in TypeInput) (*TypeView, error) {
	cid, err := companyOf(p)
	if err != nil {
		return nil, err
	}
	r, err := in.resolve(nil)
	if err != nil {
		return nil, err
	}
	r.CompanyID = cid
	var out TypeView
	err = s.run(ctx, p, "leave type", func(ctx context.Context, q *db.Queries) error {
		t, e := q.CreateLeaveType(ctx, r)
		if e != nil {
			return e
		}
		out = typeView(t)
		return audit.Record(ctx, q, audit.Entry{CompanyID: &cid, Action: "LEAVE_TYPE_CREATED", EntityType: "leave_type", EntityID: t.ID.String(), New: out})
	})
	return &out, err
}

func (s *Service) UpdateType(ctx context.Context, p middleware.Principal, id uuid.UUID, in TypeInput) (*TypeView, error) {
	cid, err := companyOf(p)
	if err != nil {
		return nil, err
	}
	var out TypeView
	err = s.run(ctx, p, "leave type", func(ctx context.Context, q *db.Queries) error {
		before, e := q.GetLeaveType(ctx, id)
		if e != nil {
			return e
		}
		r, e := in.resolve(&before)
		if e != nil {
			return e
		}
		active := before.Active
		if in.Active != nil {
			active = *in.Active
		}
		t, e := q.UpdateLeaveType(ctx, db.UpdateLeaveTypeParams{ID: id, Name: r.Name, Paid: r.Paid, Tracked: r.Tracked, Accrual: r.Accrual,
			AnnualDays: r.AnnualDays, CarryForwardMax: r.CarryForwardMax, HalfDayAllowed: r.HalfDayAllowed, Gender: r.Gender,
			MaxConsecutiveDays: r.MaxConsecutiveDays, CountWeeklyOffs: r.CountWeeklyOffs, Active: active})
		if e != nil {
			return e
		}
		out = typeView(t)
		return audit.Record(ctx, q, audit.Entry{CompanyID: &cid, Action: "LEAVE_TYPE_UPDATED", EntityType: "leave_type", EntityID: id.String(),
			Previous: typeView(before), New: out})
	})
	return &out, err
}

// ---------------------------------------------------------------------------
// Holidays
// ---------------------------------------------------------------------------

type HolidayInput struct {
	Date       string     `json:"date" binding:"required"`
	Name       string     `json:"name" binding:"required,max=120"`
	Kind       string     `json:"kind" binding:"omitempty,oneof=PUBLIC OPTIONAL"`
	LocationID *uuid.UUID `json:"location_id"`
}

type HolidayView struct {
	ID         uuid.UUID  `json:"id"`
	Date       string     `json:"date"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind"`
	LocationID *uuid.UUID `json:"location_id,omitempty"`
	Location   *string    `json:"location,omitempty"`
}

func (s *Service) ListHolidays(ctx context.Context, p middleware.Principal, from, to time.Time) (out []HolidayView, err error) {
	err = s.run(ctx, p, "holiday", func(ctx context.Context, q *db.Queries) error {
		rows, e := q.ListHolidays(ctx, db.ListHolidaysParams{FromDate: from, ToDate: to})
		for _, r := range rows {
			out = append(out, HolidayView{ID: r.ID, Date: r.HolidayDate.Format(dateLayout), Name: r.Name, Kind: string(r.Kind), LocationID: r.LocationID, Location: r.LocationName})
		}
		return e
	})
	return out, err
}

func (s *Service) CreateHoliday(ctx context.Context, p middleware.Principal, in HolidayInput) (*HolidayView, error) {
	cid, err := companyOf(p)
	if err != nil {
		return nil, err
	}
	d, perr := time.Parse(dateLayout, in.Date)
	name := strings.TrimSpace(in.Name)
	v := map[string]string{}
	if perr != nil {
		v["date"] = "use YYYY-MM-DD"
	} else if d.Year() < 2000 || d.Year() > 2100 {
		v["date"] = "implausible year"
	}
	if name == "" {
		v["name"] = "required"
	}
	if len(v) > 0 {
		return nil, httpx.Validation(v)
	}
	kind := db.HolidayKindPUBLIC
	if in.Kind != "" {
		kind = db.HolidayKind(in.Kind)
	}
	var out HolidayView
	err = s.run(ctx, p, "holiday", func(ctx context.Context, q *db.Queries) error {
		h, e := q.CreateHoliday(ctx, db.CreateHolidayParams{CompanyID: cid, HolidayDate: d, Name: name, Kind: kind, LocationID: in.LocationID})
		if e != nil {
			return e
		}
		out = HolidayView{ID: h.ID, Date: h.HolidayDate.Format(dateLayout), Name: h.Name, Kind: string(h.Kind), LocationID: h.LocationID}
		return audit.Record(ctx, q, audit.Entry{CompanyID: &cid, Action: "HOLIDAY_CREATED", EntityType: "holiday", EntityID: h.ID.String(), New: out})
	})
	return &out, err
}

func (s *Service) DeleteHoliday(ctx context.Context, p middleware.Principal, id uuid.UUID) error {
	cid, err := companyOf(p)
	if err != nil {
		return err
	}
	return s.run(ctx, p, "holiday", func(ctx context.Context, q *db.Queries) error {
		h, e := q.DeleteHoliday(ctx, id)
		if e != nil {
			return e
		}
		return audit.Record(ctx, q, audit.Entry{CompanyID: &cid, Action: "HOLIDAY_DELETED", EntityType: "holiday", EntityID: id.String(),
			Previous: map[string]any{"date": h.HolidayDate.Format(dateLayout), "name": h.Name}})
	})
}

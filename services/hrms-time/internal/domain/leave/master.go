package leave

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

var codeRe = regexp.MustCompile(`^[A-Z0-9_-]{1,10}$`)

// TypeInput is the create/update payload of a leave type.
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

// TypeView is the API shape of a leave type.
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

func typeView(t Type) TypeView {
	return TypeView{ID: t.ID, Code: t.Code, Name: t.Name, Paid: t.Paid, Tracked: t.Tracked, Accrual: t.Accrual, AnnualDays: t.AnnualDays,
		CarryForwardMax: t.CarryForwardMax, HalfDayAllowed: t.HalfDayAllowed, Gender: t.Gender, MaxConsecutiveDays: t.MaxConsecutiveDays,
		CountWeeklyOffs: t.CountWeeklyOffs, Active: t.Active}
}

// resolve validates the payload and merges it over base (nil on create).
func (in TypeInput) resolve(base *Type) (TypeSpec, error) {
	v := map[string]string{}
	r := TypeSpec{Paid: true, Tracked: true, Accrual: AccrualYearly, HalfDayAllowed: true}
	if base != nil {
		r = base.TypeSpec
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
		r.Accrual = in.Accrual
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
		g := in.Gender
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
	if r.Accrual != AccrualNone && (!r.Tracked || r.AnnualDays <= 0) {
		v["accrual"] = "a YEARLY or MONTHLY type must be tracked and have annual_days > 0"
	}
	if !r.Tracked && r.Accrual != AccrualNone {
		v["tracked"] = "an untracked (unlimited) type cannot accrue"
	}
	if len(v) > 0 {
		return r, domerr.Validation(v)
	}
	return r, nil
}

// ListTypes returns the company's leave types.
func (s *Service) ListTypes(ctx context.Context, a domain.Actor) (out []TypeView, err error) {
	err = s.UoW.Do(ctx, a, "leave type", func(ctx context.Context, tx Tx) error {
		rows, e := tx.ListTypes(ctx)
		for _, r := range rows {
			out = append(out, typeView(r))
		}
		return e
	})
	return out, err
}

// CreateType adds a leave type.
func (s *Service) CreateType(ctx context.Context, a domain.Actor, in TypeInput) (*TypeView, error) {
	cid, err := companyOf(a)
	if err != nil {
		return nil, err
	}
	spec, err := in.resolve(nil)
	if err != nil {
		return nil, err
	}
	var out TypeView
	err = s.UoW.Do(ctx, a, "leave type", func(ctx context.Context, tx Tx) error {
		t, e := tx.CreateType(ctx, cid, spec)
		if e != nil {
			return e
		}
		out = typeView(t)
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &cid, Action: "LEAVE_TYPE_CREATED", EntityType: "leave_type", EntityID: t.ID.String(), New: out})
	})
	return &out, err
}

// UpdateType edits a leave type.
func (s *Service) UpdateType(ctx context.Context, a domain.Actor, id uuid.UUID, in TypeInput) (*TypeView, error) {
	cid, err := companyOf(a)
	if err != nil {
		return nil, err
	}
	var out TypeView
	err = s.UoW.Do(ctx, a, "leave type", func(ctx context.Context, tx Tx) error {
		before, e := tx.GetType(ctx, id)
		if e != nil {
			return e
		}
		spec, e := in.resolve(&before)
		if e != nil {
			return e
		}
		active := before.Active
		if in.Active != nil {
			active = *in.Active
		}
		t, e := tx.UpdateType(ctx, id, spec, active)
		if e != nil {
			return e
		}
		out = typeView(t)
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &cid, Action: "LEAVE_TYPE_UPDATED", EntityType: "leave_type", EntityID: id.String(),
			Previous: typeView(before), New: out})
	})
	return &out, err
}

// HolidayInput is the payload of a holiday.
type HolidayInput struct {
	Date       string     `json:"date" binding:"required"`
	Name       string     `json:"name" binding:"required,max=120"`
	Kind       string     `json:"kind" binding:"omitempty,oneof=PUBLIC OPTIONAL"`
	LocationID *uuid.UUID `json:"location_id"`
}

// HolidayView is the API shape of a holiday.
type HolidayView struct {
	ID         uuid.UUID  `json:"id"`
	Date       string     `json:"date"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind"`
	LocationID *uuid.UUID `json:"location_id,omitempty"`
	Location   *string    `json:"location,omitempty"`
}

// ListHolidays returns the holidays in [from, to].
func (s *Service) ListHolidays(ctx context.Context, a domain.Actor, from, to time.Time) (out []HolidayView, err error) {
	err = s.UoW.Do(ctx, a, "holiday", func(ctx context.Context, tx Tx) error {
		rows, e := tx.ListHolidays(ctx, from, to)
		for _, r := range rows {
			out = append(out, HolidayView{ID: r.ID, Date: r.Date.Format(DateLayout), Name: r.Name, Kind: r.Kind, LocationID: r.LocationID, Location: r.LocationName})
		}
		return e
	})
	return out, err
}

// CreateHoliday adds a calendar entry.
func (s *Service) CreateHoliday(ctx context.Context, a domain.Actor, in HolidayInput) (*HolidayView, error) {
	cid, err := companyOf(a)
	if err != nil {
		return nil, err
	}
	d, perr := time.Parse(DateLayout, in.Date)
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
		return nil, domerr.Validation(v)
	}
	kind := HolidayPublic
	if in.Kind != "" {
		kind = in.Kind
	}
	var out HolidayView
	err = s.UoW.Do(ctx, a, "holiday", func(ctx context.Context, tx Tx) error {
		h, e := tx.CreateHoliday(ctx, cid, d, name, kind, in.LocationID)
		if e != nil {
			return e
		}
		out = HolidayView{ID: h.ID, Date: h.Date.Format(DateLayout), Name: h.Name, Kind: h.Kind, LocationID: h.LocationID}
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &cid, Action: "HOLIDAY_CREATED", EntityType: "holiday", EntityID: h.ID.String(), New: out})
	})
	return &out, err
}

// DeleteHoliday removes a calendar entry.
func (s *Service) DeleteHoliday(ctx context.Context, a domain.Actor, id uuid.UUID) error {
	cid, err := companyOf(a)
	if err != nil {
		return err
	}
	return s.UoW.Do(ctx, a, "holiday", func(ctx context.Context, tx Tx) error {
		h, e := tx.DeleteHoliday(ctx, id)
		if e != nil {
			return e
		}
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &cid, Action: "HOLIDAY_DELETED", EntityType: "holiday", EntityID: id.String(),
			Previous: map[string]any{"date": h.Date.Format(DateLayout), "name": h.Name}})
	})
}

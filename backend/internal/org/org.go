// Package org manages the company-scoped masters: departments, designations,
// locations and shifts. Every statement runs under RLS for the caller's company.
package org

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/SandeepHemba/HRMS/backend/internal/audit"
	"github.com/SandeepHemba/HRMS/backend/internal/db"
	"github.com/SandeepHemba/HRMS/backend/internal/httpx"
	"github.com/SandeepHemba/HRMS/backend/internal/middleware"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/postgres"
)

type Service struct {
	DB *postgres.DB
}

var (
	codeRe   = regexp.MustCompile(`^[A-Z0-9_-]{1,20}$`)
	prefixRe = regexp.MustCompile(`^[A-Z0-9]{1,6}$`)
	hhmmRe   = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
)

func companyOf(p middleware.Principal) (uuid.UUID, error) {
	if p.CompanyID == nil {
		return uuid.Nil, httpx.Forbidden("a company context is required")
	}
	return *p.CompanyID, nil
}

func (s *Service) run(ctx context.Context, p middleware.Principal, what string, fn func(ctx context.Context, q *db.Queries) error) error {
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error { return fn(ctx, q) })
	return postgres.MapError(err, what)
}

func normCode(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

func validName(v map[string]string, field, s string) string {
	s = strings.TrimSpace(s)
	if n := len([]rune(s)); n < 1 || n > 120 {
		v[field] = "must be 1-120 characters"
	}
	return s
}

func validCode(v map[string]string, s string) string {
	s = normCode(s)
	if !codeRe.MatchString(s) {
		v["code"] = "1-20 characters: A-Z, 0-9, _ or -"
	}
	return s
}

func fail(v map[string]string) error {
	if len(v) > 0 {
		return httpx.Validation(v)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Departments
// ---------------------------------------------------------------------------

type DepartmentInput struct {
	Code     string     `json:"code" binding:"required,max=20"`
	Name     string     `json:"name" binding:"required,max=120"`
	ParentID *uuid.UUID `json:"parent_id"`
	Active   *bool      `json:"active"`
}

type DepartmentView struct {
	ID       uuid.UUID  `json:"id"`
	Code     string     `json:"code"`
	Name     string     `json:"name"`
	ParentID *uuid.UUID `json:"parent_id,omitempty"`
	Active   bool       `json:"active"`
}

func deptView(d db.Department) DepartmentView {
	return DepartmentView{ID: d.ID, Code: d.Code, Name: d.Name, ParentID: d.ParentID, Active: d.Active}
}

func (s *Service) ListDepartments(ctx context.Context, p middleware.Principal) (out []DepartmentView, err error) {
	err = s.run(ctx, p, "department", func(ctx context.Context, q *db.Queries) error {
		rows, e := q.ListDepartments(ctx)
		for _, r := range rows {
			out = append(out, deptView(r))
		}
		return e
	})
	return out, err
}

func (s *Service) CreateDepartment(ctx context.Context, p middleware.Principal, in DepartmentInput) (*DepartmentView, error) {
	cid, err := companyOf(p)
	if err != nil {
		return nil, err
	}
	v := map[string]string{}
	code, name := validCode(v, in.Code), validName(v, "name", in.Name)
	if err := fail(v); err != nil {
		return nil, err
	}
	var out DepartmentView
	err = s.run(ctx, p, "department", func(ctx context.Context, q *db.Queries) error {
		d, e := q.CreateDepartment(ctx, db.CreateDepartmentParams{CompanyID: cid, Code: code, Name: name, ParentID: in.ParentID})
		if e != nil {
			return e
		}
		out = deptView(d)
		return audit.Record(ctx, q, audit.Entry{CompanyID: &cid, Action: "DEPARTMENT_CREATED", EntityType: "department", EntityID: d.ID.String(), New: out})
	})
	return &out, err
}

func (s *Service) UpdateDepartment(ctx context.Context, p middleware.Principal, id uuid.UUID, in DepartmentInput) (*DepartmentView, error) {
	cid, err := companyOf(p)
	if err != nil {
		return nil, err
	}
	v := map[string]string{}
	name := validName(v, "name", in.Name)
	if in.ParentID != nil && *in.ParentID == id {
		v["parent_id"] = "a department cannot be its own parent"
	}
	if err := fail(v); err != nil {
		return nil, err
	}
	var out DepartmentView
	err = s.run(ctx, p, "department", func(ctx context.Context, q *db.Queries) error {
		before, e := q.GetDepartment(ctx, id)
		if e != nil {
			return e
		}
		// Reject parent cycles: walk up from the proposed parent.
		for cur, i := in.ParentID, 0; cur != nil; i++ {
			if *cur == id || i > 64 {
				return httpx.Validation(map[string]string{"parent_id": "would create a cycle"})
			}
			par, e := q.GetDepartment(ctx, *cur)
			if e != nil {
				return httpx.Validation(map[string]string{"parent_id": "unknown department"})
			}
			cur = par.ParentID
		}
		active := before.Active
		if in.Active != nil {
			active = *in.Active
		}
		d, e := q.UpdateDepartment(ctx, db.UpdateDepartmentParams{ID: id, Name: name, ParentID: in.ParentID, Active: active})
		if e != nil {
			return e
		}
		out = deptView(d)
		return audit.Record(ctx, q, audit.Entry{CompanyID: &cid, Action: "DEPARTMENT_UPDATED", EntityType: "department", EntityID: id.String(),
			Previous: deptView(before), New: out})
	})
	return &out, err
}

// ---------------------------------------------------------------------------
// Designations
// ---------------------------------------------------------------------------

type DesignationInput struct {
	Code     string `json:"code" binding:"required,max=20"`
	Name     string `json:"name" binding:"required,max=120"`
	IDPrefix string `json:"id_prefix" binding:"required,max=6"`
	Active   *bool  `json:"active"`
}

type DesignationView struct {
	ID       uuid.UUID `json:"id"`
	Code     string    `json:"code"`
	Name     string    `json:"name"`
	IDPrefix string    `json:"id_prefix"`
	Active   bool      `json:"active"`
}

func desigView(d db.Designation) DesignationView {
	return DesignationView{ID: d.ID, Code: d.Code, Name: d.Name, IDPrefix: d.IDPrefix, Active: d.Active}
}

func validPrefix(v map[string]string, s string) string {
	s = normCode(s)
	if !prefixRe.MatchString(s) {
		v["id_prefix"] = "1-6 characters: A-Z or 0-9"
	}
	return s
}

func (s *Service) ListDesignations(ctx context.Context, p middleware.Principal) (out []DesignationView, err error) {
	err = s.run(ctx, p, "designation", func(ctx context.Context, q *db.Queries) error {
		rows, e := q.ListDesignations(ctx)
		for _, r := range rows {
			out = append(out, desigView(r))
		}
		return e
	})
	return out, err
}

func (s *Service) CreateDesignation(ctx context.Context, p middleware.Principal, in DesignationInput) (*DesignationView, error) {
	cid, err := companyOf(p)
	if err != nil {
		return nil, err
	}
	v := map[string]string{}
	code, name, prefix := validCode(v, in.Code), validName(v, "name", in.Name), validPrefix(v, in.IDPrefix)
	if err := fail(v); err != nil {
		return nil, err
	}
	var out DesignationView
	err = s.run(ctx, p, "designation", func(ctx context.Context, q *db.Queries) error {
		d, e := q.CreateDesignation(ctx, db.CreateDesignationParams{CompanyID: cid, Code: code, Name: name, IDPrefix: prefix})
		if e != nil {
			return e
		}
		out = desigView(d)
		return audit.Record(ctx, q, audit.Entry{CompanyID: &cid, Action: "DESIGNATION_CREATED", EntityType: "designation", EntityID: d.ID.String(), New: out})
	})
	return &out, err
}

func (s *Service) UpdateDesignation(ctx context.Context, p middleware.Principal, id uuid.UUID, in DesignationInput) (*DesignationView, error) {
	cid, err := companyOf(p)
	if err != nil {
		return nil, err
	}
	v := map[string]string{}
	name, prefix := validName(v, "name", in.Name), validPrefix(v, in.IDPrefix)
	if err := fail(v); err != nil {
		return nil, err
	}
	var out DesignationView
	err = s.run(ctx, p, "designation", func(ctx context.Context, q *db.Queries) error {
		before, e := q.GetDesignation(ctx, id)
		if e != nil {
			return e
		}
		active := before.Active
		if in.Active != nil {
			active = *in.Active
		}
		d, e := q.UpdateDesignation(ctx, db.UpdateDesignationParams{ID: id, Name: name, IDPrefix: prefix, Active: active})
		if e != nil {
			return e
		}
		out = desigView(d)
		return audit.Record(ctx, q, audit.Entry{CompanyID: &cid, Action: "DESIGNATION_UPDATED", EntityType: "designation", EntityID: id.String(),
			Previous: desigView(before), New: out})
	})
	return &out, err
}

// ---------------------------------------------------------------------------
// Locations
// ---------------------------------------------------------------------------

type LocationInput struct {
	Code       string `json:"code" binding:"required,max=20"`
	Name       string `json:"name" binding:"required,max=120"`
	Address    string `json:"address" binding:"max=500"`
	CaptureGPS bool   `json:"capture_gps"`
	Active     *bool  `json:"active"`
}

type LocationView struct {
	ID         uuid.UUID `json:"id"`
	Code       string    `json:"code"`
	Name       string    `json:"name"`
	Address    string    `json:"address"`
	CaptureGPS bool      `json:"capture_gps"`
	Active     bool      `json:"active"`
}

func locView(l db.Location) LocationView {
	return LocationView{ID: l.ID, Code: l.Code, Name: l.Name, Address: l.Address, CaptureGPS: l.CaptureGps, Active: l.Active}
}

func (s *Service) ListLocations(ctx context.Context, p middleware.Principal) (out []LocationView, err error) {
	err = s.run(ctx, p, "location", func(ctx context.Context, q *db.Queries) error {
		rows, e := q.ListLocations(ctx)
		for _, r := range rows {
			out = append(out, locView(r))
		}
		return e
	})
	return out, err
}

func (s *Service) CreateLocation(ctx context.Context, p middleware.Principal, in LocationInput) (*LocationView, error) {
	cid, err := companyOf(p)
	if err != nil {
		return nil, err
	}
	v := map[string]string{}
	code, name := validCode(v, in.Code), validName(v, "name", in.Name)
	if err := fail(v); err != nil {
		return nil, err
	}
	var out LocationView
	err = s.run(ctx, p, "location", func(ctx context.Context, q *db.Queries) error {
		l, e := q.CreateLocation(ctx, db.CreateLocationParams{CompanyID: cid, Code: code, Name: name, Address: strings.TrimSpace(in.Address), CaptureGps: in.CaptureGPS})
		if e != nil {
			return e
		}
		out = locView(l)
		return audit.Record(ctx, q, audit.Entry{CompanyID: &cid, Action: "LOCATION_CREATED", EntityType: "location", EntityID: l.ID.String(), New: out})
	})
	return &out, err
}

func (s *Service) UpdateLocation(ctx context.Context, p middleware.Principal, id uuid.UUID, in LocationInput) (*LocationView, error) {
	cid, err := companyOf(p)
	if err != nil {
		return nil, err
	}
	v := map[string]string{}
	name := validName(v, "name", in.Name)
	if err := fail(v); err != nil {
		return nil, err
	}
	var out LocationView
	err = s.run(ctx, p, "location", func(ctx context.Context, q *db.Queries) error {
		before, e := q.GetLocation(ctx, id)
		if e != nil {
			return e
		}
		active := before.Active
		if in.Active != nil {
			active = *in.Active
		}
		l, e := q.UpdateLocation(ctx, db.UpdateLocationParams{ID: id, Name: name, Address: strings.TrimSpace(in.Address), CaptureGps: in.CaptureGPS, Active: active})
		if e != nil {
			return e
		}
		out = locView(l)
		return audit.Record(ctx, q, audit.Entry{CompanyID: &cid, Action: "LOCATION_UPDATED", EntityType: "location", EntityID: id.String(),
			Previous: locView(before), New: out})
	})
	return &out, err
}

// ---------------------------------------------------------------------------
// Shifts
// ---------------------------------------------------------------------------

type ShiftInput struct {
	Code       string `json:"code" binding:"required,max=20"`
	Name       string `json:"name" binding:"required,max=120"`
	StartTime  string `json:"start_time" binding:"required"` // HH:MM, company local time
	EndTime    string `json:"end_time" binding:"required"`
	GraceInMin *int   `json:"grace_in_min"`
	HalfDayMin *int   `json:"half_day_min"`
	FullDayMin *int   `json:"full_day_min"`
	WeeklyOff  []int  `json:"weekly_off"` // 0=Sunday .. 6=Saturday; omitted => [0]
	Active     *bool  `json:"active"`
}

type ShiftView struct {
	ID          uuid.UUID `json:"id"`
	Code        string    `json:"code"`
	Name        string    `json:"name"`
	StartTime   string    `json:"start_time"`
	EndTime     string    `json:"end_time"`
	IsOvernight bool      `json:"is_overnight"`
	GraceInMin  int       `json:"grace_in_min"`
	HalfDayMin  int       `json:"half_day_min"`
	FullDayMin  int       `json:"full_day_min"`
	WeeklyOff   []int     `json:"weekly_off"`
	Active      bool      `json:"active"`
}

// ClockMinutes returns minutes since midnight of a pgtype.Time.
func ClockMinutes(t pgtype.Time) int {
	return int(t.Microseconds / int64(time.Minute/time.Microsecond))
}

func fmtClock(t pgtype.Time) string {
	m := ClockMinutes(t)
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}

func parseClock(s string) (pgtype.Time, bool) {
	if !hhmmRe.MatchString(s) {
		return pgtype.Time{}, false
	}
	var h, m int
	fmt.Sscanf(s, "%d:%d", &h, &m)
	return pgtype.Time{Microseconds: int64(h*60+m) * int64(time.Minute/time.Microsecond), Valid: true}, true
}

func shiftView(s db.Shift) ShiftView {
	off := make([]int, len(s.WeeklyOff))
	for i, d := range s.WeeklyOff {
		off[i] = int(d)
	}
	return ShiftView{ID: s.ID, Code: s.Code, Name: s.Name, StartTime: fmtClock(s.StartTime), EndTime: fmtClock(s.EndTime),
		IsOvernight: s.IsOvernight != nil && *s.IsOvernight, GraceInMin: int(s.GraceInMin), HalfDayMin: int(s.HalfDayMin),
		FullDayMin: int(s.FullDayMin), WeeklyOff: off, Active: s.Active}
}

func (in ShiftInput) normalise(v map[string]string, keep *db.Shift) (start, end pgtype.Time, grace, half, full int32, off []int16) {
	var ok bool
	if start, ok = parseClock(in.StartTime); !ok {
		v["start_time"] = "use HH:MM (24-hour)"
	}
	if end, ok = parseClock(in.EndTime); !ok {
		v["end_time"] = "use HH:MM (24-hour)"
	}
	if ok && start == end {
		v["end_time"] = "must differ from start_time"
	}
	grace, half, full = 10, 240, 480
	if keep != nil {
		grace, half, full = keep.GraceInMin, keep.HalfDayMin, keep.FullDayMin
	}
	if in.GraceInMin != nil {
		grace = int32(*in.GraceInMin)
	}
	if in.HalfDayMin != nil {
		half = int32(*in.HalfDayMin)
	}
	if in.FullDayMin != nil {
		full = int32(*in.FullDayMin)
	}
	if grace < 0 || grace > 180 {
		v["grace_in_min"] = "0-180"
	}
	if half < 1 || half > 1440 {
		v["half_day_min"] = "1-1440"
	}
	if full < half || full > 1440 {
		v["full_day_min"] = "must be >= half_day_min and <= 1440"
	}
	off = []int16{0}
	if keep != nil {
		off = keep.WeeklyOff
	}
	if in.WeeklyOff != nil {
		off = off[:0]
		seen := map[int]bool{}
		for _, d := range in.WeeklyOff {
			if d < 0 || d > 6 {
				v["weekly_off"] = "days must be 0 (Sunday) to 6 (Saturday)"
				break
			}
			if !seen[d] {
				seen[d] = true
				off = append(off, int16(d))
			}
		}
	}
	return
}

func (s *Service) ListShifts(ctx context.Context, p middleware.Principal) (out []ShiftView, err error) {
	err = s.run(ctx, p, "shift", func(ctx context.Context, q *db.Queries) error {
		rows, e := q.ListShifts(ctx)
		for _, r := range rows {
			out = append(out, shiftView(r))
		}
		return e
	})
	return out, err
}

func (s *Service) CreateShift(ctx context.Context, p middleware.Principal, in ShiftInput) (*ShiftView, error) {
	cid, err := companyOf(p)
	if err != nil {
		return nil, err
	}
	v := map[string]string{}
	code, name := validCode(v, in.Code), validName(v, "name", in.Name)
	st, en, g, h, f, off := in.normalise(v, nil)
	if err := fail(v); err != nil {
		return nil, err
	}
	var out ShiftView
	err = s.run(ctx, p, "shift", func(ctx context.Context, q *db.Queries) error {
		r, e := q.CreateShift(ctx, db.CreateShiftParams{CompanyID: cid, Code: code, Name: name, StartTime: st, EndTime: en,
			GraceInMin: g, HalfDayMin: h, FullDayMin: f, WeeklyOff: off})
		if e != nil {
			return e
		}
		out = shiftView(r)
		return audit.Record(ctx, q, audit.Entry{CompanyID: &cid, Action: "SHIFT_CREATED", EntityType: "shift", EntityID: r.ID.String(), New: out})
	})
	return &out, err
}

func (s *Service) UpdateShift(ctx context.Context, p middleware.Principal, id uuid.UUID, in ShiftInput) (*ShiftView, error) {
	cid, err := companyOf(p)
	if err != nil {
		return nil, err
	}
	var out ShiftView
	err = s.run(ctx, p, "shift", func(ctx context.Context, q *db.Queries) error {
		before, e := q.GetShift(ctx, id)
		if e != nil {
			return e
		}
		v := map[string]string{}
		name := validName(v, "name", in.Name)
		st, en, g, h, f, off := in.normalise(v, &before)
		if err := fail(v); err != nil {
			return err
		}
		active := before.Active
		if in.Active != nil {
			active = *in.Active
		}
		r, e := q.UpdateShift(ctx, db.UpdateShiftParams{ID: id, Name: name, StartTime: st, EndTime: en, GraceInMin: g, HalfDayMin: h, FullDayMin: f, WeeklyOff: off, Active: active})
		if e != nil {
			return e
		}
		out = shiftView(r)
		return audit.Record(ctx, q, audit.Entry{CompanyID: &cid, Action: "SHIFT_UPDATED", EntityType: "shift", EntityID: id.String(),
			Previous: shiftView(before), New: out})
	})
	return &out, err
}

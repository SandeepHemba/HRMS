package org

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

func TestValidators(t *testing.T) {
	v := map[string]string{}
	if got := validCode(v, " ab-1 "); got != "AB-1" || len(v) != 0 {
		t.Fatalf("code %q %v", got, v)
	}
	validCode(v, "bad code!")
	validPrefix(v, "TOOLONGPREFIX")
	validName(v, "name", "   ")
	for _, k := range []string{"code", "id_prefix", "name"} {
		if v[k] == "" {
			t.Errorf("expected error for %s", k)
		}
	}
}

func TestShiftNormaliseDefaultsAndRanges(t *testing.T) {
	v := map[string]string{}
	s := ShiftInput{StartTime: "09:00", EndTime: "18:00"}.normalise(v, nil)
	if len(v) != 0 || s.Grace != 10 || s.Half != 240 || s.Full != 480 || len(s.WeeklyOff) != 1 || s.WeeklyOff[0] != 0 {
		t.Fatalf("defaults wrong: %+v %v", s, v)
	}
	v = map[string]string{}
	bad, big := 500, 2000
	ShiftInput{StartTime: "9:00", EndTime: "25:00", GraceInMin: &bad, FullDayMin: &big, WeeklyOff: []int{7}}.normalise(v, nil)
	for _, k := range []string{"start_time", "end_time", "grace_in_min", "full_day_min", "weekly_off"} {
		if v[k] == "" {
			t.Errorf("expected error for %s: %v", k, v)
		}
	}
	v = map[string]string{}
	ShiftInput{StartTime: "08:00", EndTime: "08:00"}.normalise(v, nil)
	if v["end_time"] == "" {
		t.Error("equal times must be rejected")
	}
}

func TestShiftNormaliseKeepsAndDedupes(t *testing.T) {
	keep := &Shift{GraceInMin: 5, HalfDayMin: 200, FullDayMin: 400, WeeklyOff: []int{6}}
	v := map[string]string{}
	s := ShiftInput{StartTime: "22:00", EndTime: "06:00"}.normalise(v, keep)
	if s.Grace != 5 || s.Half != 200 || s.Full != 400 || s.WeeklyOff[0] != 6 {
		t.Fatalf("keep not applied: %+v", s)
	}
	s = ShiftInput{StartTime: "22:00", EndTime: "06:00", WeeklyOff: []int{0, 0, 6}}.normalise(v, keep)
	if len(s.WeeklyOff) != 2 {
		t.Fatalf("dedupe failed: %v", s.WeeklyOff)
	}
}

// ---- fake unit of work --------------------------------------------------------

type fakeTx struct {
	Tx
	depts   map[uuid.UUID]Department
	audited []domain.AuditEntry
}

func (f *fakeTx) GetDepartment(_ context.Context, id uuid.UUID) (Department, error) {
	d, ok := f.depts[id]
	if !ok {
		return Department{}, errors.New("no rows")
	}
	return d, nil
}
func (f *fakeTx) UpdateDepartment(_ context.Context, id uuid.UUID, name string, p *uuid.UUID, a bool) (Department, error) {
	d := Department{ID: id, Name: name, ParentID: p, Active: a}
	f.depts[id] = d
	return d, nil
}
func (f *fakeTx) Audit(_ context.Context, e domain.AuditEntry) error {
	f.audited = append(f.audited, e)
	return nil
}

type fakeUoW struct{ tx *fakeTx }

func (u fakeUoW) Do(ctx context.Context, _ domain.Actor, _ string, fn func(context.Context, Tx) error) error {
	return fn(ctx, u.tx)
}

func actor() domain.Actor {
	c := uuid.New()
	return domain.Actor{UserID: uuid.New(), CompanyID: &c, Role: "COMPANY_ADMIN"}
}

func TestCompanyRequired(t *testing.T) {
	s := &Service{UoW: fakeUoW{&fakeTx{}}}
	_, err := s.CreateDepartment(context.Background(), domain.Actor{}, DepartmentInput{Code: "A", Name: "B"})
	if !errors.Is(err, domerr.ErrForbidden) {
		t.Fatalf("want forbidden, got %v", err)
	}
}

func TestDepartmentCycleAndSelfParent(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	tx := &fakeTx{depts: map[uuid.UUID]Department{a: {ID: a, Name: "A", Active: true}, b: {ID: b, Name: "B", ParentID: &a, Active: true}}}
	s := &Service{UoW: fakeUoW{tx}}
	ctx := context.Background()

	if _, err := s.UpdateDepartment(ctx, actor(), a, DepartmentInput{Name: "A", ParentID: &a}); !errors.Is(err, domerr.ErrValidation) {
		t.Fatalf("self parent: %v", err)
	}
	// a -> parent b, but b's parent is a: cycle
	_, err := s.UpdateDepartment(ctx, actor(), a, DepartmentInput{Name: "A", ParentID: &b})
	de, ok := domerr.As(err)
	if !ok || de.Details["parent_id"] != "would create a cycle" {
		t.Fatalf("cycle not detected: %v", err)
	}
	unknown := uuid.New()
	_, err = s.UpdateDepartment(ctx, actor(), b, DepartmentInput{Name: "B", ParentID: &unknown})
	if de, _ := domerr.As(err); de == nil || de.Details["parent_id"] != "unknown department" {
		t.Fatalf("unknown parent: %v", err)
	}
	if len(tx.audited) != 0 {
		t.Fatal("failed updates must not audit")
	}
	if _, err := s.UpdateDepartment(ctx, actor(), b, DepartmentInput{Name: "B2"}); err != nil || len(tx.audited) != 1 || tx.audited[0].Action != "DEPARTMENT_UPDATED" {
		t.Fatalf("happy path: %v %v", err, tx.audited)
	}
}

func TestProjectNormalise(t *testing.T) {
	v := map[string]string{}
	sp := ProjectInput{Name: "  Alpha Tower ", ClientName: " Acme ", StartDate: "2026-01-01", EndDate: "2026-12-31"}.normalise(v, "")
	if len(v) != 0 || sp.Name != "Alpha Tower" || sp.ClientName != "Acme" || sp.Status != ProjectActive || sp.Start == nil || sp.End == nil {
		t.Fatalf("valid project rejected or not trimmed: %v %+v", v, sp)
	}
	// An update keeps the stored status unless one is sent.
	if got := (ProjectInput{Name: "x"}).normalise(map[string]string{}, "ON_HOLD").Status; got != "ON_HOLD" {
		t.Fatalf("stored status lost: %s", got)
	}
	if got := (ProjectInput{Name: "x", Status: "COMPLETED"}).normalise(map[string]string{}, "ON_HOLD").Status; got != "COMPLETED" {
		t.Fatalf("sent status ignored: %s", got)
	}
	for name, in := range map[string]ProjectInput{
		"end before start":  {Name: "x", StartDate: "2026-05-01", EndDate: "2026-04-01"},
		"bad start":         {Name: "x", StartDate: "2026-13-45"},
		"year out of range": {Name: "x", EndDate: "1999-01-01"},
		"blank name":        {Name: "  "},
		"long client":       {Name: "x", ClientName: strings.Repeat("c", 121)},
	} {
		v := map[string]string{}
		in.normalise(v, "")
		if len(v) == 0 {
			t.Errorf("%s: expected a validation error", name)
		}
	}
}

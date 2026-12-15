package org

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// Service implements the master-data use cases on top of a UnitOfWork.
type Service struct {
	UoW UnitOfWork
}

func companyOf(a domain.Actor) (uuid.UUID, error) {
	if a.CompanyID == nil {
		return uuid.Nil, ErrCompanyRequired()
	}
	return *a.CompanyID, nil
}

func activeOr(cur bool, in *bool) bool {
	if in != nil {
		return *in
	}
	return cur
}

func list[T any](ctx context.Context, s *Service, a domain.Actor, what string, f func(context.Context, Tx) ([]T, error)) (out []T, err error) {
	err = s.UoW.Do(ctx, a, what, func(ctx context.Context, tx Tx) error {
		rows, e := f(ctx, tx)
		out = rows
		return e
	})
	return out, err
}

// ---- Departments -----------------------------------------------------------

func (s *Service) ListDepartments(ctx context.Context, a domain.Actor) ([]Department, error) {
	return list(ctx, s, a, "department", func(ctx context.Context, tx Tx) ([]Department, error) { return tx.ListDepartments(ctx) })
}

func (s *Service) CreateDepartment(ctx context.Context, a domain.Actor, in DepartmentInput) (*Department, error) {
	cid, err := companyOf(a)
	if err != nil {
		return nil, err
	}
	v := map[string]string{}
	code, name := validCode(v, in.Code), validName(v, "name", in.Name)
	if err := fail(v); err != nil {
		return nil, err
	}
	var out Department
	err = s.UoW.Do(ctx, a, "department", func(ctx context.Context, tx Tx) error {
		d, e := tx.CreateDepartment(ctx, cid, code, name, in.ParentID)
		if e != nil {
			return e
		}
		out = d
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &cid, Action: "DEPARTMENT_CREATED", EntityType: "department", EntityID: d.ID.String(), New: out})
	})
	return &out, err
}

func (s *Service) UpdateDepartment(ctx context.Context, a domain.Actor, id uuid.UUID, in DepartmentInput) (*Department, error) {
	cid, err := companyOf(a)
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
	var out Department
	err = s.UoW.Do(ctx, a, "department", func(ctx context.Context, tx Tx) error {
		before, e := tx.GetDepartment(ctx, id)
		if e != nil {
			return e
		}
		// Reject parent cycles: walk up from the proposed parent.
		for cur, i := in.ParentID, 0; cur != nil; i++ {
			if *cur == id || i > 64 {
				return ErrParentCycle()
			}
			par, e := tx.GetDepartment(ctx, *cur)
			if e != nil {
				return ErrUnknownParent()
			}
			cur = par.ParentID
		}
		d, e := tx.UpdateDepartment(ctx, id, name, in.ParentID, activeOr(before.Active, in.Active))
		if e != nil {
			return e
		}
		out = d
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &cid, Action: "DEPARTMENT_UPDATED", EntityType: "department", EntityID: id.String(), Previous: before, New: out})
	})
	return &out, err
}

// ---- Designations ----------------------------------------------------------

func (s *Service) ListDesignations(ctx context.Context, a domain.Actor) ([]Designation, error) {
	return list(ctx, s, a, "designation", func(ctx context.Context, tx Tx) ([]Designation, error) { return tx.ListDesignations(ctx) })
}

func (s *Service) CreateDesignation(ctx context.Context, a domain.Actor, in DesignationInput) (*Designation, error) {
	cid, err := companyOf(a)
	if err != nil {
		return nil, err
	}
	v := map[string]string{}
	code, name, prefix := validCode(v, in.Code), validName(v, "name", in.Name), validPrefix(v, in.IDPrefix)
	if err := fail(v); err != nil {
		return nil, err
	}
	var out Designation
	err = s.UoW.Do(ctx, a, "designation", func(ctx context.Context, tx Tx) error {
		d, e := tx.CreateDesignation(ctx, cid, code, name, prefix)
		if e != nil {
			return e
		}
		out = d
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &cid, Action: "DESIGNATION_CREATED", EntityType: "designation", EntityID: d.ID.String(), New: out})
	})
	return &out, err
}

func (s *Service) UpdateDesignation(ctx context.Context, a domain.Actor, id uuid.UUID, in DesignationInput) (*Designation, error) {
	cid, err := companyOf(a)
	if err != nil {
		return nil, err
	}
	v := map[string]string{}
	name, prefix := validName(v, "name", in.Name), validPrefix(v, in.IDPrefix)
	if err := fail(v); err != nil {
		return nil, err
	}
	var out Designation
	err = s.UoW.Do(ctx, a, "designation", func(ctx context.Context, tx Tx) error {
		before, e := tx.GetDesignation(ctx, id)
		if e != nil {
			return e
		}
		d, e := tx.UpdateDesignation(ctx, id, name, prefix, activeOr(before.Active, in.Active))
		if e != nil {
			return e
		}
		out = d
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &cid, Action: "DESIGNATION_UPDATED", EntityType: "designation", EntityID: id.String(), Previous: before, New: out})
	})
	return &out, err
}

// ---- Locations -------------------------------------------------------------

func (s *Service) ListLocations(ctx context.Context, a domain.Actor) ([]Location, error) {
	return list(ctx, s, a, "location", func(ctx context.Context, tx Tx) ([]Location, error) { return tx.ListLocations(ctx) })
}

func (s *Service) CreateLocation(ctx context.Context, a domain.Actor, in LocationInput) (*Location, error) {
	cid, err := companyOf(a)
	if err != nil {
		return nil, err
	}
	v := map[string]string{}
	code, name := validCode(v, in.Code), validName(v, "name", in.Name)
	if err := fail(v); err != nil {
		return nil, err
	}
	var out Location
	err = s.UoW.Do(ctx, a, "location", func(ctx context.Context, tx Tx) error {
		l, e := tx.CreateLocation(ctx, cid, code, name, strings.TrimSpace(in.Address), in.CaptureGPS)
		if e != nil {
			return e
		}
		out = l
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &cid, Action: "LOCATION_CREATED", EntityType: "location", EntityID: l.ID.String(), New: out})
	})
	return &out, err
}

func (s *Service) UpdateLocation(ctx context.Context, a domain.Actor, id uuid.UUID, in LocationInput) (*Location, error) {
	cid, err := companyOf(a)
	if err != nil {
		return nil, err
	}
	v := map[string]string{}
	name := validName(v, "name", in.Name)
	if err := fail(v); err != nil {
		return nil, err
	}
	var out Location
	err = s.UoW.Do(ctx, a, "location", func(ctx context.Context, tx Tx) error {
		before, e := tx.GetLocation(ctx, id)
		if e != nil {
			return e
		}
		l, e := tx.UpdateLocation(ctx, id, name, strings.TrimSpace(in.Address), in.CaptureGPS, activeOr(before.Active, in.Active))
		if e != nil {
			return e
		}
		out = l
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &cid, Action: "LOCATION_UPDATED", EntityType: "location", EntityID: id.String(), Previous: before, New: out})
	})
	return &out, err
}

// ---- Shifts ----------------------------------------------------------------

func (s *Service) ListShifts(ctx context.Context, a domain.Actor) ([]Shift, error) {
	return list(ctx, s, a, "shift", func(ctx context.Context, tx Tx) ([]Shift, error) { return tx.ListShifts(ctx) })
}

func (s *Service) CreateShift(ctx context.Context, a domain.Actor, in ShiftInput) (*Shift, error) {
	cid, err := companyOf(a)
	if err != nil {
		return nil, err
	}
	v := map[string]string{}
	code, name := validCode(v, in.Code), validName(v, "name", in.Name)
	spec := in.normalise(v, nil)
	if err := fail(v); err != nil {
		return nil, err
	}
	var out Shift
	err = s.UoW.Do(ctx, a, "shift", func(ctx context.Context, tx Tx) error {
		r, e := tx.CreateShift(ctx, cid, code, name, spec)
		if e != nil {
			return e
		}
		out = r
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &cid, Action: "SHIFT_CREATED", EntityType: "shift", EntityID: r.ID.String(), New: out})
	})
	return &out, err
}

func (s *Service) UpdateShift(ctx context.Context, a domain.Actor, id uuid.UUID, in ShiftInput) (*Shift, error) {
	cid, err := companyOf(a)
	if err != nil {
		return nil, err
	}
	var out Shift
	err = s.UoW.Do(ctx, a, "shift", func(ctx context.Context, tx Tx) error {
		before, e := tx.GetShift(ctx, id)
		if e != nil {
			return e
		}
		v := map[string]string{}
		name := validName(v, "name", in.Name)
		spec := in.normalise(v, &before)
		if err := fail(v); err != nil {
			return err
		}
		r, e := tx.UpdateShift(ctx, id, name, spec, activeOr(before.Active, in.Active))
		if e != nil {
			return e
		}
		out = r
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &cid, Action: "SHIFT_UPDATED", EntityType: "shift", EntityID: id.String(), Previous: before, New: out})
	})
	return &out, err
}

// ---- Projects --------------------------------------------------------------

func (s *Service) ListProjects(ctx context.Context, a domain.Actor) ([]Project, error) {
	return list(ctx, s, a, "project", func(ctx context.Context, tx Tx) ([]Project, error) { return tx.ListProjects(ctx) })
}

// checkProjectLocation rejects an unknown or inactive location.
func checkProjectLocation(ctx context.Context, tx Tx, sp ProjectSpec) error {
	if sp.LocationID == nil {
		return nil
	}
	if l, e := tx.GetLocation(ctx, *sp.LocationID); e != nil || !l.Active {
		return domerr.Validation(map[string]string{"location_id": "unknown or inactive location"})
	}
	return nil
}

func (s *Service) CreateProject(ctx context.Context, a domain.Actor, in ProjectInput) (*Project, error) {
	cid, err := companyOf(a)
	if err != nil {
		return nil, err
	}
	v := map[string]string{}
	code := validCode(v, in.Code)
	sp := in.normalise(v, "")
	if err := fail(v); err != nil {
		return nil, err
	}
	var out Project
	err = s.UoW.Do(ctx, a, "project", func(ctx context.Context, tx Tx) error {
		if e := checkProjectLocation(ctx, tx, sp); e != nil {
			return e
		}
		p, e := tx.CreateProject(ctx, cid, code, sp)
		if e != nil {
			return e
		}
		out = p
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &cid, Action: "PROJECT_CREATED", EntityType: "project", EntityID: p.ID.String(), New: out})
	})
	return &out, err
}

func (s *Service) UpdateProject(ctx context.Context, a domain.Actor, id uuid.UUID, in ProjectInput) (*Project, error) {
	cid, err := companyOf(a)
	if err != nil {
		return nil, err
	}
	var out Project
	err = s.UoW.Do(ctx, a, "project", func(ctx context.Context, tx Tx) error {
		before, e := tx.GetProject(ctx, id)
		if e != nil {
			return e
		}
		v := map[string]string{}
		sp := in.normalise(v, before.Status)
		if err := fail(v); err != nil {
			return err
		}
		if e := checkProjectLocation(ctx, tx, sp); e != nil {
			return e
		}
		p, e := tx.UpdateProject(ctx, id, sp)
		if e != nil {
			return e
		}
		out = p
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &cid, Action: "PROJECT_UPDATED", EntityType: "project", EntityID: id.String(), Previous: before, New: out})
	})
	return &out, err
}

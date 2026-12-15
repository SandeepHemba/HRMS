package org

import (
	"context"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
)

// Tx is the set of persistence operations available inside one tenant-scoped,
// atomic unit of work. Audit entries written through it commit with the change.
type Tx interface {
	ListDepartments(ctx context.Context) ([]Department, error)
	GetDepartment(ctx context.Context, id uuid.UUID) (Department, error)
	CreateDepartment(ctx context.Context, companyID uuid.UUID, code, name string, parent *uuid.UUID) (Department, error)
	UpdateDepartment(ctx context.Context, id uuid.UUID, name string, parent *uuid.UUID, active bool) (Department, error)

	ListDesignations(ctx context.Context) ([]Designation, error)
	GetDesignation(ctx context.Context, id uuid.UUID) (Designation, error)
	CreateDesignation(ctx context.Context, companyID uuid.UUID, code, name, prefix string) (Designation, error)
	UpdateDesignation(ctx context.Context, id uuid.UUID, name, prefix string, active bool) (Designation, error)

	ListLocations(ctx context.Context) ([]Location, error)
	GetLocation(ctx context.Context, id uuid.UUID) (Location, error)
	CreateLocation(ctx context.Context, companyID uuid.UUID, code, name, address string, gps bool) (Location, error)
	UpdateLocation(ctx context.Context, id uuid.UUID, name, address string, gps, active bool) (Location, error)

	ListProjects(ctx context.Context) ([]Project, error)
	GetProject(ctx context.Context, id uuid.UUID) (Project, error)
	CreateProject(ctx context.Context, companyID uuid.UUID, code string, spec ProjectSpec) (Project, error)
	UpdateProject(ctx context.Context, id uuid.UUID, spec ProjectSpec) (Project, error)

	ListShifts(ctx context.Context) ([]Shift, error)
	GetShift(ctx context.Context, id uuid.UUID) (Shift, error)
	CreateShift(ctx context.Context, companyID uuid.UUID, code, name string, spec ShiftSpec) (Shift, error)
	UpdateShift(ctx context.Context, id uuid.UUID, name string, spec ShiftSpec, active bool) (Shift, error)

	Audit(ctx context.Context, e domain.AuditEntry) error
}

// UnitOfWork runs fn in one transaction scoped (RLS) to the actor's tenant. what names
// the entity for storage-error messages ("department", "shift"). An error returned
// by fn rolls the transaction back and is returned as a typed domain error.
type UnitOfWork interface {
	Do(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx Tx) error) error
}

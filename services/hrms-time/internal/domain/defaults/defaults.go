// Package defaults is the domain rule that gives every newly approved company its
// standard leave types. It reacts to company approval and also sweeps periodically, so a
// missed event or a company approved before this service existed is repaired. It knows
// nothing about SQL, NATS or HTTP.
package defaults

import (
	"context"

	"github.com/google/uuid"
)

// Repository is the persistence the seeder needs. Both operations run in the system
// context (there is no tenant yet when a company is approved).
type Repository interface {
	// SeedLeaveTypes inserts the standard leave types for a company (idempotent).
	SeedLeaveTypes(ctx context.Context, companyID uuid.UUID) error
	// CompaniesWithoutLeaveTypes lists ACTIVE companies that have no leave types yet.
	CompaniesWithoutLeaveTypes(ctx context.Context) ([]uuid.UUID, error)
}

// Seeder seeds default leave types.
type Seeder struct {
	Repo Repository
}

// Seed gives one company its default leave types.
func (s *Seeder) Seed(ctx context.Context, companyID uuid.UUID) error {
	return s.Repo.SeedLeaveTypes(ctx, companyID)
}

// SeedMissing seeds every ACTIVE company that has no leave types yet and returns how many.
func (s *Seeder) SeedMissing(ctx context.Context) (int, error) {
	ids, err := s.Repo.CompaniesWithoutLeaveTypes(ctx)
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if err := s.Seed(ctx, id); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

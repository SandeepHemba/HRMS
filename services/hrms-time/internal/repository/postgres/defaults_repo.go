package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-time/internal/domain/defaults"
	"github.com/SandeepHemba/HRMS/shared/db"
)

// DefaultsRepository implements defaults.Repository; both operations run in the system context.
type DefaultsRepository struct{ Store *Store }

var _ defaults.Repository = (*DefaultsRepository)(nil)

// SeedLeaveTypes inserts the standard leave types for a company.
func (r *DefaultsRepository) SeedLeaveTypes(ctx context.Context, companyID uuid.UUID) error {
	return r.Store.DB.WithSystemTx(ctx, func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		return q.SeedDefaultLeaveTypes(ctx, companyID)
	})
}

// CompaniesWithoutLeaveTypes lists ACTIVE companies that have no leave types yet.
func (r *DefaultsRepository) CompaniesWithoutLeaveTypes(ctx context.Context) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	err := r.Store.DB.WithSystemTx(ctx, func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		var e error
		ids, e = q.ListCompaniesWithoutLeaveTypes(ctx)
		return e
	})
	return ids, err
}

package defaults

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type fakeRepo struct {
	missing []uuid.UUID
	seeded  []uuid.UUID
	failOn  uuid.UUID
}

func (f *fakeRepo) SeedLeaveTypes(_ context.Context, id uuid.UUID) error {
	if id == f.failOn {
		return errors.New("boom")
	}
	f.seeded = append(f.seeded, id)
	return nil
}

func (f *fakeRepo) CompaniesWithoutLeaveTypes(context.Context) ([]uuid.UUID, error) {
	return f.missing, nil
}

func TestSeedMissingSeedsEveryCompanyOnce(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	r := &fakeRepo{missing: []uuid.UUID{a, b}}
	n, err := (&Seeder{Repo: r}).SeedMissing(context.Background())
	if err != nil || n != 2 || len(r.seeded) != 2 {
		t.Fatalf("n=%d err=%v seeded=%v", n, err, r.seeded)
	}
	n, err = (&Seeder{Repo: &fakeRepo{}}).SeedMissing(context.Background())
	if err != nil || n != 0 {
		t.Fatalf("nothing missing: n=%d err=%v", n, err)
	}
}

func TestSeedMissingStopsOnError(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	r := &fakeRepo{missing: []uuid.UUID{a, b}, failOn: a}
	if n, err := (&Seeder{Repo: r}).SeedMissing(context.Background()); err == nil || n != 0 {
		t.Fatalf("expected failure, n=%d err=%v", n, err)
	}
}

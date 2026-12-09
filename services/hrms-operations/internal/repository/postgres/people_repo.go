package postgres

import (
	"context"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/domain/people"
	"github.com/SandeepHemba/HRMS/shared/domain"
)

// PeopleUnitOfWork implements people.UnitOfWork.
type PeopleUnitOfWork struct{ Store *Store }

var _ people.UnitOfWork = (*PeopleUnitOfWork)(nil)

// Do runs fn in one tenant transaction.
func (u *PeopleUnitOfWork) Do(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx people.Tx) error) error {
	return u.Store.run(ctx, a, what, func(ctx context.Context, b base) error { return fn(ctx, &peopleTx{b}) })
}

// peopleTx implements people.Tx over one open tenant transaction.
type peopleTx struct{ base }

var _ people.Tx = (*peopleTx)(nil)

func (t *peopleTx) ReportsTo(ctx context.Context, me, emp uuid.UUID) (ok bool, err error) {
	err = t.tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM employees WHERE company_id=$1 AND id=$2 AND supervisor_id=$3)`, t.cid, emp, me).Scan(&ok)
	return
}

func (t *peopleTx) EmployeeInCompany(ctx context.Context, id uuid.UUID) (ok bool, err error) {
	err = t.tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM employees WHERE id=$1 AND company_id=$2)`, id, t.cid).Scan(&ok)
	return
}

func (t *peopleTx) EmployeeStatus(ctx context.Context, id uuid.UUID) (st string, err error) {
	err = t.tx.QueryRow(ctx, `SELECT status::text FROM employees WHERE id=$1 AND company_id=$2`, id, t.cid).Scan(&st)
	return st, nr(err)
}

func (t *peopleTx) EmployeeDepartment(ctx context.Context, id uuid.UUID) (dept *uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `SELECT department_id FROM employees WHERE id=$1 AND company_id=$2`, id, t.cid).Scan(&dept)
	return dept, nr(err)
}

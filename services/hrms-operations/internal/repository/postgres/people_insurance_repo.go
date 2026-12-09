package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/domain/people"
)

const policySelect = `SELECT p.id, p.policy_number, p.provider_name, p.policy_type, p.sum_insured_paise, p.employee_premium_paise, p.employer_premium_paise,
	to_char(p.valid_from,'YYYY-MM-DD'), to_char(p.valid_to,'YYYY-MM-DD'), p.is_active,
	(SELECT count(*) FROM employee_insurance_enrollments n WHERE n.company_id=p.company_id AND n.policy_id=p.id AND n.status='ACTIVE')
	FROM insurance_policies p`

func scanPolicy(r pgx.Row) (v people.PolicyView, err error) {
	err = r.Scan(&v.ID, &v.PolicyNumber, &v.ProviderName, &v.PolicyType, &v.SumInsuredPaise, &v.EmployeePremiumPaise, &v.EmployerPremiumPaise, &v.ValidFrom, &v.ValidTo, &v.IsActive, &v.Enrolled)
	return
}

func (t *peopleTx) ListPolicies(ctx context.Context, size, offset int) ([]people.PolicyView, error) {
	rows, err := t.tx.Query(ctx, policySelect+` WHERE p.company_id=$1 ORDER BY p.valid_from DESC, p.policy_number LIMIT $2 OFFSET $3`, t.cid, size, offset)
	return collect(rows, err, scanPolicy)
}

func (t *peopleTx) InsertPolicy(ctx context.Context, w people.PolicyWrite) (id uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `INSERT INTO insurance_policies (company_id, policy_number, provider_name, policy_type, sum_insured_paise, employee_premium_paise, employer_premium_paise, valid_from, valid_to, is_active)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`, t.cid, w.Number, w.Provider, w.Type, w.SumInsured, w.EmployeePremium, w.EmployerPremium, w.From, w.To, w.Active).Scan(&id)
	return
}

func (t *peopleTx) UpdatePolicy(ctx context.Context, id uuid.UUID, w people.PolicyWrite) (bool, error) {
	tag, err := t.tx.Exec(ctx, `UPDATE insurance_policies SET policy_number=$3, provider_name=$4, policy_type=$5, sum_insured_paise=$6, employee_premium_paise=$7, employer_premium_paise=$8, valid_from=$9, valid_to=$10, is_active=$11
		WHERE id=$1 AND company_id=$2`, id, t.cid, w.Number, w.Provider, w.Type, w.SumInsured, w.EmployeePremium, w.EmployerPremium, w.From, w.To, w.Active)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (t *peopleTx) Policy(ctx context.Context, id uuid.UUID) (people.PolicyView, error) {
	v, err := scanPolicy(t.tx.QueryRow(ctx, policySelect+` WHERE p.id=$1 AND p.company_id=$2`, id, t.cid))
	return v, nr(err)
}

func (t *peopleTx) PolicyOpenState(ctx context.Context, id uuid.UUID) (active bool, to time.Time, err error) {
	err = t.tx.QueryRow(ctx, `SELECT is_active, valid_to FROM insurance_policies WHERE id=$1 AND company_id=$2`, id, t.cid).Scan(&active, &to)
	return active, to, nr(err)
}

const enrollSelect = `SELECT n.id, n.policy_id, p.policy_number, p.provider_name, p.policy_type, p.sum_insured_paise, p.employee_premium_paise,
	to_char(p.valid_from,'YYYY-MM-DD'), to_char(p.valid_to,'YYYY-MM-DD'), n.employee_id, e.emp_code, trim(e.first_name||' '||e.last_name),
	n.member_card_number, n.nominee_name, n.nominee_relation, n.dependents_json, n.status, n.enrolled_at
	FROM employee_insurance_enrollments n JOIN insurance_policies p ON p.company_id=n.company_id AND p.id=n.policy_id
	JOIN employees e ON e.company_id=n.company_id AND e.id=n.employee_id`

func scanEnroll(r pgx.Row) (v people.EnrollmentView, err error) {
	err = r.Scan(&v.ID, &v.PolicyID, &v.PolicyNumber, &v.ProviderName, &v.PolicyType, &v.SumInsuredPaise, &v.EmployeePremium, &v.ValidFrom, &v.ValidTo,
		&v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.MemberCardNumber, &v.NomineeName, &v.NomineeRelation, &v.Dependents, &v.Status, &v.EnrolledAt)
	return
}

func (t *peopleTx) ListEnrollments(ctx context.Context, policy, employee *uuid.UUID, size, offset int) ([]people.EnrollmentView, error) {
	rows, err := t.tx.Query(ctx, enrollSelect+` WHERE n.company_id=$1 AND ($2::uuid IS NULL OR n.policy_id=$2) AND ($3::uuid IS NULL OR n.employee_id=$3)
		ORDER BY e.emp_code, p.policy_number LIMIT $4 OFFSET $5`, t.cid, policy, employee, size, offset)
	return collect(rows, err, scanEnroll)
}

func (t *peopleTx) InsertEnrollment(ctx context.Context, n people.NewEnrollment) (id uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `INSERT INTO employee_insurance_enrollments (company_id, policy_id, employee_id, member_card_number, nominee_name, nominee_relation, dependents_json)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, t.cid, n.PolicyID, n.EmployeeID, n.Card, n.Nominee, n.NomineeRelation, n.Dependents).Scan(&id)
	return
}

func (t *peopleTx) Enrollment(ctx context.Context, id uuid.UUID) (people.EnrollmentView, error) {
	v, err := scanEnroll(t.tx.QueryRow(ctx, enrollSelect+` WHERE n.id=$1 AND n.company_id=$2`, id, t.cid))
	return v, nr(err)
}

func (t *peopleTx) CancelEnrollment(ctx context.Context, id uuid.UUID) (bool, error) {
	tag, err := t.tx.Exec(ctx, `UPDATE employee_insurance_enrollments SET status='CANCELLED' WHERE id=$1 AND company_id=$2 AND status='ACTIVE'`, id, t.cid)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (t *peopleTx) UpdateNominee(ctx context.Context, id, employeeID uuid.UUID, nominee, relation string, dependents []byte) (bool, error) {
	tag, err := t.tx.Exec(ctx, `UPDATE employee_insurance_enrollments SET nominee_name=$4, nominee_relation=$5, dependents_json=$6, updated_at=now()
		WHERE id=$1 AND company_id=$2 AND employee_id=$3 AND status='ACTIVE'`, id, t.cid, employeeID, nominee, relation, dependents)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

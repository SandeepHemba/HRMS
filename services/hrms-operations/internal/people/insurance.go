package people

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

type PolicyInput struct {
	PolicyNumber         string `json:"policy_number" binding:"required,min=1,max=60"`
	ProviderName         string `json:"provider_name" binding:"required,min=1,max=120"`
	PolicyType           string `json:"policy_type" binding:"required,oneof=GROUP_HEALTH GROUP_ACCIDENT TERM_LIFE CUSTOM"`
	SumInsuredPaise      int64  `json:"sum_insured_paise" binding:"min=0,max=10000000000"`
	EmployeePremiumPaise int64  `json:"employee_premium_paise" binding:"min=0,max=10000000000"`
	EmployerPremiumPaise int64  `json:"employer_premium_paise" binding:"min=0,max=10000000000"`
	ValidFrom            string `json:"valid_from" binding:"required"`
	ValidTo              string `json:"valid_to" binding:"required"`
	IsActive             *bool  `json:"is_active"`
}

type PolicyView struct {
	ID                   uuid.UUID `json:"id"`
	PolicyNumber         string    `json:"policy_number"`
	ProviderName         string    `json:"provider_name"`
	PolicyType           string    `json:"policy_type"`
	SumInsuredPaise      int64     `json:"sum_insured_paise"`
	EmployeePremiumPaise int64     `json:"employee_premium_paise"`
	EmployerPremiumPaise int64     `json:"employer_premium_paise"`
	ValidFrom            string    `json:"valid_from"`
	ValidTo              string    `json:"valid_to"`
	IsActive             bool      `json:"is_active"`
	Enrolled             int       `json:"enrolled"`
}

type Dependent struct {
	Name     string `json:"name" binding:"required,min=1,max=120"`
	Relation string `json:"relation" binding:"required,min=1,max=40"`
	DOB      string `json:"dob"`
}

type EnrollInput struct {
	PolicyID         uuid.UUID   `json:"policy_id" binding:"required"`
	EmployeeID       uuid.UUID   `json:"employee_id" binding:"required"`
	MemberCardNumber string      `json:"member_card_number" binding:"max=60"`
	NomineeName      string      `json:"nominee_name" binding:"max=120"`
	NomineeRelation  string      `json:"nominee_relation" binding:"max=40"`
	Dependents       []Dependent `json:"dependents" binding:"max=10,dive"`
}

type NomineeInput struct {
	NomineeName     string      `json:"nominee_name" binding:"required,min=1,max=120"`
	NomineeRelation string      `json:"nominee_relation" binding:"required,min=1,max=40"`
	Dependents      []Dependent `json:"dependents" binding:"max=10,dive"`
}

type EnrollmentView struct {
	ID               uuid.UUID       `json:"id"`
	PolicyID         uuid.UUID       `json:"policy_id"`
	PolicyNumber     string          `json:"policy_number"`
	ProviderName     string          `json:"provider_name"`
	PolicyType       string          `json:"policy_type"`
	SumInsuredPaise  int64           `json:"sum_insured_paise"`
	EmployeePremium  int64           `json:"employee_premium_paise"`
	ValidFrom        string          `json:"valid_from"`
	ValidTo          string          `json:"valid_to"`
	EmployeeID       uuid.UUID       `json:"employee_id"`
	EmpCode          string          `json:"emp_code"`
	EmployeeName     string          `json:"employee_name"`
	MemberCardNumber string          `json:"member_card_number"`
	NomineeName      string          `json:"nominee_name"`
	NomineeRelation  string          `json:"nominee_relation"`
	Dependents       json.RawMessage `json:"dependents"`
	Status           string          `json:"status"`
	EnrolledAt       time.Time       `json:"enrolled_at"`
}

const policySelect = `SELECT p.id, p.policy_number, p.provider_name, p.policy_type, p.sum_insured_paise, p.employee_premium_paise, p.employer_premium_paise,
	to_char(p.valid_from,'YYYY-MM-DD'), to_char(p.valid_to,'YYYY-MM-DD'), p.is_active,
	(SELECT count(*) FROM employee_insurance_enrollments n WHERE n.company_id=p.company_id AND n.policy_id=p.id AND n.status='ACTIVE')
	FROM insurance_policies p`

func scanPolicy(r pgx.Row) (v PolicyView, err error) {
	err = r.Scan(&v.ID, &v.PolicyNumber, &v.ProviderName, &v.PolicyType, &v.SumInsuredPaise, &v.EmployeePremiumPaise, &v.EmployerPremiumPaise, &v.ValidFrom, &v.ValidTo, &v.IsActive, &v.Enrolled)
	return
}

func (s *Service) ListPolicies(ctx context.Context, p middleware.Principal, page, size int) (out []PolicyView, err error) {
	out = []PolicyView{}
	err = s.tx(ctx, p, "insurance policy", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		rows, err := tx.Query(ctx, policySelect+` WHERE p.company_id=$1 ORDER BY p.valid_from DESC, p.policy_number LIMIT $2 OFFSET $3`, cid, size, (page-1)*size)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v, err := scanPolicy(rows)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

func (s *Service) SavePolicy(ctx context.Context, p middleware.Principal, id *uuid.UUID, in PolicyInput) (out PolicyView, err error) {
	in.PolicyNumber, in.ProviderName = clean(in.PolicyNumber), clean(in.ProviderName)
	from, err := parseDate("valid_from", in.ValidFrom)
	if err != nil {
		return out, err
	}
	to, err := parseDate("valid_to", in.ValidTo)
	if err != nil {
		return out, err
	}
	if to.Before(from) {
		return out, httpx.Validation(map[string]string{"valid_to": "must not be before valid_from"})
	}
	active := in.IsActive == nil || *in.IsActive
	err = s.tx(ctx, p, "insurance policy", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		var rid uuid.UUID
		if id == nil {
			if err := tx.QueryRow(ctx, `INSERT INTO insurance_policies (company_id, policy_number, provider_name, policy_type, sum_insured_paise, employee_premium_paise, employer_premium_paise, valid_from, valid_to, is_active)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`, cid, in.PolicyNumber, in.ProviderName, in.PolicyType, in.SumInsuredPaise, in.EmployeePremiumPaise, in.EmployerPremiumPaise, from, to, active).Scan(&rid); err != nil {
				return err
			}
		} else {
			rid = *id
			tag, err := tx.Exec(ctx, `UPDATE insurance_policies SET policy_number=$3, provider_name=$4, policy_type=$5, sum_insured_paise=$6, employee_premium_paise=$7, employer_premium_paise=$8, valid_from=$9, valid_to=$10, is_active=$11
				WHERE id=$1 AND company_id=$2`, rid, cid, in.PolicyNumber, in.ProviderName, in.PolicyType, in.SumInsuredPaise, in.EmployeePremiumPaise, in.EmployerPremiumPaise, from, to, active)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return httpx.NotFound("insurance policy not found")
			}
		}
		if err := auditLog(ctx, q, cid, "insurance.policy.save", "insurance_policy", rid.String(), nil, in, ""); err != nil {
			return err
		}
		out, err = scanPolicy(tx.QueryRow(ctx, policySelect+` WHERE p.id=$1 AND p.company_id=$2`, rid, cid))
		return err
	})
	return
}

const enrollSelect = `SELECT n.id, n.policy_id, p.policy_number, p.provider_name, p.policy_type, p.sum_insured_paise, p.employee_premium_paise,
	to_char(p.valid_from,'YYYY-MM-DD'), to_char(p.valid_to,'YYYY-MM-DD'), n.employee_id, e.emp_code, trim(e.first_name||' '||e.last_name),
	n.member_card_number, n.nominee_name, n.nominee_relation, n.dependents_json, n.status, n.enrolled_at
	FROM employee_insurance_enrollments n JOIN insurance_policies p ON p.company_id=n.company_id AND p.id=n.policy_id
	JOIN employees e ON e.company_id=n.company_id AND e.id=n.employee_id`

func scanEnroll(r pgx.Row) (v EnrollmentView, err error) {
	err = r.Scan(&v.ID, &v.PolicyID, &v.PolicyNumber, &v.ProviderName, &v.PolicyType, &v.SumInsuredPaise, &v.EmployeePremium, &v.ValidFrom, &v.ValidTo,
		&v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.MemberCardNumber, &v.NomineeName, &v.NomineeRelation, &v.Dependents, &v.Status, &v.EnrolledAt)
	return
}

func listEnrollments(ctx context.Context, tx pgx.Tx, cid uuid.UUID, policy, emp *uuid.UUID, size, offset int) ([]EnrollmentView, error) {
	rows, err := tx.Query(ctx, enrollSelect+` WHERE n.company_id=$1 AND ($2::uuid IS NULL OR n.policy_id=$2) AND ($3::uuid IS NULL OR n.employee_id=$3)
		ORDER BY e.emp_code, p.policy_number LIMIT $4 OFFSET $5`, cid, policy, emp, size, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EnrollmentView{}
	for rows.Next() {
		v, err := scanEnroll(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Service) ListEnrollments(ctx context.Context, p middleware.Principal, policy *uuid.UUID, page, size int) (out []EnrollmentView, err error) {
	err = s.tx(ctx, p, "enrollment", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		out, err = listEnrollments(ctx, tx, cid, policy, nil, size, (page-1)*size)
		return err
	})
	return
}

func depsJSON(d []Dependent) ([]byte, error) {
	for i := range d {
		d[i].Name, d[i].Relation = clean(d[i].Name), clean(d[i].Relation)
		if d[i].Name == "" || d[i].Relation == "" {
			return nil, httpx.Validation(map[string]string{"dependents": "each dependent needs a name and a relation"})
		}
		if d[i].DOB != "" {
			if _, err := parseDate("dependents", d[i].DOB); err != nil {
				return nil, err
			}
		}
	}
	if d == nil {
		d = []Dependent{}
	}
	return json.Marshal(d)
}

func (s *Service) Enroll(ctx context.Context, p middleware.Principal, in EnrollInput) (out EnrollmentView, err error) {
	deps, err := depsJSON(in.Dependents)
	if err != nil {
		return out, err
	}
	err = s.tx(ctx, p, "enrollment", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		var active bool
		var to time.Time
		if err := tx.QueryRow(ctx, `SELECT is_active, valid_to FROM insurance_policies WHERE id=$1 AND company_id=$2`, in.PolicyID, cid).Scan(&active, &to); err != nil {
			if err == pgx.ErrNoRows {
				return httpx.NotFound("insurance policy not found")
			}
			return err
		}
		if !active || to.Before(s.today()) {
			return httpx.Conflict("this policy is not open for enrollment")
		}
		var st string
		if err := tx.QueryRow(ctx, `SELECT status::text FROM employees WHERE id=$1 AND company_id=$2`, in.EmployeeID, cid).Scan(&st); err != nil {
			if err == pgx.ErrNoRows {
				return httpx.NotFound("employee not found")
			}
			return err
		}
		if st == "EXITED" {
			return httpx.Conflict("an exited employee cannot be enrolled")
		}
		var id uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO employee_insurance_enrollments (company_id, policy_id, employee_id, member_card_number, nominee_name, nominee_relation, dependents_json)
			VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, cid, in.PolicyID, in.EmployeeID, clean(in.MemberCardNumber), clean(in.NomineeName), clean(in.NomineeRelation), deps).Scan(&id); err != nil {
			return err
		}
		if err := auditLog(ctx, q, cid, "insurance.enroll", "insurance_enrollment", id.String(), nil, map[string]any{"policy_id": in.PolicyID, "employee_id": in.EmployeeID}, ""); err != nil {
			return err
		}
		out, err = scanEnroll(tx.QueryRow(ctx, enrollSelect+` WHERE n.id=$1 AND n.company_id=$2`, id, cid))
		return err
	})
	return
}

func (s *Service) CancelEnrollment(ctx context.Context, p middleware.Principal, id uuid.UUID) (out EnrollmentView, err error) {
	err = s.tx(ctx, p, "enrollment", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		tag, err := tx.Exec(ctx, `UPDATE employee_insurance_enrollments SET status='CANCELLED' WHERE id=$1 AND company_id=$2 AND status='ACTIVE'`, id, cid)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("active enrollment not found")
		}
		if err := auditLog(ctx, q, cid, "insurance.cancel", "insurance_enrollment", id.String(), nil, nil, ""); err != nil {
			return err
		}
		out, err = scanEnroll(tx.QueryRow(ctx, enrollSelect+` WHERE n.id=$1 AND n.company_id=$2`, id, cid))
		return err
	})
	return
}

func (s *Service) MyInsurance(ctx context.Context, p middleware.Principal) (out []EnrollmentView, err error) {
	err = s.tx(ctx, p, "enrollment", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		me, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		out, err = listEnrollments(ctx, tx, cid, nil, &me, 100, 0)
		return err
	})
	return
}

// UpdateNominee lets the member maintain their own nominee and dependents on an active enrollment.
func (s *Service) UpdateNominee(ctx context.Context, p middleware.Principal, id uuid.UUID, in NomineeInput) (out EnrollmentView, err error) {
	deps, err := depsJSON(in.Dependents)
	if err != nil {
		return out, err
	}
	err = s.tx(ctx, p, "enrollment", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		me, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE employee_insurance_enrollments SET nominee_name=$4, nominee_relation=$5, dependents_json=$6, updated_at=now()
			WHERE id=$1 AND company_id=$2 AND employee_id=$3 AND status='ACTIVE'`, id, cid, me, clean(in.NomineeName), clean(in.NomineeRelation), deps)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("active enrollment not found")
		}
		if err := auditLog(ctx, q, cid, "insurance.nominee", "insurance_enrollment", id.String(), nil, map[string]any{"nominee": in.NomineeName}, ""); err != nil {
			return err
		}
		out, err = scanEnroll(tx.QueryRow(ctx, enrollSelect+` WHERE n.id=$1 AND n.company_id=$2`, id, cid))
		return err
	})
	return
}

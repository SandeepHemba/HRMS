package people

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

func (s *Service) ListPolicies(ctx context.Context, a domain.Actor, page, size int) (out []PolicyView, err error) {
	err = s.do(ctx, a, "insurance policy", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		out, err = tx.ListPolicies(ctx, size, (page-1)*size)
		return err
	})
	return nonNil(out), err
}

// policyWrite validates the policy's dates and normalises its text fields.
func policyWrite(in PolicyInput) (PolicyWrite, error) {
	w := PolicyWrite{Number: clean(in.PolicyNumber), Provider: clean(in.ProviderName), Type: in.PolicyType, SumInsured: in.SumInsuredPaise,
		EmployeePremium: in.EmployeePremiumPaise, EmployerPremium: in.EmployerPremiumPaise, Active: in.IsActive == nil || *in.IsActive}
	var err error
	if w.From, err = parseDate("valid_from", in.ValidFrom); err != nil {
		return w, err
	}
	if w.To, err = parseDate("valid_to", in.ValidTo); err != nil {
		return w, err
	}
	if w.To.Before(w.From) {
		return w, domerr.Validation(map[string]string{"valid_to": "must not be before valid_from"})
	}
	return w, nil
}

func (s *Service) SavePolicy(ctx context.Context, a domain.Actor, id *uuid.UUID, in PolicyInput) (out PolicyView, err error) {
	in.PolicyNumber, in.ProviderName = clean(in.PolicyNumber), clean(in.ProviderName)
	w, err := policyWrite(in)
	if err != nil {
		return out, err
	}
	err = s.do(ctx, a, "insurance policy", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		var rid uuid.UUID
		if id == nil {
			var err error
			if rid, err = tx.InsertPolicy(ctx, w); err != nil {
				return err
			}
		} else {
			rid = *id
			ok, err := tx.UpdatePolicy(ctx, rid, w)
			if err != nil {
				return err
			}
			if !ok {
				return domerr.NotFound("insurance policy not found")
			}
		}
		if err := audit(ctx, tx, cid, "insurance.policy.save", "insurance_policy", rid.String(), nil, in, ""); err != nil {
			return err
		}
		out, err = tx.Policy(ctx, rid)
		return err
	})
	return
}

func (s *Service) ListEnrollments(ctx context.Context, a domain.Actor, policy *uuid.UUID, page, size int) (out []EnrollmentView, err error) {
	err = s.do(ctx, a, "enrollment", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		out, err = tx.ListEnrollments(ctx, policy, nil, size, (page-1)*size)
		return err
	})
	return nonNil(out), err
}

// depsJSON validates and serialises the member's dependents.
func depsJSON(d []Dependent) ([]byte, error) {
	for i := range d {
		d[i].Name, d[i].Relation = clean(d[i].Name), clean(d[i].Relation)
		if d[i].Name == "" || d[i].Relation == "" {
			return nil, domerr.Validation(map[string]string{"dependents": "each dependent needs a name and a relation"})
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

// Enroll adds an employee to an open policy.
func (s *Service) Enroll(ctx context.Context, a domain.Actor, in EnrollInput) (out EnrollmentView, err error) {
	deps, err := depsJSON(in.Dependents)
	if err != nil {
		return out, err
	}
	err = s.do(ctx, a, "enrollment", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		active, to, err := tx.PolicyOpenState(ctx, in.PolicyID)
		if err != nil {
			if noRows(err) {
				return domerr.NotFound("insurance policy not found")
			}
			return err
		}
		if !active || to.Before(s.today()) {
			return domerr.Conflict("this policy is not open for enrollment")
		}
		st, err := tx.EmployeeStatus(ctx, in.EmployeeID)
		if err != nil {
			if noRows(err) {
				return domerr.NotFound("employee not found")
			}
			return err
		}
		if st == "EXITED" {
			return domerr.Conflict("an exited employee cannot be enrolled")
		}
		id, err := tx.InsertEnrollment(ctx, NewEnrollment{PolicyID: in.PolicyID, EmployeeID: in.EmployeeID, Card: clean(in.MemberCardNumber), Nominee: clean(in.NomineeName), NomineeRelation: clean(in.NomineeRelation), Dependents: deps})
		if err != nil {
			return err
		}
		if err := audit(ctx, tx, cid, "insurance.enroll", "insurance_enrollment", id.String(), nil, map[string]any{"policy_id": in.PolicyID, "employee_id": in.EmployeeID}, ""); err != nil {
			return err
		}
		out, err = tx.Enrollment(ctx, id)
		return err
	})
	return
}

func (s *Service) CancelEnrollment(ctx context.Context, a domain.Actor, id uuid.UUID) (out EnrollmentView, err error) {
	err = s.do(ctx, a, "enrollment", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		ok, err := tx.CancelEnrollment(ctx, id)
		if err != nil {
			return err
		}
		if !ok {
			return domerr.NotFound("active enrollment not found")
		}
		if err := audit(ctx, tx, cid, "insurance.cancel", "insurance_enrollment", id.String(), nil, nil, ""); err != nil {
			return err
		}
		out, err = tx.Enrollment(ctx, id)
		return err
	})
	return
}

func (s *Service) MyInsurance(ctx context.Context, a domain.Actor) (out []EnrollmentView, err error) {
	err = s.do(ctx, a, "enrollment", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		me, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		out, err = tx.ListEnrollments(ctx, nil, &me, 100, 0)
		return err
	})
	return nonNil(out), err
}

// UpdateNominee lets the member maintain their own nominee and dependents on an active enrollment.
func (s *Service) UpdateNominee(ctx context.Context, a domain.Actor, id uuid.UUID, in NomineeInput) (out EnrollmentView, err error) {
	deps, err := depsJSON(in.Dependents)
	if err != nil {
		return out, err
	}
	err = s.do(ctx, a, "enrollment", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		me, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		ok, err := tx.UpdateNominee(ctx, id, me, clean(in.NomineeName), clean(in.NomineeRelation), deps)
		if err != nil {
			return err
		}
		if !ok {
			return domerr.NotFound("active enrollment not found")
		}
		if err := audit(ctx, tx, cid, "insurance.nominee", "insurance_enrollment", id.String(), nil, map[string]any{"nominee": in.NomineeName}, ""); err != nil {
			return err
		}
		out, err = tx.Enrollment(ctx, id)
		return err
	})
	return
}

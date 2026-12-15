package employee

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/identity"
)

// parsed is an Input after validation and normalisation.
type parsed struct {
	in     Input
	gender *string
	dob    *time.Time
	doj    time.Time
	email  *string
	mobile *string
	role   string
}

func (p *parsed) fields() Fields {
	return Fields{FirstName: p.in.FirstName, LastName: p.in.LastName, Gender: p.gender, DOB: p.dob, Email: p.email, Mobile: p.mobile,
		DepartmentID: p.in.DepartmentID, LocationID: p.in.LocationID, ProjectID: p.in.ProjectID, ShiftID: p.in.ShiftID, SupervisorID: p.in.SupervisorID,
		DesignationID: p.in.DesignationID}
}

// parse validates the payload. requireDOJ is true on create; on update an empty DOJ keeps
// the current joining date.
func (in Input) parse(requireDOJ bool, current *Record) (*parsed, error) {
	v := map[string]string{}
	p := &parsed{in: in, role: RoleEmployee}
	in.FirstName = strings.TrimSpace(in.FirstName)
	if in.FirstName == "" {
		v["first_name"] = "required"
	}
	p.in.FirstName, p.in.LastName = in.FirstName, strings.TrimSpace(in.LastName)
	if in.Gender != "" {
		g := in.Gender
		p.gender = &g
	}
	if in.DOB != "" {
		d, ok := parseDate(in.DOB)
		switch {
		case !ok:
			v["dob"] = "use YYYY-MM-DD"
		case d.After(time.Now().AddDate(-14, 0, 0)):
			v["dob"] = "employee must be at least 14 years old"
		case d.Year() < 1900:
			v["dob"] = "implausible date"
		default:
			p.dob = &d
		}
	}
	switch {
	case in.DOJ == "" && requireDOJ:
		v["doj"] = "required"
	case in.DOJ == "" && current != nil:
		p.doj = current.Doj
	default:
		d, ok := parseDate(in.DOJ)
		switch {
		case !ok:
			v["doj"] = "use YYYY-MM-DD"
		case d.Year() < 1950 || d.After(time.Now().AddDate(0, 0, 90)):
			v["doj"] = "must be between 1950 and 90 days from today"
		default:
			p.doj = d
		}
	}
	if in.Email != "" {
		e, ok := identity.NormalizeEmail(in.Email)
		if !ok {
			v["email"] = "invalid e-mail address"
		} else {
			p.email = &e
		}
	}
	if in.Mobile != "" {
		m, ok := identity.NormalizeMobile(in.Mobile)
		if !ok {
			v["mobile"] = "invalid Indian mobile number"
		} else {
			p.mobile = &m
		}
	}
	if in.Role == RoleSupervisor {
		p.role = RoleSupervisor
	}
	if len(v) > 0 {
		return nil, domerr.Validation(v)
	}
	return p, nil
}

// checkRefs verifies masters/supervisor exist, are active and (for the supervisor)
// that assigning them cannot create a reporting cycle.
func checkRefs(ctx context.Context, tx Tx, p *parsed, self *uuid.UUID) error {
	v := map[string]string{}
	if d, err := tx.Designation(ctx, p.in.DesignationID); err != nil || !d.Active {
		v["designation_id"] = "unknown or inactive designation"
	}
	if p.in.DepartmentID != nil {
		if d, err := tx.Department(ctx, *p.in.DepartmentID); err != nil || !d.Active {
			v["department_id"] = "unknown or inactive department"
		}
	}
	if p.in.LocationID != nil {
		if l, err := tx.Location(ctx, *p.in.LocationID); err != nil || !l.Active {
			v["location_id"] = "unknown or inactive location"
		}
	}
	if p.in.ProjectID != nil {
		pr, err := tx.Project(ctx, *p.in.ProjectID)
		switch {
		case err != nil:
			v["project_id"] = "unknown project"
		case pr.Status == "COMPLETED" && !sameProject(ctx, tx, self, *p.in.ProjectID):
			v["project_id"] = "the project is completed and takes no new employees"
		}
	}
	if p.in.ShiftID != nil {
		if s, err := tx.Shift(ctx, *p.in.ShiftID); err != nil || !s.Active {
			v["shift_id"] = "unknown or inactive shift"
		}
	}
	if p.in.SupervisorID != nil {
		sup, err := tx.View(ctx, *p.in.SupervisorID)
		switch {
		case err != nil:
			v["supervisor_id"] = "unknown supervisor"
		case sup.Status != StatusActive:
			v["supervisor_id"] = "supervisor is not active"
		case sup.Role != RoleSupervisor:
			v["supervisor_id"] = "the chosen employee does not have the SUPERVISOR role"
		case self != nil:
			// walk up from the proposed supervisor: reaching `self` means a cycle
			cur := p.in.SupervisorID
			for i := 0; cur != nil && i < 64; i++ {
				if *cur == *self {
					v["supervisor_id"] = "would create a reporting cycle"
					break
				}
				next, err := tx.SupervisorOf(ctx, *cur)
				if err != nil {
					break
				}
				cur = next
			}
		}
	}
	if len(v) > 0 {
		return domerr.Validation(v)
	}
	return nil
}

// sameProject reports whether the employee already belongs to the project (a completed project keeps its people).
func sameProject(ctx context.Context, tx Tx, self *uuid.UUID, project uuid.UUID) bool {
	if self == nil {
		return false
	}
	cur, err := tx.View(ctx, *self)
	return err == nil && cur.ProjectID != nil && *cur.ProjectID == project
}

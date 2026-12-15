package employee

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/timeutil"
)

// Movement types.
const (
	MoveTransfer          = "TRANSFER"
	MovePromotion         = "PROMOTION"
	MoveTransferPromotion = "TRANSFER_AND_PROMOTION"
)

// Movement sources: the explicit action, or a profile edit that changed the placement.
const (
	SourceAction        = "ACTION"
	SourceProfileUpdate = "PROFILE_UPDATE"
)

// Placement is where an employee sits in the organisation: the fields a transfer or promotion changes.
type Placement struct {
	DepartmentID  *uuid.UUID
	DesignationID uuid.UUID
	LocationID    *uuid.UUID
	ProjectID     *uuid.UUID
	SupervisorID  *uuid.UUID
}

func placementOf(v View) Placement {
	return Placement{DepartmentID: v.DepartmentID, DesignationID: v.DesignationID, LocationID: v.LocationID, ProjectID: v.ProjectID, SupervisorID: v.SupervisorID}
}

func sameID(a, b *uuid.UUID) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

// MovementInput is the Record Transfer / Promotion payload. A field that is absent (or null) stays as it is.
type MovementInput struct {
	Type          string     `json:"type" binding:"omitempty,oneof=TRANSFER PROMOTION TRANSFER_AND_PROMOTION"`
	EffectiveDate string     `json:"effective_date"`
	DepartmentID  *uuid.UUID `json:"department_id"`
	DesignationID *uuid.UUID `json:"designation_id"`
	LocationID    *uuid.UUID `json:"location_id"`
	ProjectID     *uuid.UUID `json:"project_id"`
	SupervisorID  *uuid.UUID `json:"supervisor_id"`
	Remarks       string     `json:"remarks" binding:"max=500"`
}

// NewMovement is a history row to store.
type NewMovement struct {
	CompanyID, EmployeeID, ApprovedBy uuid.UUID
	Type, Source, Remarks             string
	EffectiveDate                     time.Time
	Old, New                          Placement
}

// Change is one field of a movement: its value before and after (names, not ids).
type Change struct {
	From *string `json:"from"`
	To   *string `json:"to"`
}

// Movement is one history entry as returned by the API.
type Movement struct {
	ID            uuid.UUID `json:"id"`
	Type          string    `json:"type"`
	EffectiveDate string    `json:"effective_date"`
	Remarks       string    `json:"remarks"`
	Source        string    `json:"source"`
	ApprovedBy    string    `json:"approved_by"`
	CreatedAt     time.Time `json:"created_at"`
	Department    *Change   `json:"department,omitempty"`
	Designation   *Change   `json:"designation,omitempty"`
	Location      *Change   `json:"location,omitempty"`
	Project       *Change   `json:"project,omitempty"`
	Supervisor    *Change   `json:"supervisor,omitempty"`
}

// classify names the movement between two placements. profile is true for a profile edit, where only a
// department, designation, location or project change counts (a supervisor-only change is not a movement).
func classify(old, cur Placement, profile bool) (typ string, changed bool) {
	promo := old.DesignationID != cur.DesignationID
	xfer := !sameID(old.DepartmentID, cur.DepartmentID) || !sameID(old.LocationID, cur.LocationID) || !sameID(old.ProjectID, cur.ProjectID)
	if !profile && !sameID(old.SupervisorID, cur.SupervisorID) {
		xfer = true
	}
	switch {
	case promo && xfer:
		return MoveTransferPromotion, true
	case promo:
		return MovePromotion, true
	case xfer:
		return MoveTransfer, true
	}
	return "", false
}

// moveDiff is the audit diff of two employee views: only the placement fields that changed.
func moveDiff(before, after View) (prev, next map[string]any) {
	prev, next = map[string]any{}, map[string]any{}
	add := func(key string, a, b *string, ida, idb *uuid.UUID) {
		if !sameID(ida, idb) {
			prev[key], next[key] = a, b
		}
	}
	add("department", before.Department, after.Department, before.DepartmentID, after.DepartmentID)
	add("location", before.Location, after.Location, before.LocationID, after.LocationID)
	add("project", before.ProjectCode, after.ProjectCode, before.ProjectID, after.ProjectID)
	add("supervisor", before.SupervisorName, after.SupervisorName, before.SupervisorID, after.SupervisorID)
	if before.DesignationID != after.DesignationID {
		prev["designation"], next["designation"] = before.Designation, after.Designation
	}
	return prev, next
}

func auditActionFor(typ string) string {
	switch typ {
	case MovePromotion:
		return "EMPLOYEE_PROMOTED"
	case MoveTransferPromotion:
		return "EMPLOYEE_TRANSFERRED_AND_PROMOTED"
	}
	return "EMPLOYEE_TRANSFERRED"
}

func (s *Service) today() time.Time {
	if s.Now != nil {
		return timeutil.Today(s.Now())
	}
	return timeutil.Today(time.Now())
}

// recordMovement stores the history row and its audit entry for a placement change already applied.
func (s *Service) recordMovement(ctx context.Context, tx Tx, a domain.Actor, before, after View, typ, source, remarks string, eff time.Time) error {
	if a.CompanyID == nil {
		return domerr.Forbidden("a company account is required")
	}
	if err := tx.InsertMovement(ctx, NewMovement{CompanyID: *a.CompanyID, EmployeeID: after.ID, ApprovedBy: a.UserID, Type: typ, Source: source, Remarks: remarks,
		EffectiveDate: eff, Old: placementOf(before), New: placementOf(after)}); err != nil {
		return err
	}
	prev, next := moveDiff(before, after)
	next["type"], next["effective_date"], next["source"] = typ, eff.Format(dateLayout), source
	if remarks != "" {
		next["remarks"] = remarks
	}
	return tx.Audit(ctx, domain.AuditEntry{CompanyID: a.CompanyID, Action: auditActionFor(typ), EntityType: "employee", EntityID: after.ID.String(), Previous: prev, New: next})
}

// Record applies a transfer and/or promotion to an employee and writes it to the history.
func (s *Service) Record(ctx context.Context, a domain.Actor, id uuid.UUID, in MovementInput) (*View, error) {
	var out View
	err := s.UoW.Do(ctx, a, "employee", func(ctx context.Context, tx Tx) error {
		cur, err := tx.Lock(ctx, id)
		if err != nil {
			return err
		}
		if cur.Status == StatusExited {
			return ErrExitedNotEditable()
		}
		before, err := tx.View(ctx, id)
		if err != nil {
			return err
		}
		v := map[string]string{}
		var eff time.Time
		if strings.TrimSpace(in.EffectiveDate) == "" {
			v["effective_date"] = "required"
		} else if d, err := timeutil.ParseDate(strings.TrimSpace(in.EffectiveDate)); err != nil {
			v["effective_date"] = "use a valid date (YYYY-MM-DD)"
		} else {
			eff = d
			switch {
			case d.After(s.today()):
				v["effective_date"] = "cannot be in the future"
			case d.Before(cur.Doj):
				v["effective_date"] = "cannot be before the joining date"
			}
		}
		in.Remarks = strings.TrimSpace(in.Remarks)
		if in.Remarks == "" {
			v["remarks"] = "required"
		}
		next := placementOf(before)
		if in.DepartmentID != nil {
			next.DepartmentID = in.DepartmentID
		}
		if in.DesignationID != nil {
			next.DesignationID = *in.DesignationID
		}
		if in.LocationID != nil {
			next.LocationID = in.LocationID
		}
		if in.ProjectID != nil {
			next.ProjectID = in.ProjectID
		}
		if in.SupervisorID != nil {
			next.SupervisorID = in.SupervisorID
		}
		typ, changed := classify(placementOf(before), next, false)
		switch {
		case !changed:
			v["department_id"] = "choose at least one department, designation, location, project or supervisor that differs from the current one"
		case in.Type != "" && in.Type != typ:
			v["type"] = "does not match the changes (they make a " + typ + ")"
		}
		if len(v) > 0 {
			return domerr.Validation(v)
		}
		// Only what changes is checked against the masters, so an old inactive value never blocks an unrelated move.
		chk := &parsed{in: Input{DesignationID: next.DesignationID}}
		if !sameID(before.DepartmentID, next.DepartmentID) {
			chk.in.DepartmentID = next.DepartmentID
		}
		if !sameID(before.LocationID, next.LocationID) {
			chk.in.LocationID = next.LocationID
		}
		if !sameID(before.ProjectID, next.ProjectID) {
			chk.in.ProjectID = next.ProjectID
		}
		if !sameID(before.SupervisorID, next.SupervisorID) {
			chk.in.SupervisorID = next.SupervisorID
		}
		if err := checkRefs(ctx, tx, chk, &id); err != nil {
			return err
		}
		if err := tx.SetPlacement(ctx, id, next); err != nil {
			return err
		}
		after, err := tx.View(ctx, id)
		if err != nil {
			return err
		}
		if err := s.recordMovement(ctx, tx, a, before, after, typ, SourceAction, in.Remarks, eff); err != nil {
			return err
		}
		out = after
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// History is the transfer and promotion timeline of one employee, newest effective date first.
func (s *Service) History(ctx context.Context, a domain.Actor, id uuid.UUID) ([]Movement, error) {
	var out []Movement
	err := s.UoW.Do(ctx, a, "employee history", func(ctx context.Context, tx Tx) error {
		g, err := tx.View(ctx, id)
		if err != nil {
			return err
		}
		if a.Role == RoleSupervisor {
			me, err := myEmployeeID(ctx, tx, a)
			if err != nil {
				return err
			}
			if g.ID != me && (g.SupervisorID == nil || *g.SupervisorID != me) {
				return domerr.NotFound("employee not found")
			}
		}
		out, err = tx.Movements(ctx, id)
		return err
	})
	if out == nil {
		out = []Movement{}
	}
	return out, err
}

// MyHistory is the caller's own timeline.
func (s *Service) MyHistory(ctx context.Context, a domain.Actor) ([]Movement, error) {
	var out []Movement
	err := s.UoW.Do(ctx, a, "employee history", func(ctx context.Context, tx Tx) error {
		id, err := myEmployeeID(ctx, tx, a)
		if err != nil {
			return err
		}
		out, err = tx.Movements(ctx, id)
		return err
	})
	if out == nil {
		out = []Movement{}
	}
	return out, err
}

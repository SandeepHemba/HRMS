package payroll

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/timeutil"
)

// maxBulkEmployees caps one bulk fixation so a preview stays readable and one transaction stays small.
const maxBulkEmployees = 500

var templateCodeRe = regexp.MustCompile(`^[A-Z][A-Z0-9_-]{0,19}$`)

// Skip reasons a bulk fixation reports per employee.
const (
	SkipHasStructure    = "HAS_STRUCTURE"
	SkipBeforeJoining   = "BEFORE_JOINING"
	SkipNotAfterCurrent = "NOT_AFTER_CURRENT"
	SkipExcluded        = "EXCLUDED"
	SkipCalcError       = "CALC_ERROR"
)

// TemplateInput creates or updates a salary structure template. Empty scope fields make it global.
type TemplateInput struct {
	Code          string           `json:"code" binding:"max=20"`
	Name          string           `json:"name" binding:"required,max=120"`
	Description   string           `json:"description" binding:"max=300"`
	ProjectID     *uuid.UUID       `json:"project_id"`
	LocationID    *uuid.UUID       `json:"location_id"`
	DepartmentID  *uuid.UUID       `json:"department_id"`
	DesignationID *uuid.UUID       `json:"designation_id"`
	AreaCode      string           `json:"area_code" binding:"max=20"`
	IsActive      *bool            `json:"is_active"`
	Components    []ComponentInput `json:"components" binding:"required,min=1,max=60"`
}

// TemplateWrite is the validated row to store.
type TemplateWrite struct {
	Code, Name, Description, AreaCode                  string
	ProjectID, LocationID, DepartmentID, DesignationID *uuid.UUID
	AnnualCTCPaise, MonthlyGrossPaise                  int64
	Active                                             bool
}

// TemplateComponent is one head of a template.
type TemplateComponent struct {
	HeadID          uuid.UUID
	AmountPaise     int64
	FormulaOverride *string
}

// TemplateView is a template as returned by the API.
type TemplateView struct {
	ID                uuid.UUID       `json:"id"`
	Code              string          `json:"code"`
	Name              string          `json:"name"`
	Description       string          `json:"description"`
	Scope             string          `json:"scope"` // GLOBAL or SCOPED
	ProjectID         *uuid.UUID      `json:"project_id"`
	Project           *string         `json:"project"`
	LocationID        *uuid.UUID      `json:"location_id"`
	Location          *string         `json:"location"`
	DepartmentID      *uuid.UUID      `json:"department_id"`
	Department        *string         `json:"department"`
	DesignationID     *uuid.UUID      `json:"designation_id"`
	Designation       *string         `json:"designation"`
	AreaCode          string          `json:"area_code"`
	AnnualCTCPaise    int64           `json:"annual_ctc_paise"`
	MonthlyGrossPaise int64           `json:"monthly_gross_paise"`
	IsActive          bool            `json:"is_active"`
	UpdatedAt         time.Time       `json:"updated_at"`
	Components        []ComponentView `json:"components,omitempty"`
}

// MatchFilter selects employees. A nil id or empty area is "any".
type MatchFilter struct {
	ProjectID, LocationID, DepartmentID, DesignationID *uuid.UUID
	AreaCode                                           string
}

// MatchedEmployee is an employee a template could be applied to, with what they earn now.
type MatchedEmployee struct {
	EmpFacts
	Department, Designation, Project, Location string
	CurrentFrom                                *string
	CurrentCTCPaise, CurrentGrossPaise         *int64
	InDraftRun                                 bool
}

// ApplyInput previews or applies a template. The filters narrow the template's own scope.
type ApplyInput struct {
	EffectiveFrom     string      `json:"effective_from" binding:"required"`
	ProjectID         *uuid.UUID  `json:"project_id"`
	LocationID        *uuid.UUID  `json:"location_id"`
	DepartmentID      *uuid.UUID  `json:"department_id"`
	DesignationID     *uuid.UUID  `json:"designation_id"`
	AreaCode          string      `json:"area_code" binding:"max=20"`
	OverwriteExisting bool        `json:"overwrite_existing"`
	ExcludeIDs        []uuid.UUID `json:"exclude_employee_ids" binding:"max=1000"`
	Note              string      `json:"note" binding:"max=300"`
}

// BulkRow is one employee in a preview or the result of an application.
type BulkRow struct {
	EmployeeID         uuid.UUID  `json:"employee_id"`
	EmpCode            string     `json:"emp_code"`
	Name               string     `json:"name"`
	Department         string     `json:"department"`
	Designation        string     `json:"designation"`
	Project            string     `json:"project"`
	Location           string     `json:"location"`
	Action             string     `json:"action"` // APPLY or SKIP
	SkipReason         string     `json:"skip_reason,omitempty"`
	HasStructure       bool       `json:"has_structure"`
	CurrentFrom        *string    `json:"current_from"`
	CurrentCTCPaise    *int64     `json:"current_ctc_paise"`
	CurrentGrossPaise  *int64     `json:"current_gross_paise"`
	ProposedCTCPaise   int64      `json:"proposed_ctc_paise"`
	ProposedGrossPaise int64      `json:"proposed_gross_paise"`
	ProposedNetPaise   int64      `json:"proposed_net_paise"`
	DeltaCTCPaise      int64      `json:"delta_ctc_paise"`
	InDraftRun         bool       `json:"in_draft_run"`
	ArrearsPeriods     int        `json:"arrears_periods"`
	Warnings           []string   `json:"warnings"`
	Lines              []LineView `json:"lines,omitempty"`
}

// BulkPreview is the dry run of a bulk fixation.
type BulkPreview struct {
	TemplateID    uuid.UUID `json:"template_id"`
	EffectiveFrom string    `json:"effective_from"`
	Total         int       `json:"total"`
	WillApply     int       `json:"will_apply"`
	Skipped       int       `json:"skipped"`
	InDraftRun    int       `json:"in_draft_run"`
	Rows          []BulkRow `json:"rows"`
}

// BulkResult is what a bulk fixation did.
type BulkResult struct {
	ApplicationID uuid.UUID `json:"application_id"`
	TemplateID    uuid.UUID `json:"template_id"`
	EffectiveFrom string    `json:"effective_from"`
	Applied       int       `json:"applied"`
	Skipped       int       `json:"skipped"`
	Rows          []BulkRow `json:"rows"`
}

// TemplateApplication is one entry of a template's application log.
type TemplateApplication struct {
	ID            uuid.UUID `json:"id"`
	TemplateID    uuid.UUID `json:"template_id"`
	EffectiveFrom string    `json:"effective_from"`
	Applied       int       `json:"applied_count"`
	Skipped       int       `json:"skipped_count"`
	Overwrite     bool      `json:"overwrite"`
	Note          string    `json:"note"`
	AppliedBy     string    `json:"applied_by"`
	CreatedAt     time.Time `json:"created_at"`
}

// TemplateTx is the persistence behind salary structure templates and bulk fixation.
type TemplateTx interface {
	Templates(ctx context.Context) ([]TemplateView, error)
	// Template returns one template with its components.
	Template(ctx context.Context, id uuid.UUID) (TemplateView, error)
	InsertTemplate(ctx context.Context, w TemplateWrite, by uuid.UUID) (uuid.UUID, error)
	UpdateTemplate(ctx context.Context, id uuid.UUID, w TemplateWrite) error
	ReplaceTemplateComponents(ctx context.Context, id uuid.UUID, comps []TemplateComponent) error
	// MatchEmployees returns the ACTIVE and ON_NOTICE employees that satisfy every set filter, oldest code first.
	MatchEmployees(ctx context.Context, f MatchFilter, companyState string, limit int) ([]MatchedEmployee, error)
	InsertTemplateApplication(ctx context.Context, tmpl uuid.UUID, from time.Time, applied, skipped int, overwrite bool, note string, by uuid.UUID) (uuid.UUID, error)
	TemplateApplications(ctx context.Context, tmpl uuid.UUID) ([]TemplateApplication, error)
}

// validateTemplate checks the payload, resolves the heads and prices a reference structure.
func (s *Service) validateTemplate(ctx context.Context, tx Tx, in *TemplateInput, create bool) (TemplateWrite, []TemplateComponent, error) {
	var w TemplateWrite
	v := map[string]string{}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		v["name"] = "required"
	}
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	if create && !templateCodeRe.MatchString(in.Code) {
		v["code"] = "1-20 characters: capital letters, digits, - or _, starting with a letter"
	}
	in.AreaCode = strings.TrimSpace(in.AreaCode)
	if in.AreaCode != "" && !regexp.MustCompile(`^[0-9]{2}$`).MatchString(in.AreaCode) {
		v["area_code"] = "use the 2-digit state code of the employee's payroll state, e.g. 29"
	}
	if len(v) > 0 {
		return w, nil, domerr.Validation(v)
	}
	heads, err := tx.Heads(ctx, true)
	if err != nil {
		return w, nil, err
	}
	defs, fixed, used, comps, err := resolveComponents(in.Components, heads)
	if err != nil {
		return w, nil, err
	}
	state, err := tx.CompanyState(ctx)
	if err != nil {
		return w, nil, err
	}
	pv, _, err := previewStructure(ctx, tx, EmpFacts{State: state, DOJ: s.now()}, defs, fixed, used, timeutil.Today(s.now()))
	if err != nil {
		return w, nil, err
	}
	if pv.MonthlyGrossPaise <= 0 {
		return w, nil, domerr.Validation(map[string]string{"components": "the template must have a positive gross"})
	}
	active := true
	if in.IsActive != nil {
		active = *in.IsActive
	}
	w = TemplateWrite{Code: in.Code, Name: in.Name, Description: strings.TrimSpace(in.Description), AreaCode: in.AreaCode,
		ProjectID: in.ProjectID, LocationID: in.LocationID, DepartmentID: in.DepartmentID, DesignationID: in.DesignationID,
		AnnualCTCPaise: pv.AnnualCTCPaise, MonthlyGrossPaise: pv.MonthlyGrossPaise, Active: active}
	var out []TemplateComponent
	for _, c := range in.Components {
		var h HeadView
		if c.HeadID != nil {
			h = used[headCodeOf(heads, *c.HeadID)]
		} else {
			h = used[strings.ToUpper(c.HeadCode)]
		}
		out = append(out, TemplateComponent{HeadID: h.ID, AmountPaise: comps[h.Code].AmountPaise, FormulaOverride: nullIfBlank(c.FormulaOverride)})
	}
	return w, out, nil
}

func headCodeOf(heads []HeadView, id uuid.UUID) string {
	for _, h := range heads {
		if h.ID == id {
			return h.Code
		}
	}
	return ""
}

func (s *Service) ListTemplates(ctx context.Context, a domain.Actor) (out []TemplateView, err error) {
	err = s.do(ctx, a, "salary template", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		out, err = tx.Templates(ctx)
		return err
	})
	return
}

func (s *Service) GetTemplate(ctx context.Context, a domain.Actor, id uuid.UUID) (out TemplateView, err error) {
	err = s.do(ctx, a, "salary template", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		out, err = tx.Template(ctx, id)
		return err
	})
	return
}

func (s *Service) CreateTemplate(ctx context.Context, a domain.Actor, in TemplateInput) (out TemplateView, err error) {
	err = s.do(ctx, a, "salary template", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		w, comps, err := s.validateTemplate(ctx, tx, &in, true)
		if err != nil {
			return err
		}
		id, err := tx.InsertTemplate(ctx, w, a.UserID)
		if err != nil {
			return err
		}
		if err := tx.ReplaceTemplateComponents(ctx, id, comps); err != nil {
			return err
		}
		if out, err = tx.Template(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "SALARY_TEMPLATE_CREATED", "salary_structure_templates", id.String(), nil, out, "")
	})
	return
}

func (s *Service) UpdateTemplate(ctx context.Context, a domain.Actor, id uuid.UUID, in TemplateInput) (out TemplateView, err error) {
	err = s.do(ctx, a, "salary template", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		prev, err := tx.Template(ctx, id)
		if err != nil {
			return err
		}
		w, comps, err := s.validateTemplate(ctx, tx, &in, false)
		if err != nil {
			return err
		}
		w.Code = prev.Code // the code never changes
		if err := tx.UpdateTemplate(ctx, id, w); err != nil {
			return err
		}
		if err := tx.ReplaceTemplateComponents(ctx, id, comps); err != nil {
			return err
		}
		if out, err = tx.Template(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "SALARY_TEMPLATE_UPDATED", "salary_structure_templates", id.String(), prev, out, "")
	})
	return
}

func (s *Service) TemplateApplications(ctx context.Context, a domain.Actor, id uuid.UUID) (out []TemplateApplication, err error) {
	err = s.do(ctx, a, "salary template", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		if _, err := tx.Template(ctx, id); err != nil {
			return err
		}
		out, err = tx.TemplateApplications(ctx, id)
		return err
	})
	return
}

// combineScope narrows the template's scope with the request's filters. ok is false when the two contradict, so nobody can match.
func combineScope(t TemplateView, in ApplyInput) (f MatchFilter, ok bool) {
	pick := func(a, b *uuid.UUID) (*uuid.UUID, bool) {
		switch {
		case a != nil && b != nil && *a != *b:
			return nil, false
		case a != nil:
			return a, true
		}
		return b, true
	}
	ok = true
	var good bool
	if f.ProjectID, good = pick(t.ProjectID, in.ProjectID); !good {
		ok = false
	}
	if f.LocationID, good = pick(t.LocationID, in.LocationID); !good {
		ok = false
	}
	if f.DepartmentID, good = pick(t.DepartmentID, in.DepartmentID); !good {
		ok = false
	}
	if f.DesignationID, good = pick(t.DesignationID, in.DesignationID); !good {
		ok = false
	}
	f.AreaCode = t.AreaCode
	if in.AreaCode != "" {
		if t.AreaCode != "" && t.AreaCode != in.AreaCode {
			ok = false
		}
		f.AreaCode = in.AreaCode
	}
	return f, ok
}

// skipReason says why a template cannot be applied to an employee (empty when it can).
func skipReason(e MatchedEmployee, from time.Time, overwrite bool) string {
	if from.Before(e.DOJ) {
		return SkipBeforeJoining
	}
	if e.CurrentFrom != nil {
		if cf, err := time.Parse("2006-01-02", *e.CurrentFrom); err == nil && !from.After(cf) {
			return SkipNotAfterCurrent
		}
		if !overwrite {
			return SkipHasStructure
		}
	}
	return ""
}

// bulkRows prices the template for every matching employee and decides which of them it applies to.
func (s *Service) bulkRows(ctx context.Context, tx Tx, t TemplateView, in ApplyInput, from time.Time, withLines bool) ([]BulkRow, error) {
	f, ok := combineScope(t, in)
	if !ok {
		return []BulkRow{}, nil
	}
	state, err := tx.CompanyState(ctx)
	if err != nil {
		return nil, err
	}
	emps, err := tx.MatchEmployees(ctx, f, state, maxBulkEmployees+1)
	if err != nil {
		return nil, err
	}
	if len(emps) > maxBulkEmployees {
		return nil, domerr.Validation(map[string]string{"filters": "more than 500 employees match; narrow the filters and apply in groups"})
	}
	heads, err := tx.Heads(ctx, true)
	if err != nil {
		return nil, err
	}
	inputs := make([]ComponentInput, 0, len(t.Components))
	for _, c := range t.Components {
		id := c.HeadID
		inputs = append(inputs, ComponentInput{HeadID: &id, AmountPaise: c.AmountPaise, FormulaOverride: c.FormulaOverride})
	}
	defs, fixed, used, _, err := resolveComponents(inputs, heads)
	if err != nil {
		return nil, domerr.Validation(map[string]string{"template": "a salary head of this template is inactive or no longer valid; edit the template first"})
	}
	excluded := map[uuid.UUID]bool{}
	for _, id := range in.ExcludeIDs {
		excluded[id] = true
	}
	rows := make([]BulkRow, 0, len(emps))
	for _, e := range emps {
		r := BulkRow{EmployeeID: e.ID, EmpCode: e.Code, Name: e.Name, Department: e.Department, Designation: e.Designation, Project: e.Project, Location: e.Location,
			HasStructure: e.CurrentFrom != nil, CurrentFrom: e.CurrentFrom, CurrentCTCPaise: e.CurrentCTCPaise, CurrentGrossPaise: e.CurrentGrossPaise, InDraftRun: e.InDraftRun, Warnings: []string{}}
		pv, _, perr := previewStructure(ctx, tx, e.EmpFacts, defs, fixed, used, from)
		switch {
		case perr != nil:
			r.Action, r.SkipReason = "SKIP", SkipCalcError
			r.Warnings = append(r.Warnings, perr.Error())
		default:
			r.ProposedCTCPaise, r.ProposedGrossPaise, r.ProposedNetPaise = pv.AnnualCTCPaise, pv.MonthlyGrossPaise, pv.MonthlyNetPaise
			if e.CurrentCTCPaise != nil {
				r.DeltaCTCPaise = pv.AnnualCTCPaise - *e.CurrentCTCPaise
			} else {
				r.DeltaCTCPaise = pv.AnnualCTCPaise
			}
			r.Warnings = append(r.Warnings, pv.Warnings...)
			if withLines {
				r.Lines = pv.Lines
			}
			if reason := skipReason(e, from, in.OverwriteExisting); reason != "" {
				r.Action, r.SkipReason = "SKIP", reason
			} else {
				r.Action = "APPLY"
			}
		}
		if excluded[e.ID] && r.Action == "APPLY" {
			r.Action, r.SkipReason = "SKIP", SkipExcluded
		}
		if r.Action == "APPLY" {
			if pers, err := tx.ProcessedPeriods(ctx, e.ID, from); err == nil {
				r.ArrearsPeriods = len(pers)
			}
			if r.ArrearsPeriods > 0 && e.CurrentFrom != nil {
				r.Warnings = append(r.Warnings, "backdated: arrears are queued for already processed pay periods")
			}
		}
		if e.InDraftRun {
			r.Warnings = append(r.Warnings, "in an open draft payroll run; re-process it to pick up the new salary")
		}
		rows = append(rows, r)
	}
	return rows, nil
}

// PreviewTemplate shows who a template would be applied to and what each person would get, changing nothing.
func (s *Service) PreviewTemplate(ctx context.Context, a domain.Actor, id uuid.UUID, in ApplyInput) (out BulkPreview, err error) {
	from, err := parseDate("effective_from", in.EffectiveFrom)
	if err != nil {
		return out, err
	}
	err = s.do(ctx, a, "salary template", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		t, err := tx.Template(ctx, id)
		if err != nil {
			return err
		}
		rows, err := s.bulkRows(ctx, tx, t, in, from, true)
		if err != nil {
			return err
		}
		out = BulkPreview{TemplateID: id, EffectiveFrom: in.EffectiveFrom, Total: len(rows), Rows: rows}
		for _, r := range rows {
			if r.Action == "APPLY" {
				out.WillApply++
			} else {
				out.Skipped++
			}
			if r.InDraftRun {
				out.InDraftRun++
			}
		}
		return nil
	})
	return
}

// ApplyTemplate fixes the salary of every matching employee from the effective date, one ordinary structure each, in one transaction.
func (s *Service) ApplyTemplate(ctx context.Context, a domain.Actor, id uuid.UUID, in ApplyInput) (out BulkResult, err error) {
	from, err := parseDate("effective_from", in.EffectiveFrom)
	if err != nil {
		return out, err
	}
	err = s.do(ctx, a, "salary template", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		t, err := tx.Template(ctx, id)
		if err != nil {
			return err
		}
		if !t.IsActive {
			return domerr.Conflict("the template is inactive")
		}
		rows, err := s.bulkRows(ctx, tx, t, in, from, false)
		if err != nil {
			return err
		}
		heads, err := tx.Heads(ctx, true)
		if err != nil {
			return err
		}
		si := StructureInput{EffectiveFrom: in.EffectiveFrom, Note: strings.TrimSpace("Group fixation: " + t.Name + " " + in.Note), Components: nil}
		if len(si.Note) > 300 {
			si.Note = si.Note[:300]
		}
		for _, c := range t.Components {
			hid := c.HeadID
			si.Components = append(si.Components, ComponentInput{HeadID: &hid, AmountPaise: c.AmountPaise, FormulaOverride: c.FormulaOverride})
		}
		tid := id
		for i := range rows {
			r := &rows[i]
			if r.Action != "APPLY" {
				out.Skipped++
				continue
			}
			e, err := tx.Employee(ctx, r.EmployeeID)
			if err != nil {
				return err
			}
			if _, err := fixSalary(ctx, tx, cid, a, e, from, si, heads, &tid); err != nil {
				return err
			}
			out.Applied++
		}
		if out.Applied == 0 {
			return domerr.Validation(map[string]string{"template": "there is no employee to apply this template to; check the scope, the filters and the effective date"})
		}
		appID, err := tx.InsertTemplateApplication(ctx, id, from, out.Applied, out.Skipped, in.OverwriteExisting, strings.TrimSpace(in.Note), a.UserID)
		if err != nil {
			return err
		}
		out.ApplicationID, out.TemplateID, out.EffectiveFrom, out.Rows = appID, id, in.EffectiveFrom, rows
		return audit(ctx, tx, cid, "SALARY_TEMPLATE_APPLIED", "salary_structure_templates", id.String(), nil, map[string]any{
			"template_id": id, "template_code": t.Code, "effective_from": in.EffectiveFrom, "employees_affected": out.Applied, "employees_skipped": out.Skipped,
			"overwrite_existing": in.OverwriteExisting, "application_id": appID}, strings.TrimSpace(in.Note))
	})
	return
}

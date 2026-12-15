package employee

import (
	"context"
	"encoding/csv"
	"io"
	"strings"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// Bulk-import limits.
const (
	BulkMaxRows  = 500
	BulkMaxBytes = 1 << 20
)

// BulkColumns is the CSV header, in order. Extra columns are ignored; only first_name,
// designation_code and doj are required. Codes refer to the company's masters,
// supervisor_emp_code to an existing supervisor.
var BulkColumns = []string{"first_name", "last_name", "gender", "dob", "email", "mobile", "designation_code", "department_code",
	"location_code", "project_code", "shift_code", "supervisor_emp_code", "doj", "role"}

// BulkTemplateRow is the example row of the downloadable template.
var BulkTemplateRow = []string{"Asha", "Verma", "FEMALE", "12-04-1995", "asha@example.com", "9876543210", "OPR", "", "", "", "", "", "01-12-2026", "EMPLOYEE"}

// BulkRow is the outcome for one CSV row.
type BulkRow struct {
	Row               int               `json:"row"` // 1-based data row (header excluded)
	Name              string            `json:"name"`
	Status            string            `json:"status"` // OK | ERROR | CREATED | FAILED
	Errors            map[string]string `json:"errors,omitempty"`
	EmpCode           string            `json:"emp_code,omitempty"`
	TemporaryPassword string            `json:"temporary_password,omitempty"`
}

// BulkResult is the outcome of a preview or commit.
type BulkResult struct {
	Mode    string    `json:"mode"`
	Total   int       `json:"total"`
	Valid   int       `json:"valid"`
	Invalid int       `json:"invalid"`
	Created int       `json:"created"`
	Rows    []BulkRow `json:"rows"`
}

// BulkRefs are the look-ups used to validate a CSV: active masters by upper-cased code,
// active supervisors by employee code, and the e-mails/mobiles already in use.
type BulkRefs struct {
	Desg, Dept, Loc, Proj, Shift, Sup map[string]uuid.UUID
	Emails, Mobiles                   map[string]bool
}

// NewBulkRefs returns empty look-ups.
func NewBulkRefs() *BulkRefs {
	return &BulkRefs{Desg: map[string]uuid.UUID{}, Dept: map[string]uuid.UUID{}, Loc: map[string]uuid.UUID{}, Proj: map[string]uuid.UUID{}, Shift: map[string]uuid.UUID{},
		Sup: map[string]uuid.UUID{}, Emails: map[string]bool{}, Mobiles: map[string]bool{}}
}

// BulkImport validates (mode "preview") or creates (mode "commit") employees from a CSV.
// Each valid row is created in its own transaction, so one bad row never blocks the rest;
// the temporary passwords are returned once, in the response.
func (s *Service) BulkImport(ctx context.Context, a domain.Actor, mode string, file io.Reader) (*BulkResult, error) {
	if a.CompanyID == nil {
		return nil, ErrCompanyRequired()
	}
	cr := csv.NewReader(io.LimitReader(file, BulkMaxBytes+1))
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	recs, err := cr.ReadAll()
	if err != nil {
		return nil, domerr.Validation(map[string]string{"file": "not a valid CSV: " + err.Error()})
	}
	for _, rec := range recs {
		for _, cell := range rec {
			if strings.IndexByte(cell, 0) >= 0 {
				return nil, domerr.Validation(map[string]string{"file": "the file contains an unsupported NUL character"})
			}
		}
	}
	if len(recs) == 0 {
		return nil, domerr.Validation(map[string]string{"file": "the file is empty"})
	}
	hdr := map[string]int{}
	for i, h := range recs[0] {
		hdr[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\xef\xbb\xbf")))] = i
	}
	for _, c := range []string{"first_name", "designation_code", "doj"} {
		if _, ok := hdr[c]; !ok {
			return nil, domerr.Validation(map[string]string{"file": "missing column " + c + "; expected: " + strings.Join(BulkColumns, ",")})
		}
	}
	data := recs[1:]
	if len(data) == 0 {
		return nil, domerr.Validation(map[string]string{"file": "no data rows"})
	}
	if len(data) > BulkMaxRows {
		return nil, domerr.Validation(map[string]string{"file": "at most 500 rows per import"})
	}

	res := &BulkResult{Mode: mode, Total: len(data)}
	var inputs []*Input
	err = s.UoW.Do(ctx, a, "employee", func(ctx context.Context, tx Tx) error {
		refs, err := tx.BulkRefs(ctx)
		if err != nil {
			return err
		}
		res, inputs = validateRows(hdr, data, refs, mode)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if mode != "commit" {
		return res, nil
	}
	for i, in := range inputs {
		if in == nil {
			continue
		}
		c, err := s.Create(ctx, a, *in)
		if err != nil {
			res.Rows[i].Status = "FAILED"
			if de, ok := domerr.As(err); ok {
				res.Rows[i].Errors = map[string]string{"_": de.Message}
				for k, v := range de.Details {
					res.Rows[i].Errors[k] = v
				}
			} else {
				res.Rows[i].Errors = map[string]string{"_": "could not be created"}
			}
			res.Invalid++
			res.Valid--
			continue
		}
		res.Rows[i].Status, res.Rows[i].EmpCode, res.Rows[i].TemporaryPassword = "CREATED", c.EmpCode, c.TemporaryPassword
		res.Created++
	}
	cid := *a.CompanyID
	_ = s.UoW.Do(ctx, a, "employee", func(ctx context.Context, tx Tx) error {
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &cid, Action: "EMPLOYEE_BULK_IMPORT", EntityType: "employee", EntityID: "bulk",
			New: map[string]any{"rows": res.Total, "created": res.Created, "failed": res.Invalid}})
	})
	return res, nil
}

// validateRows checks every data row against the look-ups. It returns the per-row result
// and, aligned with it, the Input to create for each valid row (nil for invalid rows).
func validateRows(hdr map[string]int, data [][]string, refs *BulkRefs, mode string) (*BulkResult, []*Input) {
	get := func(rec []string, col string) string {
		i, ok := hdr[col]
		if !ok || i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}
	res := &BulkResult{Mode: mode, Total: len(data)}
	var inputs []*Input
	seenE, seenM := map[string]bool{}, map[string]bool{}
	for i, rec := range data {
		row := BulkRow{Row: i + 1, Name: strings.TrimSpace(get(rec, "first_name") + " " + get(rec, "last_name")), Status: "OK"}
		errs := map[string]string{}
		in := Input{FirstName: get(rec, "first_name"), LastName: get(rec, "last_name"), Gender: strings.ToUpper(get(rec, "gender")), DOB: get(rec, "dob"),
			Email: get(rec, "email"), Mobile: get(rec, "mobile"), DOJ: get(rec, "doj"), Role: strings.ToUpper(get(rec, "role"))}
		lookup := func(col string, m map[string]uuid.UUID, required bool) *uuid.UUID {
			code := strings.ToUpper(get(rec, col))
			if code == "" {
				if required {
					errs[col] = "required"
				}
				return nil
			}
			id, ok := m[code]
			if !ok {
				errs[col] = "unknown or inactive code " + get(rec, col)
				return nil
			}
			return &id
		}
		if d := lookup("designation_code", refs.Desg, true); d != nil {
			in.DesignationID = *d
		}
		in.DepartmentID = lookup("department_code", refs.Dept, false)
		in.LocationID = lookup("location_code", refs.Loc, false)
		in.ProjectID = lookup("project_code", refs.Proj, false)
		in.ShiftID = lookup("shift_code", refs.Shift, false)
		in.SupervisorID = lookup("supervisor_emp_code", refs.Sup, false)
		if in.Gender != "" && in.Gender != "MALE" && in.Gender != "FEMALE" && in.Gender != "OTHER" {
			errs["gender"] = "use MALE, FEMALE or OTHER"
		}
		if in.Role != "" && in.Role != RoleEmployee && in.Role != RoleSupervisor {
			errs["role"] = "use EMPLOYEE or SUPERVISOR"
		}
		if in.FirstName == "" {
			errs["first_name"] = "required"
		}
		if pr, perr := in.parse(true, nil); perr != nil {
			if de, ok := domerr.As(perr); ok {
				for k, v := range de.Details {
					errs[k] = v
				}
			}
		} else {
			if pr.email != nil {
				if refs.Emails[*pr.email] || seenE[*pr.email] {
					errs["email"] = "already used"
				}
				seenE[*pr.email] = true
			}
			if pr.mobile != nil {
				if refs.Mobiles[*pr.mobile] || seenM[*pr.mobile] {
					errs["mobile"] = "already used"
				}
				seenM[*pr.mobile] = true
			}
		}
		if len(errs) > 0 {
			row.Status, row.Errors = "ERROR", errs
			res.Invalid++
			inputs = append(inputs, nil)
		} else {
			res.Valid++
			inputs = append(inputs, &in)
		}
		res.Rows = append(res.Rows, row)
	}
	return res, inputs
}

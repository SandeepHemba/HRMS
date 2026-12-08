package employee

import (
	"context"
	"encoding/csv"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/audit"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
	"github.com/SandeepHemba/HRMS/shared/platform/postgres"
)

const (
	bulkMaxRows  = 500
	bulkMaxBytes = 1 << 20
)

// bulkColumns is the CSV header, in order. Extra columns are ignored; only the first six
// are required. Codes refer to the company's masters, supervisor_emp_code to an existing employee.
var bulkColumns = []string{"first_name", "last_name", "gender", "dob", "email", "mobile", "designation_code", "department_code",
	"location_code", "shift_code", "supervisor_emp_code", "doj", "role"}

// BulkRow is the outcome for one CSV row.
type BulkRow struct {
	Row               int               `json:"row"` // 1-based data row (header excluded)
	Name              string            `json:"name"`
	Status            string            `json:"status"` // OK | ERROR | CREATED | FAILED
	Errors            map[string]string `json:"errors,omitempty"`
	EmpCode           string            `json:"emp_code,omitempty"`
	TemporaryPassword string            `json:"temporary_password,omitempty"`
}

type BulkResult struct {
	Mode    string    `json:"mode"`
	Total   int       `json:"total"`
	Valid   int       `json:"valid"`
	Invalid int       `json:"invalid"`
	Created int       `json:"created"`
	Rows    []BulkRow `json:"rows"`
}

type bulkRef struct {
	desg, dept, loc, shift map[string]uuid.UUID
	sup                    map[string]uuid.UUID // active employees by emp_code
	emails, mobiles        map[string]bool
}

func (s *Service) loadRefs(ctx context.Context, tx pgx.Tx, q *db.Queries) (*bulkRef, error) {
	r := &bulkRef{desg: map[string]uuid.UUID{}, dept: map[string]uuid.UUID{}, loc: map[string]uuid.UUID{}, shift: map[string]uuid.UUID{},
		sup: map[string]uuid.UUID{}, emails: map[string]bool{}, mobiles: map[string]bool{}}
	ds, err := q.ListDesignations(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range ds {
		if d.Active {
			r.desg[strings.ToUpper(d.Code)] = d.ID
		}
	}
	deps, err := q.ListDepartments(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range deps {
		if d.Active {
			r.dept[strings.ToUpper(d.Code)] = d.ID
		}
	}
	ls, err := q.ListLocations(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range ls {
		if d.Active {
			r.loc[strings.ToUpper(d.Code)] = d.ID
		}
	}
	ss, err := q.ListShifts(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range ss {
		if d.Active {
			r.shift[strings.ToUpper(d.Code)] = d.ID
		}
	}
	rows, err := tx.Query(ctx, `SELECT e.emp_code, e.id FROM employees e JOIN users u ON u.id=e.user_id WHERE e.status='ACTIVE' AND u.role='SUPERVISOR'`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var c string
		var id uuid.UUID
		if err := rows.Scan(&c, &id); err != nil {
			rows.Close()
			return nil, err
		}
		r.sup[strings.ToUpper(c)] = id
	}
	rows.Close()
	rows, err = tx.Query(ctx, `SELECT lower(COALESCE(email::text,'')), COALESCE(mobile,'') FROM employees`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e, m string
		if err := rows.Scan(&e, &m); err != nil {
			return nil, err
		}
		if e != "" {
			r.emails[e] = true
		}
		if m != "" {
			r.mobiles[m] = true
		}
	}
	return r, rows.Err()
}

// BulkImport validates (mode "preview") or creates (mode "commit") employees from a CSV.
// Each valid row is created in its own transaction, so one bad row never blocks the rest;
// the temporary passwords are returned once, in the response.
func (s *Service) BulkImport(ctx context.Context, p middleware.Principal, mode string, file io.Reader) (*BulkResult, error) {
	if p.CompanyID == nil {
		return nil, httpx.Forbidden("a company context is required")
	}
	cr := csv.NewReader(io.LimitReader(file, bulkMaxBytes+1))
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	recs, err := cr.ReadAll()
	if err != nil {
		return nil, httpx.Validation(map[string]string{"file": "not a valid CSV: " + err.Error()})
	}
	for _, rec := range recs {
		for _, cell := range rec {
			if strings.IndexByte(cell, 0) >= 0 {
				return nil, httpx.Validation(map[string]string{"file": "the file contains an unsupported NUL character"})
			}
		}
	}
	if len(recs) == 0 {
		return nil, httpx.Validation(map[string]string{"file": "the file is empty"})
	}
	hdr := map[string]int{}
	for i, h := range recs[0] {
		hdr[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\xef\xbb\xbf")))] = i
	}
	for _, c := range []string{"first_name", "designation_code", "doj"} {
		if _, ok := hdr[c]; !ok {
			return nil, httpx.Validation(map[string]string{"file": "missing column " + c + "; expected: " + strings.Join(bulkColumns, ",")})
		}
	}
	data := recs[1:]
	if len(data) == 0 {
		return nil, httpx.Validation(map[string]string{"file": "no data rows"})
	}
	if len(data) > bulkMaxRows {
		return nil, httpx.Validation(map[string]string{"file": "at most 500 rows per import"})
	}
	get := func(rec []string, col string) string {
		i, ok := hdr[col]
		if !ok || i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}

	res := &BulkResult{Mode: mode, Total: len(data)}
	var inputs []*Input
	err = s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
		refs, err := s.loadRefs(ctx, tx, q)
		if err != nil {
			return err
		}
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
			if d := lookup("designation_code", refs.desg, true); d != nil {
				in.DesignationID = *d
			}
			in.DepartmentID = lookup("department_code", refs.dept, false)
			in.LocationID = lookup("location_code", refs.loc, false)
			in.ShiftID = lookup("shift_code", refs.shift, false)
			in.SupervisorID = lookup("supervisor_emp_code", refs.sup, false)
			if in.Gender != "" && in.Gender != "MALE" && in.Gender != "FEMALE" && in.Gender != "OTHER" {
				errs["gender"] = "use MALE, FEMALE or OTHER"
			}
			if in.Role != "" && in.Role != "EMPLOYEE" && in.Role != "SUPERVISOR" {
				errs["role"] = "use EMPLOYEE or SUPERVISOR"
			}
			if in.FirstName == "" {
				errs["first_name"] = "required"
			}
			if pr, perr := in.parse(true, nil); perr != nil {
				var he *httpx.Error
				if errors.As(perr, &he) {
					for k, v := range he.Details {
						errs[k] = v
					}
				}
			} else {
				if pr.email != nil {
					if refs.emails[*pr.email] || seenE[*pr.email] {
						errs["email"] = "already used"
					}
					seenE[*pr.email] = true
				}
				if pr.mobile != nil {
					if refs.mobiles[*pr.mobile] || seenM[*pr.mobile] {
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
		return nil
	})
	if err != nil {
		return nil, postgres.MapError(err, "employee")
	}
	if mode != "commit" {
		return res, nil
	}
	for i, in := range inputs {
		if in == nil {
			continue
		}
		c, err := s.Create(ctx, p, *in)
		if err != nil {
			res.Rows[i].Status = "FAILED"
			var he *httpx.Error
			if errors.As(err, &he) {
				res.Rows[i].Errors = map[string]string{"_": he.Message}
				for k, v := range he.Details {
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
	cid := *p.CompanyID
	_ = s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		return audit.Record(ctx, q, audit.Entry{CompanyID: &cid, Action: "EMPLOYEE_BULK_IMPORT", EntityType: "employee", EntityID: "bulk",
			New: map[string]any{"rows": res.Total, "created": res.Created, "failed": res.Invalid}})
	})
	return res, nil
}

func (h *Handler) bulkImport(c *gin.Context) {
	mode := c.DefaultQuery("mode", "preview")
	if mode != "preview" && mode != "commit" {
		httpx.Fail(c, httpx.Validation(map[string]string{"mode": "use preview or commit"}))
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, bulkMaxBytes+4096)
	fh, err := c.FormFile("file")
	if err != nil {
		httpx.Fail(c, httpx.Validation(map[string]string{"file": "attach a CSV file in the 'file' field"}))
		return
	}
	f, err := fh.Open()
	if err != nil {
		httpx.Fail(c, httpx.Validation(map[string]string{"file": "unreadable"}))
		return
	}
	defer f.Close()
	out, err := h.Svc.BulkImport(c.Request.Context(), middleware.PrincipalFrom(c), mode, f)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	if mode == "commit" {
		c.Header("Cache-Control", "no-store")
	}
	c.JSON(http.StatusOK, out)
}

// BulkTemplate is the downloadable CSV header with one example row.
func (h *Handler) bulkTemplate(c *gin.Context) {
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="employee-import-template.csv"`)
	w := csv.NewWriter(c.Writer)
	_ = w.Write(bulkColumns)
	_ = w.Write([]string{"Asha", "Verma", "FEMALE", "1995-04-12", "asha@example.com", "9876543210", "OPR", "", "", "", "", "2026-12-01", "EMPLOYEE"})
	w.Flush()
}

package attendance

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/events"

	"github.com/SandeepHemba/HRMS/shared/timeutil"
)

// Bulk-import limits.
const (
	ImportMaxRows  = 1000
	ImportMaxBytes = 2 << 20
)

// ImportColumns is the CSV header of the client attendance sheet.
var ImportColumns = []string{"employee_id", "date", "status", "in_time", "out_time", "client_reference", "remarks"}

// ImportTemplateRow is the example row of the template.
var ImportTemplateRow = []string{"ENG2600002", "05-03-2026", "PRESENT", "09:00 AM", "06:00 PM", "TS-1042", "Client timesheet"}

// AdminEntryInput is an admin's entry or override of one employee-day.
type AdminEntryInput struct {
	EmployeeID      uuid.UUID  `json:"employee_id" binding:"required"`
	BusinessDate    string     `json:"business_date" binding:"required"`
	Status          string     `json:"status" binding:"required"`
	InTime          *time.Time `json:"in_time"`
	OutTime         *time.Time `json:"out_time"`
	Reason          string     `json:"reason" binding:"required,max=500"`
	ClientReference string     `json:"client_reference" binding:"max=200"`
}

func requireAdmin(a domain.Actor) error {
	if a.Role != RoleCompanyAdmin || a.CompanyID == nil {
		return domerr.Forbidden("only a company admin can enter or import attendance for anyone")
	}
	return nil
}

// checkAdminDate allows any past date (no look-back cap); never the future or before joining.
func (s *Service) checkAdminDate(bd time.Time, co Company, doj time.Time) error {
	today := dateOnly(s.Now().In(companyLoc(co)))
	switch {
	case bd.After(today):
		return domerr.Validation(map[string]string{"business_date": "cannot be in the future"})
	case doj.After(bd):
		return domerr.Validation(map[string]string{"business_date": "before the employee's date of joining"})
	}
	return nil
}

// checkManualTimes applies the time rules shared by every manual entry.
func (s *Service) checkManualTimes(m ManualDay, co Company) error {
	if m.In == nil {
		return nil
	}
	if m.In.In(companyLoc(co)).Format(DateLayout) != m.BusinessDate.Format(DateLayout) {
		return domerr.Validation(map[string]string{"in_time": "must fall on the business date"})
	}
	if m.Out.Sub(*m.In) > 24*time.Hour {
		return domerr.Validation(map[string]string{"out_time": "must be within 24 hours of the in time"})
	}
	if lim := s.Now().Add(5 * time.Minute); m.In.After(lim) || m.Out.After(lim) {
		return domerr.Validation(map[string]string{"out_time": "cannot be in the future"})
	}
	return nil
}

// afterManual publishes the event and audit entry of an applied manual day.
func (s *Service) afterManual(ctx context.Context, tx Tx, emp Employee, m ManualDay, prev DailyRecord, auditAction string) error {
	if err := s.teamEvent(ctx, tx, emp, m.BusinessDate, events.SubjectAttOverridden, m.Status, m.Reason); err != nil {
		return err
	}
	return tx.Audit(ctx, domain.AuditEntry{CompanyID: &emp.CompanyID, Action: auditAction, EntityType: "att_daily",
		EntityID: emp.ID.String() + "/" + m.BusinessDate.Format(DateLayout), Previous: map[string]any{"status": prev.Status, "source": prev.Source},
		New: map[string]any{"status": m.Status, "source": m.Source}, Reason: m.Reason})
}

// AdminEntry adds or overrides one day of any employee of the tenant, on any past date.
func (s *Service) AdminEntry(ctx context.Context, a domain.Actor, in AdminEntryInput) (*TeamEntryResult, error) {
	if err := requireAdmin(a); err != nil {
		return nil, err
	}
	var out TeamEntryResult
	err := s.UoW.Do(ctx, a, "attendance entry", func(ctx context.Context, tx Tx) error {
		emp, err := tx.EmployeeByID(ctx, in.EmployeeID)
		if err != nil {
			return err
		}
		co, err := tx.Company(ctx, emp.CompanyID)
		if err != nil {
			return err
		}
		bd, perr := time.Parse(DateLayout, in.BusinessDate)
		if perr != nil {
			return domerr.Validation(map[string]string{"business_date": "use YYYY-MM-DD"})
		}
		if err := s.checkAdminDate(bd, co, emp.DOJ); err != nil {
			return err
		}
		m := ManualDay{CompanyID: emp.CompanyID, EmployeeID: emp.ID, BusinessDate: bd, Status: in.Status, In: in.InTime, Out: in.OutTime,
			Source: SourceAdminOverride, Reason: strings.TrimSpace(in.Reason), ClientReference: strings.TrimSpace(in.ClientReference), ActorID: a.UserID}
		if err := ValidateManualDay(m); err != nil {
			return err
		}
		if err := s.checkManualTimes(m, co); err != nil {
			return err
		}
		prev, _ := tx.DailyOn(ctx, emp.ID, bd)
		action, err := RecordManualDay(ctx, tx, m)
		if err != nil {
			return err
		}
		if err := s.afterManual(ctx, tx, emp, m, prev, "ATTENDANCE_ADMIN_OVERRIDE"); err != nil {
			return err
		}
		v, err := viewOf(ctx, tx, emp, bd)
		out = TeamEntryResult{Action: action, Day: v}
		return err
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ---------------------------------------------------------------------------
// Bulk client upload
// ---------------------------------------------------------------------------

// ImportRowResult is the outcome for one CSV row.
type ImportRowResult struct {
	Row          int               `json:"row"` // 1-based data row (header excluded)
	EmployeeCode string            `json:"employee_id"`
	EmployeeName string            `json:"name,omitempty"`
	Date         string            `json:"date"`
	Status       string            `json:"status"`
	State        string            `json:"state"`            // OK | ERROR
	Action       string            `json:"action,omitempty"` // ADD | UPDATE | UNCHANGED (valid rows)
	Applied      bool              `json:"applied"`          // true only after a commit changed the day
	Errors       map[string]string `json:"errors,omitempty"`
}

// ImportResult is the outcome of a preview or commit.
type ImportResult struct {
	Mode      string            `json:"mode"`
	Total     int               `json:"total"`
	Valid     int               `json:"valid"`
	Invalid   int               `json:"invalid"`
	Added     int               `json:"added"`
	Updated   int               `json:"updated"`
	Unchanged int               `json:"unchanged"`
	Rows      []ImportRowResult `json:"rows"`
}

// parseClock reads a time cell: RFC 3339, "YYYY-MM-DD HH:MM" or "HH:MM[:SS]" on the business date (company zone).
func parseClock(cell string, bd time.Time, loc *time.Location) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, cell); err == nil {
		return t, nil
	}
	if t, err := time.ParseInLocation("2006-01-02 15:04", cell, loc); err == nil {
		return t, nil
	}
	if t, err := time.ParseInLocation(timeutil.DisplayDateLayout+" "+timeutil.DisplayTimeLayout, strings.ToUpper(cell), loc); err == nil {
		return t, nil
	}
	for _, layout := range []string{"15:04", "15:04:05", "3:04 PM", "3:04PM"} {
		if t, err := time.Parse(layout, strings.ToUpper(cell)); err == nil {
			return time.Date(bd.Year(), bd.Month(), bd.Day(), t.Hour(), t.Minute(), t.Second(), 0, loc), nil
		}
	}
	return time.Time{}, fmt.Errorf("use hh:mm AM/PM or DD-MM-YYYY hh:mm AM/PM")
}

// ReadImport parses and bounds a client CSV, returning the header index and data rows.
func ReadImport(file io.Reader) (map[string]int, [][]string, error) {
	cr := csv.NewReader(io.LimitReader(file, ImportMaxBytes+1))
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	recs, err := cr.ReadAll()
	if err != nil {
		return nil, nil, domerr.Validation(map[string]string{"file": "not a valid CSV: " + err.Error()})
	}
	for _, rec := range recs {
		for _, cell := range rec {
			if strings.IndexByte(cell, 0) >= 0 {
				return nil, nil, domerr.Validation(map[string]string{"file": "the file contains an unsupported NUL character"})
			}
		}
	}
	if len(recs) == 0 {
		return nil, nil, domerr.Validation(map[string]string{"file": "the file is empty"})
	}
	hdr := map[string]int{}
	for i, h := range recs[0] {
		hdr[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\xef\xbb\xbf")))] = i
	}
	for _, c := range []string{"employee_id", "date", "status"} {
		if _, ok := hdr[c]; !ok {
			return nil, nil, domerr.Validation(map[string]string{"file": "missing column " + c + "; expected: " + strings.Join(ImportColumns, ",")})
		}
	}
	data := recs[1:]
	if len(data) == 0 {
		return nil, nil, domerr.Validation(map[string]string{"file": "no data rows"})
	}
	if len(data) > ImportMaxRows {
		return nil, nil, domerr.Validation(map[string]string{"file": fmt.Sprintf("at most %d rows per upload", ImportMaxRows)})
	}
	return hdr, data, nil
}

// Import validates (mode "preview") or applies (mode "commit") a client attendance sheet.
// Preview and commit share one pass over the rows, so what is previewed is exactly what is
// applied. Commit writes every valid row in one transaction; rows that would change nothing
// (UNCHANGED) are skipped, which makes re-uploading the same sheet idempotent.
func (s *Service) Import(ctx context.Context, a domain.Actor, mode string, file io.Reader, defaultReason string) (*ImportResult, error) {
	if err := requireAdmin(a); err != nil {
		return nil, err
	}
	if mode != "preview" && mode != "commit" {
		return nil, domerr.Validation(map[string]string{"mode": "use preview or commit"})
	}
	hdr, data, err := ReadImport(file)
	if err != nil {
		return nil, err
	}
	defaultReason = strings.TrimSpace(defaultReason)
	get := func(rec []string, col string) string {
		if i, ok := hdr[col]; ok && i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
		return ""
	}
	res := &ImportResult{Mode: mode, Total: len(data), Rows: make([]ImportRowResult, 0, len(data))}
	err = s.UoW.Do(ctx, a, "attendance import", func(ctx context.Context, tx Tx) error {
		co, err := tx.Company(ctx, *a.CompanyID)
		if err != nil {
			return err
		}
		loc := companyLoc(co)
		emps := map[string]*Employee{}
		seen := map[string]int{}
		for i, rec := range data {
			row := ImportRowResult{Row: i + 1, EmployeeCode: get(rec, "employee_id"), Date: get(rec, "date"), Status: strings.ToUpper(get(rec, "status")), State: "OK"}
			errs := map[string]string{}
			var emp *Employee
			if row.EmployeeCode == "" {
				errs["employee_id"] = "required"
			} else {
				key := strings.ToUpper(row.EmployeeCode)
				e, ok := emps[key]
				if !ok {
					var found Employee
					var ferr error
					if id, perr := uuid.Parse(row.EmployeeCode); perr == nil {
						found, ferr = tx.EmployeeByID(ctx, id)
					} else {
						found, ferr = tx.EmployeeByCode(ctx, row.EmployeeCode)
					}
					if ferr == nil {
						e = &found
					}
					emps[key] = e
				}
				if e == nil {
					errs["employee_id"] = "no such employee in this company"
				} else {
					emp = e
					row.EmployeeName = strings.TrimSpace(e.FirstName + " " + e.LastName)
				}
			}
			bd, perr := timeutil.ParseDate(row.Date)
			if perr == nil {
				row.Date = bd.Format(DateLayout) // the response stays ISO
			}
			if perr != nil {
				errs["date"] = "use DD-MM-YYYY"
			} else if emp != nil {
				if err := s.checkAdminDate(bd, co, emp.DOJ); err != nil {
					errs["date"] = "not allowed"
					if de, ok := domerr.As(err); ok {
						errs["date"] = de.Details["business_date"]
					}
				}
			}
			reason := get(rec, "remarks")
			if r := get(rec, "reason"); r != "" {
				reason = r
			}
			if reason == "" {
				reason = defaultReason
			}
			m := ManualDay{Status: row.Status, Source: SourceClientImport, Reason: reason, ClientReference: get(rec, "client_reference"), ActorID: a.UserID}
			if emp != nil {
				m.CompanyID, m.EmployeeID = emp.CompanyID, emp.ID
			}
			if perr == nil {
				m.BusinessDate = bd
				for col, dst := range map[string]**time.Time{"in_time": &m.In, "out_time": &m.Out} {
					if cell := get(rec, col); cell != "" {
						t, terr := parseClock(cell, bd, loc)
						if terr != nil {
							errs[col] = terr.Error()
							continue
						}
						*dst = &t
					}
				}
				// an out time earlier than the in time on a clock-only sheet is the next morning (night shift)
				if m.In != nil && m.Out != nil && m.Out.Before(*m.In) && !strings.ContainsAny(get(rec, "out_time"), "-T") {
					o := m.Out.AddDate(0, 0, 1)
					m.Out = &o
				}
			}
			if verr := ValidateManualDay(m); verr != nil {
				if de, ok := domerr.As(verr); ok {
					for k, v := range de.Details {
						if _, dup := errs[k]; !dup {
							errs[k] = v
						}
					}
				}
			}
			if len(errs) == 0 {
				if err := s.checkManualTimes(m, co); err != nil {
					if de, ok := domerr.As(err); ok {
						for k, v := range de.Details {
							errs[k] = v
						}
					}
				}
			}
			if len(errs) == 0 {
				key := emp.ID.String() + "/" + row.Date
				if first, dup := seen[key]; dup {
					errs["date"] = fmt.Sprintf("duplicate of row %d (same employee and date)", first)
				} else {
					seen[key] = row.Row
				}
			}
			if len(errs) > 0 {
				row.State, row.Errors = "ERROR", errs
				res.Invalid++
				res.Rows = append(res.Rows, row)
				continue
			}
			prev, perr2 := tx.DailyOn(ctx, emp.ID, bd)
			switch {
			case perr2 != nil:
				row.Action = "ADD"
			case prev.Source != "" && prev.Source != SourcePunch && prev.Status == m.Status && sameTime(prev.FirstIn, m.In) && sameTime(prev.LastOut, m.Out):
				row.Action = "UNCHANGED"
			default:
				row.Action = "UPDATE"
			}
			res.Valid++
			switch row.Action {
			case "ADD":
				res.Added++
			case "UPDATE":
				res.Updated++
			default:
				res.Unchanged++
			}
			if mode == "commit" && row.Action != "UNCHANGED" {
				if _, err := RecordManualDay(ctx, tx, m); err != nil {
					return err
				}
				if err := s.afterManual(ctx, tx, *emp, m, prev, "ATTENDANCE_IMPORT"); err != nil {
					return err
				}
				row.Applied = true
			}
			res.Rows = append(res.Rows, row)
		}
		if mode == "commit" && res.Added+res.Updated > 0 {
			return tx.Audit(ctx, domain.AuditEntry{CompanyID: a.CompanyID, Action: "ATTENDANCE_BULK_IMPORT", EntityType: "att_daily", EntityID: "bulk",
				New: map[string]any{"rows": res.Total, "added": res.Added, "updated": res.Updated, "unchanged": res.Unchanged, "invalid": res.Invalid}})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

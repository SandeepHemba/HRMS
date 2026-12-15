package payroll

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// ExportTx is the persistence behind the statutory exports.
type ExportTx interface {
	// ExportRows returns every item of a run with the stored encrypted bank account of the
	// employee, ordered by employee code.
	ExportRows(ctx context.Context, runID uuid.UUID) ([]ExportRow, error)
}

// ExportRow is one payroll item as the report builders need it.
type ExportRow struct {
	ID, EmpID               uuid.UUID
	Code, Name              string
	PaidDays, LOPDays       float64
	Gross, Deduct, Net, TDS int64
	Snapshot                []byte
	EncryptedAccount        *string // hex of the field-cipher blob
	Status                  string
	ExitDate                *time.Time
	Payout                  string // PAYABLE, ON_HOLD or RELEASED
	ProjectID               *uuid.UUID
}

type exItem struct {
	EmpID                   uuid.UUID
	Code, Name              string
	PaidDays, LOPDays       float64
	Gross, Deduct, Net, TDS int64
	Snap                    map[string]any
	Lines                   []LineView
	Account                 string
	Status                  string
	ExitDate                *time.Time
	Payout                  string
}

func (e exItem) s(k string) string { v, _ := e.Snap[k].(string); return v }
func (e exItem) n(k string) int64  { v, _ := e.Snap[k].(float64); return int64(v) }
func (e exItem) sub(k, f string) int64 {
	m, _ := e.Snap[k].(map[string]any)
	v, _ := m[f].(float64)
	return int64(v)
}
func (e exItem) line(code string) int64 {
	var total int64 // a code can repeat: missed-attendance pay of two months is two lines
	for _, l := range e.Lines {
		if l.Code == code {
			total += l.AmountPaise
		}
	}
	return total
}

// BuildExport assembles the report tables for a run: register, statutory or tds-24q.
func (s *Service) BuildExport(ctx context.Context, a domain.Actor, runID uuid.UUID, typ, format string) (tables []Table, base string, err error) {
	return s.BuildExportFor(ctx, a, runID, typ, format, nil)
}

// BuildExportFor is BuildExport limited to the employees of one project (nil: everyone). The file name carries the
// filter so a project file is never mistaken for the whole run.
func (s *Service) BuildExportFor(ctx context.Context, a domain.Actor, runID uuid.UUID, typ, format string, project *uuid.UUID) (tables []Table, base string, err error) {
	switch typ {
	case "register", "bank-advice", "statutory", "tds-24q", "epf-ecr", "esic", "pt-lwf":
	default:
		return nil, "", domerr.NotFound("unknown export type")
	}
	err = s.do(ctx, a, "payroll export", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		run, err := tx.Run(ctx, runID)
		if err != nil {
			return err
		}
		if run.Status == "DRAFT" {
			return domerr.Conflict("process the run before downloading reports")
		}
		base = fmt.Sprintf("%s-%d-%02d", typ, run.PayYear, run.PayMonth)
		if project != nil {
			base += "-project"
		}
		rows, err := tx.ExportRows(ctx, runID)
		if err != nil {
			return err
		}
		var items []exItem
		for _, r := range rows {
			if project != nil && (r.ProjectID == nil || *r.ProjectID != *project) {
				continue
			}
			it := exItem{EmpID: r.EmpID, Code: r.Code, Name: r.Name, PaidDays: r.PaidDays, LOPDays: r.LOPDays, Gross: r.Gross, Deduct: r.Deduct, Net: r.Net, TDS: r.TDS,
				Status: r.Status, ExitDate: r.ExitDate, Payout: r.Payout}
			_ = json.Unmarshal(r.Snapshot, &it.Snap)
			if r.EncryptedAccount != nil && s.Cipher != nil {
				if blob, e := hex.DecodeString(*r.EncryptedAccount); e == nil {
					if pt, e := s.Cipher.Decrypt(blob, []byte("employee_payroll_profiles.bank_account:"+it.EmpID.String())); e == nil {
						it.Account = string(pt)
					}
				}
			}
			if it.Lines, err = tx.ItemLines(ctx, r.ID); err != nil {
				return err
			}
			items = append(items, it)
		}
		switch typ {
		case "register":
			tables = []Table{registerTable(items)}
		case "bank-advice":
			tables = []Table{bankAdviceTable(items, run)}
		case "statutory":
			tables = statutoryTables(items, run)
		case "epf-ecr":
			tables = []Table{ecrTable(items)}
		case "esic":
			tables = []Table{esicTable(items, run)}
		case "pt-lwf":
			tables = ptLwfTables(items)
		default:
			tables = []Table{tdsTable(items, run)}
		}
		return audit(ctx, tx, cid, "payroll.export", "payroll_run", runID.String(), nil, map[string]string{"type": typ, "format": format}, "")
	})
	return
}

func registerTable(items []exItem) Table {
	// dynamic head columns in first-seen order
	var earn, ded []string
	names := map[string]string{}
	seen := map[string]bool{}
	for _, it := range items {
		for _, l := range it.Lines {
			if seen[l.Code] {
				continue
			}
			seen[l.Code] = true
			names[l.Code] = l.Name
			switch l.Type {
			case "EARNING":
				earn = append(earn, l.Code)
			case "DEDUCTION":
				ded = append(ded, l.Code)
			}
		}
	}
	t := Table{Name: "Payroll Register", Header: []string{"Emp Code", "Name", "Designation", "Department", "Paid Days", "LOP Days"}}
	for _, c := range earn {
		t.Header = append(t.Header, names[c])
	}
	t.Header = append(t.Header, "Gross")
	for _, c := range ded {
		t.Header = append(t.Header, names[c])
	}
	t.Header = append(t.Header, "Total Deductions", "Net Pay", "Bank", "Account No", "IFSC")
	for _, it := range items {
		r := []Cell{T(it.Code), T(it.Name), T(it.s("designation")), T(it.s("department")), N(fmt.Sprintf("%.1f", it.PaidDays)), N(fmt.Sprintf("%.1f", it.LOPDays))}
		for _, c := range earn {
			r = append(r, NR(it.line(c)))
		}
		r = append(r, NR(it.Gross))
		for _, c := range ded {
			r = append(r, NR(it.line(c)))
		}
		r = append(r, NR(it.Deduct), NR(it.Net), T(it.s("bank_name")), T(it.Account), T(it.s("ifsc")))
		t.Rows = append(t.Rows, r)
	}
	// totals row
	tot := make([]Cell, len(t.Header))
	tot[1] = T("TOTAL")
	for ci := 6; ci < len(t.Header)-3; ci++ {
		var sum int64
		for _, r := range t.Rows {
			sum += parseRupees(r[ci].S)
		}
		tot[ci] = NR(sum)
	}
	t.Rows = append(t.Rows, tot)
	return t
}

func parseRupees(s string) int64 {
	var neg bool
	if strings.HasPrefix(s, "-") {
		neg, s = true, s[1:]
	}
	var r, p int64
	fmt.Sscanf(s, "%d.%d", &r, &p)
	v := r*100 + p
	if neg {
		return -v
	}
	return v
}

// bankAdviceTable is the transfer list a bank needs: one row per payslip with money to pay. Employees
// without bank details stay on it, so that the total matches the run.
func bankAdviceTable(items []exItem, run RunView) Table {
	t := Table{Name: "Bank Transfer Advice", Header: []string{"Emp Code", "Beneficiary Name", "Bank", "IFSC", "Account No", "Amount", "Narration"}}
	narration := fmt.Sprintf("SALARY %s %d", strings.ToUpper(time.Month(run.PayMonth).String()[:3]), run.PayYear)
	var total int64
	for _, it := range items {
		// a held salary must not reach the bank; a released one was paid on its own or is in a later run
		if it.Net <= 0 || (it.Payout != "" && it.Payout != PayoutPayable) {
			continue
		}
		t.Rows = append(t.Rows, []Cell{T(it.Code), T(it.Name), T(it.s("bank_name")), T(it.s("ifsc")), T(it.Account), NR(it.Net), T(narration)})
		total += it.Net
	}
	t.Rows = append(t.Rows, []Cell{T(""), T("TOTAL"), {}, {}, {}, NR(total), {}})
	return t
}

func statutoryTables(items []exItem, run RunView) []Table {
	pt := Table{Name: "Professional Tax", Header: []string{"State Code", "Emp Code", "Name", "Gross", "PT"}}
	lwf := Table{Name: "LWF", Header: []string{"State Code", "Emp Code", "Name", "Employee", "Employer"}}
	var tPT int64
	for _, it := range items {
		if v := it.line("PT"); v > 0 {
			pt.Rows = append(pt.Rows, []Cell{T(it.s("state_code")), T(it.Code), T(it.Name), NR(it.Gross), NR(v)})
			tPT += v
		}
		if it.line("LWF_EE") > 0 || it.line("LWF_ER") > 0 {
			lwf.Rows = append(lwf.Rows, []Cell{T(it.s("state_code")), T(it.Code), T(it.Name), NR(it.line("LWF_EE")), NR(it.line("LWF_ER"))})
		}
	}
	sort.SliceStable(pt.Rows, func(i, j int) bool { return pt.Rows[i][0].S < pt.Rows[j][0].S })
	pt.Rows = append(pt.Rows, []Cell{T(""), T(""), T("TOTAL"), {}, NR(tPT)})
	return []Table{ecrTable(items), esicTable(items, run), pt, lwf}
}

func tdsTable(items []exItem, run RunView) Table {
	fy, _ := FinancialYear(run.PayYear, run.PayMonth)
	t := Table{Name: "TDS 24Q Form16B", Header: []string{"Emp Code", "Name", "PAN", "Financial Year", "Regime", "Month", "Taxable Gross (Month)", "TDS Deducted (Month)", "Taxable Gross (YTD incl. month)",
		"TDS (YTD incl. month)", "Projected Annual Gross", "Projected Taxable Income", "Projected Annual Tax"}}
	month := time.Date(run.PayYear, time.Month(run.PayMonth), 1, 0, 0, 0, 0, time.UTC).Format("Jan-2006")
	var tm, ty int64
	for _, it := range items {
		taxable := it.n("taxable_gross_paise")
		t.Rows = append(t.Rows, []Cell{T(it.Code), T(it.Name), T(it.s("pan")), T(fy), T(it.s("regime")), T(month), NR(taxable), NR(it.TDS),
			NR(it.n("ytd_gross_paise") + taxable), NR(it.n("ytd_tds_paise") + it.TDS), NR(it.sub("tds", "projected_gross_paise")), NR(it.sub("tds", "taxable_paise")), NR(it.sub("tds", "annual_tax_paise"))})
		tm += it.TDS
		ty += it.n("ytd_tds_paise") + it.TDS
	}
	t.Rows = append(t.Rows, []Cell{T(""), T("TOTAL"), {}, {}, {}, {}, {}, NR(tm), {}, NR(ty), {}, {}, {}})
	return t
}

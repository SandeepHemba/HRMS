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
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

type exItem struct {
	EmpID                   uuid.UUID
	Code, Name              string
	PaidDays, LOPDays       float64
	Gross, Deduct, Net, TDS int64
	Snap                    map[string]any
	Lines                   []LineView
	Account                 string
}

func (e exItem) s(k string) string { v, _ := e.Snap[k].(string); return v }
func (e exItem) n(k string) int64  { v, _ := e.Snap[k].(float64); return int64(v) }
func (e exItem) sub(k, f string) int64 {
	m, _ := e.Snap[k].(map[string]any)
	v, _ := m[f].(float64)
	return int64(v)
}
func (e exItem) line(code string) int64 {
	for _, l := range e.Lines {
		if l.Code == code {
			return l.AmountPaise
		}
	}
	return 0
}

// BuildExport assembles the report tables for a run: register, statutory or tds-24q.
func (s *Service) BuildExport(ctx context.Context, p middleware.Principal, runID uuid.UUID, typ string) (tables []Table, base string, err error) {
	if typ != "register" && typ != "statutory" && typ != "tds-24q" {
		return nil, "", httpx.NotFound("unknown export type")
	}
	err = s.tx(ctx, p, "payroll export", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		run, err := scanRun(tx.QueryRow(ctx, `SELECT `+runCols+` FROM payroll_runs WHERE id=$1 AND company_id=$2`, runID, cid))
		if err != nil {
			return err
		}
		if run.Status == "DRAFT" {
			return httpx.Conflict("process the run before downloading reports")
		}
		base = fmt.Sprintf("%s-%d-%02d", typ, run.PayYear, run.PayMonth)
		rows, err := tx.Query(ctx, `SELECT i.id, i.employee_id, e.emp_code, trim(e.first_name || ' ' || e.last_name), i.paid_days::float8, i.lop_days::float8, i.gross_paise,
				i.total_deductions_paise, i.net_paise, i.tds_paise, i.snapshot, p.bank_account_enc
			FROM payroll_items i JOIN employees e ON e.id=i.employee_id LEFT JOIN employee_payroll_profiles p ON p.employee_id=i.employee_id
			WHERE i.run_id=$1 ORDER BY e.emp_code`, runID)
		if err != nil {
			return err
		}
		var items []exItem
		var ids []uuid.UUID
		for rows.Next() {
			var it exItem
			var id uuid.UUID
			var snap []byte
			var enc *string
			if err := rows.Scan(&id, &it.EmpID, &it.Code, &it.Name, &it.PaidDays, &it.LOPDays, &it.Gross, &it.Deduct, &it.Net, &it.TDS, &snap, &enc); err != nil {
				rows.Close()
				return err
			}
			_ = json.Unmarshal(snap, &it.Snap)
			if enc != nil && s.Cipher != nil {
				if blob, e := hex.DecodeString(*enc); e == nil {
					if pt, e := s.Cipher.Decrypt(blob, []byte("employee_payroll_profiles.bank_account:"+it.EmpID.String())); e == nil {
						it.Account = string(pt)
					}
				}
			}
			items = append(items, it)
			ids = append(ids, id)
		}
		rows.Close()
		for i := range items {
			if items[i].Lines, err = loadLines(ctx, tx, ids[i]); err != nil {
				return err
			}
		}
		switch typ {
		case "register":
			tables = []Table{registerTable(items)}
		case "statutory":
			tables = statutoryTables(items)
		default:
			tables = []Table{tdsTable(items, run)}
		}
		return nil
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

func statutoryTables(items []exItem) []Table {
	ecr := Table{Name: "EPF ECR", Header: []string{"UAN", "Member Name", "Gross Wages", "EPF Wages", "EPS Wages", "EDLI Wages", "EPF Contribution (EE)", "EPS Contribution", "EPF Diff (ER)", "NCP Days", "Refund of Advances"}}
	esic := Table{Name: "ESIC", Header: []string{"IP Number", "IP Name", "No of Days", "Total Monthly Wages", "Employee Contribution", "Employer Contribution"}}
	pt := Table{Name: "Professional Tax", Header: []string{"State Code", "Emp Code", "Name", "Gross", "PT"}}
	lwf := Table{Name: "LWF", Header: []string{"State Code", "Emp Code", "Name", "Employee", "Employer"}}
	var tEE, tER, tEPS, tESIEE, tESIER, tPT int64
	for _, it := range items {
		epfWage := it.sub("epf", "wage")
		if epfWage > 0 {
			eps := it.sub("epf", "eps")
			capped := it.n("pf_wage_paise")
			if capped > 1500000 {
				capped = 1500000
			}
			ecr.Rows = append(ecr.Rows, []Cell{T(it.s("uan")), T(it.Name), NR(it.Gross), NR(it.n("pf_wage_paise")), NR(capped), NR(capped),
				NR(it.sub("epf", "ee")), NR(eps), NR(it.sub("epf", "epf_er")), N(fmt.Sprintf("%.1f", it.LOPDays)), NR(0)})
			tEE += it.sub("epf", "ee")
			tEPS += eps
			tER += it.sub("epf", "epf_er")
		}
		if ee := it.line("ESI_EE"); ee > 0 || it.line("ESI_ER") > 0 {
			esic.Rows = append(esic.Rows, []Cell{T(it.s("esic_no")), T(it.Name), N(fmt.Sprintf("%.0f", it.PaidDays)), NR(it.n("esi_wage_paise")), NR(ee), NR(it.line("ESI_ER"))})
			tESIEE += ee
			tESIER += it.line("ESI_ER")
		}
		if v := it.line("PT"); v > 0 {
			pt.Rows = append(pt.Rows, []Cell{T(it.s("state_code")), T(it.Code), T(it.Name), NR(it.Gross), NR(v)})
			tPT += v
		}
		if it.line("LWF_EE") > 0 || it.line("LWF_ER") > 0 {
			lwf.Rows = append(lwf.Rows, []Cell{T(it.s("state_code")), T(it.Code), T(it.Name), NR(it.line("LWF_EE")), NR(it.line("LWF_ER"))})
		}
	}
	sort.SliceStable(pt.Rows, func(i, j int) bool { return pt.Rows[i][0].S < pt.Rows[j][0].S })
	ecr.Rows = append(ecr.Rows, []Cell{T(""), T("TOTAL"), {}, {}, {}, {}, NR(tEE), NR(tEPS), NR(tER), {}, {}})
	esic.Rows = append(esic.Rows, []Cell{T(""), T("TOTAL"), {}, {}, NR(tESIEE), NR(tESIER)})
	pt.Rows = append(pt.Rows, []Cell{T(""), T(""), T("TOTAL"), {}, NR(tPT)})
	return []Table{ecr, esic, pt, lwf}
}

func tdsTable(items []exItem, run RunView) Table {
	fy, _ := financialYear(run.PayYear, run.PayMonth)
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

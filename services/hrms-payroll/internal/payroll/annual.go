package payroll

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/go-pdf/fpdf"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

var annualFYRe = regexp.MustCompile(`^(\d{4})-(\d{2})$`)

// parseFY turns "2026-27" into the first and last pay month as year*100+month (202604, 202703).
func parseFY(fy string) (from, to int, err error) {
	m := annualFYRe.FindStringSubmatch(fy)
	if m == nil {
		return 0, 0, httpx.Validation(map[string]string{"fy": "use a financial year like 2026-27"})
	}
	y, _ := strconv.Atoi(m[1])
	yy, _ := strconv.Atoi(m[2])
	if (y+1)%100 != yy || y < 2000 || y > 2200 {
		return 0, 0, httpx.Validation(map[string]string{"fy": "the second year must follow the first, e.g. 2026-27"})
	}
	return y*100 + 4, (y+1)*100 + 3, nil
}

// ---------------------------------------------------------------------------
// Statutory bonus register
// ---------------------------------------------------------------------------

// BonusRegister lists, for every employee paid in the financial year, the statutory bonus accrued
// by payroll (the BONUS_ACCRUAL employer line) and the bonus actually paid (the BONUS earning head).
func (s *Service) BonusRegister(ctx context.Context, p middleware.Principal, fy, format string) (t Table, base string, err error) {
	from, to, err := parseFY(fy)
	if err != nil {
		return t, "", err
	}
	err = s.tx(ctx, p, "bonus register", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		rows, err := tx.Query(ctx, `SELECT e.emp_code, trim(e.first_name || ' ' || e.last_name), COALESCE(d.name,''),
				count(DISTINCT i.id),
				count(DISTINCT i.id) FILTER (WHERE l.head_code='BONUS_ACCRUAL' AND l.amount_paise>0),
				COALESCE(sum(l.amount_paise) FILTER (WHERE l.head_code='BONUS_ACCRUAL'),0)::bigint,
				COALESCE(sum(l.amount_paise) FILTER (WHERE l.head_code='BONUS' AND l.head_type='EARNING'),0)::bigint
			FROM payroll_items i
			JOIN payroll_runs r ON r.id=i.run_id AND r.company_id=i.company_id
			JOIN employees e ON e.id=i.employee_id AND e.company_id=i.company_id
			LEFT JOIN designations d ON d.id=e.designation_id AND d.company_id=e.company_id
			LEFT JOIN payroll_item_lines l ON l.item_id=i.id AND l.company_id=i.company_id
			WHERE i.company_id=$1 AND r.status <> 'DRAFT' AND r.pay_year*100 + r.pay_month BETWEEN $2 AND $3
			GROUP BY e.id, e.emp_code, 2, 3 ORDER BY e.emp_code`, cid, from, to)
		if err != nil {
			return err
		}
		defer rows.Close()
		t = Table{Name: "Statutory Bonus Register FY " + fy, Header: []string{"Emp Code", "Name", "Designation", "Months Paid", "Months Eligible", "Bonus Accrued", "Bonus Paid", "Balance Payable"}}
		var tA, tP int64
		for rows.Next() {
			var code, name, desg string
			var months, elig int
			var acc, paid int64
			if err := rows.Scan(&code, &name, &desg, &months, &elig, &acc, &paid); err != nil {
				return err
			}
			t.Rows = append(t.Rows, []Cell{T(code), T(name), T(desg), N(strconv.Itoa(months)), N(strconv.Itoa(elig)), NR(acc), NR(paid), NR(acc - paid)})
			tA, tP = tA+acc, tP+paid
		}
		if err := rows.Err(); err != nil {
			return err
		}
		t.Rows = append(t.Rows, []Cell{T(""), T("TOTAL"), {}, {}, {}, NR(tA), NR(tP), NR(tA - tP)})
		base = "bonus-register-" + fy
		return auditLog(ctx, q, cid, "payroll.export", "bonus_register", fy, nil, map[string]string{"type": "bonus", "format": format}, "")
	})
	return
}

// ---------------------------------------------------------------------------
// Annual salary statement and Form 16 Part B summary
// ---------------------------------------------------------------------------

type AnnualMonth struct {
	PayMonth   int        `json:"pay_month"`
	PayYear    int        `json:"pay_year"`
	PaidDays   float64    `json:"paid_days"`
	LOPDays    float64    `json:"lop_days"`
	Gross      int64      `json:"gross_paise"`
	Deductions int64      `json:"total_deductions_paise"`
	Net        int64      `json:"net_paise"`
	TDS        int64      `json:"tds_paise"`
	Lines      []LineView `json:"lines"`
}

type AnnualHead struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Type string `json:"type"`
}

type Form16Summary struct {
	Regime             string `json:"regime"`
	GrossSalary        int64  `json:"gross_salary_paise"`
	TaxableGross       int64  `json:"taxable_gross_paise"`
	ProjectedGross     int64  `json:"projected_annual_gross_paise"`
	TaxableIncome      int64  `json:"taxable_income_paise"`
	TaxPayable         int64  `json:"tax_payable_paise"`
	TDSDeducted        int64  `json:"tds_deducted_paise"`
	BalanceTax         int64  `json:"balance_tax_paise"`
	MonthsCovered      int    `json:"months_covered"`
	ComputedAfterMonth string `json:"computed_after_month"`
}

type AnnualStatement struct {
	FinancialYear string           `json:"financial_year"`
	EmployeeID    uuid.UUID        `json:"employee_id"`
	EmpCode       string           `json:"emp_code"`
	Name          string           `json:"employee_name"`
	Designation   string           `json:"designation"`
	DOJ           string           `json:"doj"`
	PAN           string           `json:"pan"`
	Company       CompanyInfo      `json:"company"`
	Heads         []AnnualHead     `json:"heads"`
	Months        []AnnualMonth    `json:"months"`
	Totals        AnnualMonth      `json:"totals"`
	HeadTotals    map[string]int64 `json:"head_totals_paise"`
	Form16        Form16Summary    `json:"form16_part_b"`
}

func (s *Service) annualFor(ctx context.Context, tx pgx.Tx, cid, emp uuid.UUID, fy string) (out AnnualStatement, err error) {
	from, to, err := parseFY(fy)
	if err != nil {
		return out, err
	}
	var ename string
	var doj time.Time
	var desg string
	if err = tx.QueryRow(ctx, `SELECT e.emp_code, trim(e.first_name || ' ' || e.last_name), e.doj, COALESCE(d.name,'')
		FROM employees e LEFT JOIN designations d ON d.id=e.designation_id AND d.company_id=e.company_id WHERE e.id=$1 AND e.company_id=$2`, emp, cid).Scan(&out.EmpCode, &ename, &doj, &desg); err != nil {
		if err == pgx.ErrNoRows {
			return out, httpx.NotFound("employee not found")
		}
		return out, err
	}
	out.FinancialYear, out.EmployeeID, out.Name, out.Designation, out.DOJ = fy, emp, ename, desg, doj.Format("2006-01-02")
	var ci CompanyInfo
	_ = tx.QueryRow(ctx, `SELECT COALESCE(trade_name, legal_name), COALESCE(gstin,''), COALESCE(registered_address,'') FROM companies WHERE id=$1`, cid).Scan(&ci.Name, &ci.GSTIN, &ci.Address)
	out.Company = ci

	rows, err := tx.Query(ctx, `SELECT i.id, r.pay_month, r.pay_year, i.paid_days::float8, i.lop_days::float8, i.gross_paise, i.total_deductions_paise, i.net_paise, i.tds_paise, i.taxable_gross_paise, i.snapshot
		FROM payroll_items i JOIN payroll_runs r ON r.id=i.run_id AND r.company_id=i.company_id
		WHERE i.company_id=$1 AND i.employee_id=$2 AND r.status IN ('LOCKED','PAID') AND r.pay_year*100 + r.pay_month BETWEEN $3 AND $4
		ORDER BY r.pay_year, r.pay_month`, cid, emp, from, to)
	if err != nil {
		return out, err
	}
	type rec struct {
		id      uuid.UUID
		m       AnnualMonth
		taxable int64
		snap    map[string]any
	}
	var recs []rec
	for rows.Next() {
		var r rec
		var snap []byte
		if err := rows.Scan(&r.id, &r.m.PayMonth, &r.m.PayYear, &r.m.PaidDays, &r.m.LOPDays, &r.m.Gross, &r.m.Deductions, &r.m.Net, &r.m.TDS, &r.taxable, &snap); err != nil {
			rows.Close()
			return out, err
		}
		_ = json.Unmarshal(snap, &r.snap)
		recs = append(recs, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}

	out.Months = []AnnualMonth{}
	out.HeadTotals = map[string]int64{}
	seen := map[string]bool{}
	var earn, ded []AnnualHead
	var taxable int64
	for _, r := range recs {
		if r.m.Lines, err = loadLines(ctx, tx, r.id); err != nil {
			return out, err
		}
		for _, l := range r.m.Lines {
			if l.Type == "EMPLOYER_CONTRIBUTION" {
				continue
			}
			if !seen[l.Code] {
				seen[l.Code] = true
				h := AnnualHead{Code: l.Code, Name: l.Name, Type: l.Type}
				if l.Type == "EARNING" {
					earn = append(earn, h)
				} else {
					ded = append(ded, h)
				}
			}
			out.HeadTotals[l.Code] += l.AmountPaise
		}
		out.Months = append(out.Months, r.m)
		out.Totals.PaidDays += r.m.PaidDays
		out.Totals.LOPDays += r.m.LOPDays
		out.Totals.Gross += r.m.Gross
		out.Totals.Deductions += r.m.Deductions
		out.Totals.Net += r.m.Net
		out.Totals.TDS += r.m.TDS
		taxable += r.taxable
	}
	out.Heads = append(earn, ded...)
	if v, _ := recs0(recs, func(r rec) (string, string) { return str(r.snap, "pan"), str(r.snap, "regime") }); v != "" {
		out.PAN = v
	}
	f := Form16Summary{MonthsCovered: len(recs), GrossSalary: out.Totals.Gross, TaxableGross: taxable, TDSDeducted: out.Totals.TDS}
	if n := len(recs); n > 0 {
		last := recs[n-1]
		f.Regime = str(last.snap, "regime")
		f.ComputedAfterMonth = time.Date(last.m.PayYear, time.Month(last.m.PayMonth), 1, 0, 0, 0, 0, time.UTC).Format("Jan 2006")
		if t, ok := last.snap["tds"].(map[string]any); ok {
			f.ProjectedGross = int64(num(t, "projected_gross_paise"))
			f.TaxableIncome = int64(num(t, "taxable_paise"))
			f.TaxPayable = int64(num(t, "annual_tax_paise"))
		}
		if n == 12 {
			f.ProjectedGross = f.TaxableGross
		}
		f.BalanceTax = f.TaxPayable - f.TDSDeducted
	}
	out.Form16 = f
	return out, nil
}

func str(m map[string]any, k string) string  { v, _ := m[k].(string); return v }
func num(m map[string]any, k string) float64 { v, _ := m[k].(float64); return v }

// recs0 returns the first non-empty pair produced by f (PAN and regime come from the latest snapshot that has them).
func recs0[T any](xs []T, f func(T) (string, string)) (string, string) {
	for i := len(xs) - 1; i >= 0; i-- {
		if a, b := f(xs[i]); a != "" {
			return a, b
		}
	}
	return "", ""
}

func (s *Service) MyAnnualStatement(ctx context.Context, p middleware.Principal, fy, format string) (out AnnualStatement, err error) {
	err = s.tx(ctx, p, "annual statement", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		eid, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		if out, err = s.annualFor(ctx, tx, cid, eid, fy); err != nil {
			return err
		}
		return auditExport(ctx, q, cid, eid, fy, format)
	})
	return
}

func (s *Service) EmployeeAnnualStatement(ctx context.Context, p middleware.Principal, emp uuid.UUID, fy, format string) (out AnnualStatement, err error) {
	err = s.tx(ctx, p, "annual statement", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		if out, err = s.annualFor(ctx, tx, cid, emp, fy); err != nil {
			return err
		}
		return auditExport(ctx, q, cid, emp, fy, format)
	})
	return
}

// auditExport records a download (not a plain on-screen view).
func auditExport(ctx context.Context, q *db.Queries, cid, emp uuid.UUID, fy, format string) error {
	if format != "csv" && format != "pdf" {
		return nil
	}
	return auditLog(ctx, q, cid, "payroll.export", "annual_statement", emp.String(), nil, map[string]string{"type": "annual-statement", "fy": fy, "format": format}, "")
}

// Table renders the statement for CSV/XLSX: one row per month, head columns, then a totals row.
func (a AnnualStatement) Table() Table {
	t := Table{Name: "Annual Salary Statement " + a.FinancialYear, Header: []string{"Month", "Paid Days", "LOP Days"}}
	for _, h := range a.Heads {
		if h.Type == "EARNING" {
			t.Header = append(t.Header, h.Name)
		}
	}
	t.Header = append(t.Header, "Gross")
	for _, h := range a.Heads {
		if h.Type != "EARNING" {
			t.Header = append(t.Header, h.Name)
		}
	}
	t.Header = append(t.Header, "Total Deductions", "Net Pay", "TDS")
	byCode := func(m AnnualMonth, code string) int64 {
		for _, l := range m.Lines {
			if l.Code == code {
				return l.AmountPaise
			}
		}
		return 0
	}
	for _, m := range a.Months {
		r := []Cell{T(time.Date(m.PayYear, time.Month(m.PayMonth), 1, 0, 0, 0, 0, time.UTC).Format("Jan 2006")), N(fmt.Sprintf("%.1f", m.PaidDays)), N(fmt.Sprintf("%.1f", m.LOPDays))}
		for _, h := range a.Heads {
			if h.Type == "EARNING" {
				r = append(r, NR(byCode(m, h.Code)))
			}
		}
		r = append(r, NR(m.Gross))
		for _, h := range a.Heads {
			if h.Type != "EARNING" {
				r = append(r, NR(byCode(m, h.Code)))
			}
		}
		r = append(r, NR(m.Deductions), NR(m.Net), NR(m.TDS))
		t.Rows = append(t.Rows, r)
	}
	tot := []Cell{T("TOTAL"), N(fmt.Sprintf("%.1f", a.Totals.PaidDays)), N(fmt.Sprintf("%.1f", a.Totals.LOPDays))}
	for _, h := range a.Heads {
		if h.Type == "EARNING" {
			tot = append(tot, NR(a.HeadTotals[h.Code]))
		}
	}
	tot = append(tot, NR(a.Totals.Gross))
	for _, h := range a.Heads {
		if h.Type != "EARNING" {
			tot = append(tot, NR(a.HeadTotals[h.Code]))
		}
	}
	tot = append(tot, NR(a.Totals.Deductions), NR(a.Totals.Net), NR(a.Totals.TDS))
	t.Rows = append(t.Rows, tot)
	return t
}

// SummaryTable is the Form 16 Part B block as its own table (appended to CSV/XLSX exports).
func (a AnnualStatement) SummaryTable() Table {
	f := a.Form16
	return Table{Name: "Form 16 Part B summary (as computed by payroll)", Header: []string{"Item", "Amount"}, Rows: [][]Cell{
		{T("Regime"), T(f.Regime)}, {T("Gross salary (actual, FY to date)"), NR(f.GrossSalary)}, {T("Taxable gross salary"), NR(f.TaxableGross)},
		{T("Projected annual gross"), NR(f.ProjectedGross)}, {T("Taxable income"), NR(f.TaxableIncome)}, {T("Tax payable incl. cess"), NR(f.TaxPayable)},
		{T("TDS deducted"), NR(f.TDSDeducted)}, {T("Balance tax"), NR(f.BalanceTax)}}}
}

// RenderAnnualStatement draws the statement as an A4 landscape PDF.
func RenderAnnualStatement(a AnnualStatement) ([]byte, error) {
	pdf := fpdf.New("L", "mm", "A4", "")
	pdf.SetMargins(10, 10, 10)
	pdf.SetAutoPageBreak(true, 10)
	pdf.SetTitle("Annual statement "+a.EmpCode+" "+a.FinancialYear, false)
	pdf.AddPage()
	tr := pdf.UnicodeTranslatorFromDescriptor("")
	pdf.SetFillColor(30, 64, 175)
	pdf.SetTextColor(255, 255, 255)
	pdf.SetFont("Helvetica", "B", 14)
	pdf.CellFormat(277, 9, tr(a.Company.Name+" - Annual Salary Statement FY "+a.FinancialYear), "", 1, "L", true, 0, "")
	pdf.SetTextColor(20, 20, 20)
	pdf.SetFont("Helvetica", "", 9)
	pdf.Ln(2)
	pdf.CellFormat(140, 5, tr(fmt.Sprintf("Employee: %s (%s)   Designation: %s", a.Name, a.EmpCode, a.Designation)), "", 0, "L", false, 0, "")
	pdf.CellFormat(137, 5, tr(fmt.Sprintf("PAN: %s   Regime: %s   Joined: %s", dash(a.PAN), dash(a.Form16.Regime), a.DOJ)), "", 1, "L", false, 0, "")
	pdf.Ln(2)

	cols := []struct {
		h string
		w float64
	}{{"Month", 24}, {"Paid days", 20}, {"LOP days", 20}, {"Gross", 45}, {"Deductions", 45}, {"Net pay", 45}, {"TDS", 45}}
	pdf.SetFont("Helvetica", "B", 9)
	pdf.SetFillColor(226, 232, 240)
	for _, c := range cols {
		pdf.CellFormat(c.w, 6.5, c.h, "1", 0, "C", true, 0, "")
	}
	pdf.Ln(-1)
	pdf.SetFont("Helvetica", "", 9)
	row := func(vals []string, bold bool) {
		if bold {
			pdf.SetFont("Helvetica", "B", 9)
		}
		for i, c := range cols {
			al := "R"
			if i == 0 {
				al = "L"
			}
			pdf.CellFormat(c.w, 6, vals[i], "1", 0, al, false, 0, "")
		}
		pdf.Ln(-1)
		pdf.SetFont("Helvetica", "", 9)
	}
	for _, m := range a.Months {
		row([]string{time.Date(m.PayYear, time.Month(m.PayMonth), 1, 0, 0, 0, 0, time.UTC).Format("Jan 2006"), fmt.Sprintf("%.1f", m.PaidDays), fmt.Sprintf("%.1f", m.LOPDays), inr(m.Gross), inr(m.Deductions), inr(m.Net), inr(m.TDS)}, false)
	}
	row([]string{"Total", fmt.Sprintf("%.1f", a.Totals.PaidDays), fmt.Sprintf("%.1f", a.Totals.LOPDays), inr(a.Totals.Gross), inr(a.Totals.Deductions), inr(a.Totals.Net), inr(a.Totals.TDS)}, true)
	if len(a.Months) == 0 {
		pdf.Ln(2)
		pdf.CellFormat(277, 6, "No finalised payslips exist for this financial year.", "", 1, "L", false, 0, "")
	}

	pdf.Ln(5)
	pdf.SetFont("Helvetica", "B", 10)
	pdf.CellFormat(277, 6, "Earnings and deductions by head (financial year total)", "", 1, "L", false, 0, "")
	pdf.SetFont("Helvetica", "", 9)
	for _, h := range a.Heads {
		pdf.CellFormat(90, 5.5, tr(h.Name), "B", 0, "L", false, 0, "")
		pdf.CellFormat(40, 5.5, "Rs. "+inr(a.HeadTotals[h.Code]), "B", 0, "R", false, 0, "")
		pdf.CellFormat(10, 5.5, "", "", 0, "L", false, 0, "")
		pdf.CellFormat(40, 5.5, map[string]string{"EARNING": "Earning", "DEDUCTION": "Deduction"}[h.Type], "", 1, "L", false, 0, "")
	}

	f := a.Form16
	pdf.Ln(5)
	pdf.SetFont("Helvetica", "B", 10)
	pdf.CellFormat(277, 6, tr("Form 16 Part B - tax computation summary"), "", 1, "L", false, 0, "")
	pdf.SetFont("Helvetica", "", 9)
	for _, kv := range [][2]string{{"Gross salary (actual, financial year to date)", inr(f.GrossSalary)}, {"Taxable gross salary", inr(f.TaxableGross)},
		{"Projected annual gross", inr(f.ProjectedGross)}, {"Taxable income", inr(f.TaxableIncome)}, {"Tax payable including cess", inr(f.TaxPayable)},
		{"TDS deducted", inr(f.TDSDeducted)}, {"Balance tax", inr(f.BalanceTax)}} {
		pdf.CellFormat(90, 5.5, tr(kv[0]), "B", 0, "L", false, 0, "")
		pdf.CellFormat(40, 5.5, "Rs. "+kv[1], "B", 1, "R", false, 0, "")
	}
	pdf.SetFont("Helvetica", "I", 8)
	pdf.Ln(3)
	pdf.MultiCell(277, 4, tr(fmt.Sprintf("Computed by payroll after %s using the %s regime. This is a summary of payroll figures, not the TRACES-issued Form 16; it covers %d finalised month(s).", dash(f.ComputedAfterMonth), dash(f.Regime), f.MonthsCovered)), "", "L", false)
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

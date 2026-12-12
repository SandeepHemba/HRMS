package payroll

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// AnnualTx is the persistence behind the bonus register and the annual salary statement.
type AnnualTx interface {
	// BonusRows aggregates, per employee paid in pay months from..to (year*100+month) of
	// non-draft runs, the bonus accrued and paid.
	BonusRows(ctx context.Context, from, to int) ([]BonusRow, error)
	AnnualEmployee(ctx context.Context, emp uuid.UUID) (AnnualEmployee, error)
	Letterhead(ctx context.Context) (CompanyInfo, error)
	AnnualItems(ctx context.Context, emp uuid.UUID, from, to int) ([]AnnualItem, error)
}

// BonusRow is one employee's line of the statutory bonus register.
type BonusRow struct {
	Code, Name, Designation string
	Months, Eligible        int
	Accrued, Paid           int64
}

// AnnualEmployee is the employee's identity on the annual statement.
type AnnualEmployee struct {
	Code, Name, Designation string
	DOJ                     time.Time
}

// AnnualItem is one locked/paid payroll item of the financial year.
type AnnualItem struct {
	ID       uuid.UUID
	Month    AnnualMonth
	Taxable  int64
	Snapshot []byte
}

var annualFYRe = regexp.MustCompile(`^(\d{4})-(\d{2})$`)

// parseFY turns "2026-27" into the first and last pay month as year*100+month (202604, 202703).
func parseFY(fy string) (from, to int, err error) {
	m := annualFYRe.FindStringSubmatch(fy)
	if m == nil {
		return 0, 0, domerr.Validation(map[string]string{"fy": "use a financial year like 2026-27"})
	}
	y, _ := strconv.Atoi(m[1])
	yy, _ := strconv.Atoi(m[2])
	if (y+1)%100 != yy || y < 2000 || y > 2200 {
		return 0, 0, domerr.Validation(map[string]string{"fy": "the second year must follow the first, e.g. 2026-27"})
	}
	return y*100 + 4, (y+1)*100 + 3, nil
}

// BonusRegister lists, for every employee paid in the financial year, the statutory bonus accrued
// by payroll (the BONUS_ACCRUAL employer line) and the bonus actually paid (the BONUS earning head).
func (s *Service) BonusRegister(ctx context.Context, a domain.Actor, fy, format string) (t Table, base string, err error) {
	from, to, err := parseFY(fy)
	if err != nil {
		return t, "", err
	}
	err = s.do(ctx, a, "bonus register", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		rows, err := tx.BonusRows(ctx, from, to)
		if err != nil {
			return err
		}
		t = Table{Name: "Statutory Bonus Register FY " + fy, Header: []string{"Emp Code", "Name", "Designation", "Months Paid", "Months Eligible", "Bonus Accrued", "Bonus Paid", "Balance Payable"}}
		var tA, tP int64
		for _, r := range rows {
			t.Rows = append(t.Rows, []Cell{T(r.Code), T(r.Name), T(r.Designation), N(strconv.Itoa(r.Months)), N(strconv.Itoa(r.Eligible)), NR(r.Accrued), NR(r.Paid), NR(r.Accrued - r.Paid)})
			tA, tP = tA+r.Accrued, tP+r.Paid
		}
		t.Rows = append(t.Rows, []Cell{T(""), T("TOTAL"), {}, {}, {}, NR(tA), NR(tP), NR(tA - tP)})
		base = "bonus-register-" + fy
		return audit(ctx, tx, cid, "payroll.export", "bonus_register", fy, nil, map[string]string{"type": "bonus", "format": format}, "")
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

func annualFor(ctx context.Context, tx Tx, cid, emp uuid.UUID, fy string) (out AnnualStatement, err error) {
	from, to, err := parseFY(fy)
	if err != nil {
		return out, err
	}
	e, err := tx.AnnualEmployee(ctx, emp)
	if err != nil {
		if errors.Is(err, domain.ErrNoRows) {
			return out, domerr.NotFound("employee not found")
		}
		return out, err
	}
	out.EmpCode = e.Code
	out.FinancialYear, out.EmployeeID, out.Name, out.Designation, out.DOJ = fy, emp, e.Name, e.Designation, e.DOJ.Format("2006-01-02")
	out.Company, _ = tx.Letterhead(ctx)

	items, err := tx.AnnualItems(ctx, emp, from, to)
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
	for _, it := range items {
		r := rec{id: it.ID, m: it.Month, taxable: it.Taxable}
		_ = json.Unmarshal(it.Snapshot, &r.snap)
		recs = append(recs, r)
	}

	out.Months = []AnnualMonth{}
	out.HeadTotals = map[string]int64{}
	seen := map[string]bool{}
	var earn, ded []AnnualHead
	var taxable int64
	for _, r := range recs {
		if r.m.Lines, err = tx.ItemLines(ctx, r.id); err != nil {
			return out, err
		}
		for _, l := range r.m.Lines {
			if strings.HasPrefix(l.Code, releasedHoldCode) { // counted in the month it was held
				r.m.Gross -= l.AmountPaise
				r.m.Net -= l.AmountPaise
				continue
			}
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

func (s *Service) MyAnnualStatement(ctx context.Context, a domain.Actor, fy, format string) (out AnnualStatement, err error) {
	err = s.do(ctx, a, "annual statement", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		eid, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		if out, err = annualFor(ctx, tx, cid, eid, fy); err != nil {
			return err
		}
		return auditExport(ctx, tx, cid, eid, fy, format)
	})
	return
}

func (s *Service) EmployeeAnnualStatement(ctx context.Context, a domain.Actor, emp uuid.UUID, fy, format string) (out AnnualStatement, err error) {
	err = s.do(ctx, a, "annual statement", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		if out, err = annualFor(ctx, tx, cid, emp, fy); err != nil {
			return err
		}
		return auditExport(ctx, tx, cid, emp, fy, format)
	})
	return
}

// auditExport records a download (not a plain on-screen view).
func auditExport(ctx context.Context, tx Tx, cid, emp uuid.UUID, fy, format string) error {
	if format != "csv" && format != "pdf" {
		return nil
	}
	return audit(ctx, tx, cid, "payroll.export", "annual_statement", emp.String(), nil, map[string]string{"type": "annual-statement", "fy": fy, "format": format}, "")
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

package payroll

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/events"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
	"github.com/SandeepHemba/HRMS/shared/outbox"
)

type RunInput struct {
	Month int `json:"month" binding:"required,min=1,max=12"`
	Year  int `json:"year" binding:"required,min=2000,max=2200"`
}

type RunView struct {
	ID             uuid.UUID `json:"id"`
	PayMonth       int       `json:"pay_month"`
	PayYear        int       `json:"pay_year"`
	CutoffStart    string    `json:"cutoff_start_date"`
	CutoffEnd      string    `json:"cutoff_end_date"`
	Status         string    `json:"status"`
	TotalEmployees int       `json:"total_employees"`
	TotalGross     int64     `json:"total_gross_paise"`
	TotalDeduct    int64     `json:"total_deductions_paise"`
	TotalNet       int64     `json:"total_net_paise"`
	ProcessedAt    *string   `json:"processed_at"`
	LockedAt       *string   `json:"locked_at"`
	PaidAt         *string   `json:"paid_at"`
}

type ItemView struct {
	ID           *uuid.UUID `json:"id"`
	EmployeeID   uuid.UUID  `json:"employee_id"`
	EmpCode      string     `json:"emp_code"`
	EmployeeName string     `json:"employee_name"`
	PaidDays     float64    `json:"paid_days"`
	LOPDays      float64    `json:"lop_days"`
	OTMinutes    int        `json:"overtime_minutes"`
	BasisDays    int        `json:"basis_days"`
	Gross        int64      `json:"gross_paise"`
	Deductions   int64      `json:"total_deductions_paise"`
	Net          int64      `json:"net_paise"`
	TDS          int64      `json:"tds_paise"`
	EmployerCost int64      `json:"employer_cost_paise"`
	ArrearsNet   int64      `json:"arrears_net_paise"`
	Status       string     `json:"status"`
	HasPayslip   bool       `json:"has_payslip"`
	Warnings     []string   `json:"warnings"`
	Lines        []LineView `json:"lines,omitempty"`
}

type RunDetail struct {
	Run         *RunView   `json:"run"`
	CutoffStart string     `json:"cutoff_start_date"`
	CutoffEnd   string     `json:"cutoff_end_date"`
	Items       []ItemView `json:"items"`
	Skipped     []skipped  `json:"skipped"`
	Totals      struct {
		Employees  int   `json:"employees"`
		Gross      int64 `json:"gross_paise"`
		Deductions int64 `json:"deductions_paise"`
		Net        int64 `json:"net_paise"`
		TDS        int64 `json:"tds_paise"`
		Employer   int64 `json:"employer_cost_paise"`
	} `json:"totals"`
}

const runCols = `id, pay_month, pay_year, to_char(cutoff_start_date,'YYYY-MM-DD'), to_char(cutoff_end_date,'YYYY-MM-DD'), status, total_employees, total_gross_paise, total_deductions_paise, total_net_paise,
	to_char(processed_at,'YYYY-MM-DD"T"HH24:MI:SS"Z"'), to_char(locked_at,'YYYY-MM-DD"T"HH24:MI:SS"Z"'), to_char(paid_at,'YYYY-MM-DD"T"HH24:MI:SS"Z"')`

func scanRun(r pgx.Row) (RunView, error) {
	var v RunView
	err := r.Scan(&v.ID, &v.PayMonth, &v.PayYear, &v.CutoffStart, &v.CutoffEnd, &v.Status, &v.TotalEmployees, &v.TotalGross, &v.TotalDeduct, &v.TotalNet, &v.ProcessedAt, &v.LockedAt, &v.PaidAt)
	return v, err
}

func (c *computed) detail(withLines bool) RunDetail {
	d := RunDetail{CutoffStart: c.Start.Format("2006-01-02"), CutoffEnd: c.End.Format("2006-01-02"), Items: []ItemView{}, Skipped: c.Skipped}
	if d.Skipped == nil {
		d.Skipped = []skipped{}
	}
	for _, it := range c.Items {
		v := ItemView{EmployeeID: it.Emp.ID, EmpCode: it.Emp.Code, EmployeeName: it.Emp.Name, PaidDays: it.PaidDays, LOPDays: it.LOPDays, OTMinutes: it.OTMinutes, BasisDays: it.Basis,
			Gross: it.Gross, Deductions: it.Deduct, Net: it.Net, TDS: it.TDS, EmployerCost: it.EmployerCost, ArrearsNet: it.ArrearsNet, Status: "CALCULATED", Warnings: it.Warnings}
		if v.Warnings == nil {
			v.Warnings = []string{}
		}
		if withLines {
			for _, l := range it.Lines {
				v.Lines = append(v.Lines, LineView{Code: l.Code, Name: l.Name, Type: l.Type, AmountPaise: l.Amount, Note: l.Note})
			}
		}
		d.Items = append(d.Items, v)
		d.Totals.Employees++
		d.Totals.Gross += it.Gross
		d.Totals.Deductions += it.Deduct
		d.Totals.Net += it.Net
		d.Totals.TDS += it.TDS
		d.Totals.Employer += it.EmployerCost
	}
	return d
}

func checkPeriod(in RunInput, now time.Time) error {
	cur := now.Year()*12 + int(now.Month())
	if in.Year*12+in.Month > cur {
		return httpx.Validation(map[string]string{"month": "payroll cannot be run for a future month"})
	}
	return nil
}

// PreviewRun is a dry run: it calculates everything and persists nothing.
func (s *Service) PreviewRun(ctx context.Context, p middleware.Principal, in RunInput, lines bool) (out RunDetail, err error) {
	if err = checkPeriod(in, s.now()); err != nil {
		return
	}
	err = s.tx(ctx, p, "payroll run", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		c, err := s.compute(ctx, tx, cid, in.Month, in.Year, nil)
		if err != nil {
			return mapNoEmployees(err)
		}
		out = c.detail(lines)
		return nil
	})
	return
}

func mapNoEmployees(err error) error {
	if errors.Is(err, errNoEmployees) {
		return httpx.Validation(map[string]string{"month": "no employees were on the roll in this pay period"})
	}
	return err
}

// CreateRun calculates the period and saves it as a DRAFT. Re-posting the same month
// regenerates a DRAFT; a processed or locked run is never touched.
func (s *Service) CreateRun(ctx context.Context, p middleware.Principal, in RunInput) (out RunDetail, err error) {
	if err = checkPeriod(in, s.now()); err != nil {
		return
	}
	err = s.tx(ctx, p, "payroll run", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		var others int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM payroll_runs WHERE company_id=$1 AND status IN ('DRAFT','PROCESSED') AND NOT (pay_month=$2 AND pay_year=$3)`, cid, in.Month, in.Year).Scan(&others); err != nil {
			return err
		}
		if others > 0 {
			return httpx.Conflict("another payroll run is still open; lock it before starting a new period")
		}
		var rid uuid.UUID
		var status string
		var existing bool
		err := tx.QueryRow(ctx, `SELECT id, status FROM payroll_runs WHERE company_id=$1 AND pay_month=$2 AND pay_year=$3 FOR UPDATE`, cid, in.Month, in.Year).Scan(&rid, &status)
		switch {
		case err == nil:
			existing = true
			if status != "DRAFT" {
				return httpx.Conflict("the run for this month is already " + status)
			}
		case errors.Is(err, pgx.ErrNoRows):
			rid = uuid.New()
		default:
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE payroll_arrears SET applied_run_id=NULL WHERE company_id=$1 AND applied_run_id=$2 AND status='PENDING'`, cid, rid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE inv_salary_recoveries SET reserved_paise=0, payroll_run_id=NULL WHERE company_id=$1 AND payroll_run_id=$2 AND status='PENDING'`, cid, rid); err != nil {
			return err
		}
		for _, t := range []string{"loan_repayment_schedule", "finance_recoveries"} {
			if _, err := tx.Exec(ctx, `UPDATE `+t+` SET reserved_paise=0, payroll_run_id=NULL WHERE company_id=$1 AND payroll_run_id=$2 AND status='PENDING'`, cid, rid); err != nil {
				return err
			}
		}
		if !existing {
			// the run row must exist before arrears can reference it
			if _, err := tx.Exec(ctx, `INSERT INTO payroll_runs (id, company_id, pay_month, pay_year, cutoff_start_date, cutoff_end_date, status)
				VALUES ($1,$2,$3,$4,CURRENT_DATE,CURRENT_DATE,'DRAFT')`, rid, cid, in.Month, in.Year); err != nil {
				return err
			}
		}
		c, err := s.compute(ctx, tx, cid, in.Month, in.Year, &rid)
		if err != nil {
			return mapNoEmployees(err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM payroll_items WHERE run_id=$1`, rid); err != nil {
			return err
		}
		det := c.detail(false)
		settingsJSON := jsonb(c.Settings)
		if _, err := tx.Exec(ctx, `UPDATE payroll_runs SET cutoff_start_date=$2, cutoff_end_date=$3, total_employees=$4, total_gross_paise=$5, total_deductions_paise=$6, total_net_paise=$7, settings_json=$8
			WHERE id=$1`, rid, c.Start, c.End, det.Totals.Employees, det.Totals.Gross, det.Totals.Deductions, det.Totals.Net, settingsJSON); err != nil {
			return err
		}
		for _, it := range c.Items {
			var iid uuid.UUID
			if err := tx.QueryRow(ctx, `INSERT INTO payroll_items (company_id, run_id, employee_id, paid_days, lop_days, overtime_minutes, basis_days, gross_paise, taxable_gross_paise,
				total_deductions_paise, net_paise, tds_paise, employer_cost_paise, snapshot) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) RETURNING id`,
				cid, rid, it.Emp.ID, it.PaidDays, it.LOPDays, it.OTMinutes, it.Basis, it.Gross, it.Taxable, it.Deduct, it.Net, it.TDS, it.EmployerCost, jsonb(it.Snapshot)).Scan(&iid); err != nil {
				return err
			}
			for _, l := range it.Lines {
				if _, err := tx.Exec(ctx, `INSERT INTO payroll_item_lines (company_id, item_id, head_code, head_name, head_type, amount_paise, note, display_order) VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),$8)`,
					cid, iid, l.Code, l.Name, l.Type, l.Amount, l.Note, l.Order); err != nil {
					return err
				}
			}
		}
		run, err := scanRun(tx.QueryRow(ctx, `SELECT `+runCols+` FROM payroll_runs WHERE id=$1`, rid))
		if err != nil {
			return err
		}
		action := "PAYROLL_RUN_CREATED"
		if existing {
			action = "PAYROLL_RUN_REGENERATED"
		}
		if err := auditLog(ctx, q, cid, action, "payroll_runs", rid.String(), nil, map[string]any{"month": in.Month, "year": in.Year, "employees": det.Totals.Employees,
			"gross_paise": det.Totals.Gross, "net_paise": det.Totals.Net, "skipped": len(c.Skipped)}, ""); err != nil {
			return err
		}
		out = det
		out.Run = &run
		return nil
	})
	return
}

func (s *Service) ListRuns(ctx context.Context, p middleware.Principal) (out []RunView, err error) {
	err = s.tx(ctx, p, "payroll run", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		rows, err := tx.Query(ctx, `SELECT `+runCols+` FROM payroll_runs WHERE company_id=$1 ORDER BY pay_year DESC, pay_month DESC LIMIT 60`, cid)
		if err != nil {
			return err
		}
		defer rows.Close()
		out = []RunView{}
		for rows.Next() {
			v, err := scanRun(rows)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

func loadItems(ctx context.Context, tx pgx.Tx, cid, runID uuid.UUID, lines bool) ([]ItemView, error) {
	rows, err := tx.Query(ctx, `SELECT i.id, i.employee_id, e.emp_code, trim(e.first_name || ' ' || e.last_name), i.paid_days::float8, i.lop_days::float8, i.overtime_minutes, i.basis_days,
			i.gross_paise, i.total_deductions_paise, i.net_paise, i.tds_paise, i.employer_cost_paise, i.status, i.payslip_minio_key IS NOT NULL
		FROM payroll_items i JOIN employees e ON e.id=i.employee_id WHERE i.company_id=$1 AND i.run_id=$2 ORDER BY e.emp_code`, cid, runID)
	if err != nil {
		return nil, err
	}
	out := []ItemView{}
	for rows.Next() {
		var v ItemView
		var id uuid.UUID
		if err := rows.Scan(&id, &v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.PaidDays, &v.LOPDays, &v.OTMinutes, &v.BasisDays, &v.Gross, &v.Deductions, &v.Net, &v.TDS, &v.EmployerCost, &v.Status, &v.HasPayslip); err != nil {
			rows.Close()
			return nil, err
		}
		v.ID, v.Warnings = &id, []string{}
		out = append(out, v)
	}
	rows.Close()
	if lines {
		for i := range out {
			if out[i].Lines, err = loadLines(ctx, tx, *out[i].ID); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func loadLines(ctx context.Context, tx pgx.Tx, itemID uuid.UUID) ([]LineView, error) {
	rows, err := tx.Query(ctx, `SELECT head_code, head_name, head_type, amount_paise, COALESCE(note,'') FROM payroll_item_lines WHERE item_id=$1 ORDER BY head_type = 'EMPLOYER_CONTRIBUTION', head_type = 'DEDUCTION', display_order, head_code`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LineView{}
	for rows.Next() {
		var l LineView
		if err := rows.Scan(&l.Code, &l.Name, &l.Type, &l.AmountPaise, &l.Note); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Service) GetRun(ctx context.Context, p middleware.Principal, id uuid.UUID, lines bool) (out RunDetail, err error) {
	err = s.tx(ctx, p, "payroll run", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		run, err := scanRun(tx.QueryRow(ctx, `SELECT `+runCols+` FROM payroll_runs WHERE id=$1 AND company_id=$2`, id, cid))
		if err != nil {
			return err
		}
		items, err := loadItems(ctx, tx, cid, id, lines)
		if err != nil {
			return err
		}
		out = RunDetail{Run: &run, CutoffStart: run.CutoffStart, CutoffEnd: run.CutoffEnd, Items: items, Skipped: []skipped{}}
		for _, it := range items {
			out.Totals.Employees++
			out.Totals.Gross += it.Gross
			out.Totals.Deductions += it.Deductions
			out.Totals.Net += it.Net
			out.Totals.TDS += it.TDS
			out.Totals.Employer += it.EmployerCost
		}
		return nil
	})
	return
}

func (s *Service) GetItem(ctx context.Context, p middleware.Principal, runID, itemID uuid.UUID) (out ItemView, err error) {
	err = s.tx(ctx, p, "payroll item", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		items, err := loadItems(ctx, tx, cid, runID, false)
		if err != nil {
			return err
		}
		for _, it := range items {
			if it.ID != nil && *it.ID == itemID {
				out = it
				out.Lines, err = loadLines(ctx, tx, itemID)
				return err
			}
		}
		return pgx.ErrNoRows
	})
	return
}

// ProcessRun freezes the draft: it is recalculated one last time and attendance for its
// cut-off window is closed (later changes queue arrears for the next cycle).
func (s *Service) ProcessRun(ctx context.Context, p middleware.Principal, id uuid.UUID) (out RunView, err error) {
	var in RunInput
	err = s.tx(ctx, p, "payroll run", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		var status string
		if err := tx.QueryRow(ctx, `SELECT status, pay_month, pay_year FROM payroll_runs WHERE id=$1 AND company_id=$2`, id, cid).Scan(&status, &in.Month, &in.Year); err != nil {
			return err
		}
		if status != "DRAFT" {
			return httpx.Conflict("only a DRAFT run can be processed (this one is " + status + ")")
		}
		return nil
	})
	if err != nil {
		return
	}
	if _, err = s.CreateRun(ctx, p, in); err != nil { // recalculate with the latest attendance
		return
	}
	err = s.tx(ctx, p, "payroll run", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		prev, _ := scanRun(tx.QueryRow(ctx, `SELECT `+runCols+` FROM payroll_runs WHERE id=$1`, id))
		out, err = scanRun(tx.QueryRow(ctx, `UPDATE payroll_runs SET status='PROCESSED', processed_by=$3, processed_at=now() WHERE id=$1 AND company_id=$2 AND status='DRAFT' RETURNING `+runCols, id, cid, p.UserID))
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Conflict("this run was processed or changed by another request")
		}
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "PAYROLL_RUN_PROCESSED", "payroll_runs", id.String(), prev, out, "")
	})
	return
}

// LockRun finalises a processed run: arrears are marked applied, payslip PDFs are written
// to object storage and payslip notifications are queued.
func (s *Service) LockRun(ctx context.Context, p middleware.Principal, id uuid.UUID) (out RunView, err error) {
	if s.Store == nil {
		return out, httpx.Unavailable("object storage is not configured", nil)
	}
	err = s.tx(ctx, p, "payroll run", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		prev, err := scanRun(tx.QueryRow(ctx, `SELECT `+runCols+` FROM payroll_runs WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, cid))
		if err != nil {
			return err
		}
		if prev.Status != "PROCESSED" {
			return httpx.Conflict("only a PROCESSED run can be locked (this one is " + prev.Status + ")")
		}
		var co CompanyInfo
		if err := tx.QueryRow(ctx, `SELECT legal_name, gstin, registered_address, COALESCE(city,'') FROM companies WHERE id=$1`, cid).Scan(&co.Name, &co.GSTIN, &co.Address, &co.City); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT i.id, i.employee_id, e.emp_code, i.paid_days::float8, i.lop_days::float8, i.overtime_minutes, i.basis_days, i.gross_paise, i.total_deductions_paise, i.net_paise, i.snapshot
			FROM payroll_items i JOIN employees e ON e.id=i.employee_id WHERE i.run_id=$1`, id)
		if err != nil {
			return err
		}
		type rec struct {
			id, emp uuid.UUID
			code    string
			snap    map[string]any
			data    PayslipData
		}
		var recs []rec
		for rows.Next() {
			var r rec
			var snap []byte
			d := PayslipData{Company: co, Month: prev.PayMonth, Year: prev.PayYear}
			if err := rows.Scan(&r.id, &r.emp, &r.code, &d.PaidDays, &d.LOPDays, &d.OTMinutes, &d.BasisDays, &d.Gross, &d.Deductions, &d.Net, &snap); err != nil {
				rows.Close()
				return err
			}
			_ = json.Unmarshal(snap, &r.snap)
			d.fromSnapshot(r.snap)
			r.data = d
			recs = append(recs, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, r := range recs {
			if r.data.Lines, err = loadLines(ctx, tx, r.id); err != nil {
				return err
			}
			pdf, err := RenderPayslip(r.data)
			if err != nil {
				return fmt.Errorf("payslip %s: %w", r.code, err)
			}
			key := payslipKey(cid, prev.PayYear, prev.PayMonth, r.code)
			if err := s.Store.Put(ctx, key, bytesReader(pdf), int64(len(pdf)), "application/pdf"); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE payroll_items SET payslip_minio_key=$2, status='FINAL' WHERE id=$1`, r.id, key); err != nil {
				return err
			}
			if email, _ := r.snap["email"].(string); email != "" {
				if err := outbox.Enqueue(ctx, q, &cid, events.SubjectPayslipReady, events.PayslipEvent{CompanyID: cid, EmployeeID: r.emp, EmpCode: r.code, EmployeeName: r.data.EmployeeName,
					Month: prev.PayMonth, Year: prev.PayYear, NetPaise: r.data.Net, CompanyName: co.Name, To: []string{email}}); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE inv_salary_recoveries SET recovered_paise = recovered_paise + reserved_paise, reserved_paise = 0,
				status = CASE WHEN recovered_paise + reserved_paise >= amount_paise THEN 'DEDUCTED' ELSE 'PENDING' END, payroll_run_id = NULL
			WHERE company_id=$1 AND payroll_run_id=$2 AND status='PENDING'`, cid, id); err != nil {
			return err
		}
		// Loan instalments: the loan balance falls by what this run deducted; a loan with nothing left closes.
		if _, err := tx.Exec(ctx, `UPDATE employee_loans l SET outstanding_paise = l.outstanding_paise - x.r,
				status = CASE WHEN l.outstanding_paise - x.r <= 0 THEN 'CLOSED' ELSE l.status END, closed_at = CASE WHEN l.outstanding_paise - x.r <= 0 THEN now() ELSE l.closed_at END
			FROM (SELECT loan_id, sum(reserved_paise) r FROM loan_repayment_schedule WHERE company_id=$1 AND payroll_run_id=$2 AND reserved_paise > 0 GROUP BY loan_id) x
			WHERE l.id = x.loan_id AND l.company_id=$1`, cid, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE loan_repayment_schedule SET paid_paise = paid_paise + reserved_paise, reserved_paise = 0,
				status = CASE WHEN paid_paise + reserved_paise >= emi_paise THEN 'DEDUCTED' ELSE 'PENDING' END, payroll_run_id = NULL
			WHERE company_id=$1 AND payroll_run_id=$2 AND status='PENDING'`, cid, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE finance_recoveries SET recovered_paise = recovered_paise + reserved_paise, reserved_paise = 0,
				status = CASE WHEN recovered_paise + reserved_paise >= amount_paise THEN 'DEDUCTED' ELSE 'PENDING' END, payroll_run_id = NULL
			WHERE company_id=$1 AND payroll_run_id=$2 AND status='PENDING'`, cid, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE payroll_arrears SET status='APPLIED' WHERE company_id=$1 AND applied_run_id=$2 AND status='PENDING'`, cid, id); err != nil {
			return err
		}
		out, err = scanRun(tx.QueryRow(ctx, `UPDATE payroll_runs SET status='LOCKED', locked_by=$3, locked_at=now() WHERE id=$1 AND company_id=$2 RETURNING `+runCols, id, cid, p.UserID))
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "PAYROLL_RUN_LOCKED", "payroll_runs", id.String(), prev, map[string]any{"status": "LOCKED", "payslips": len(recs), "total_net_paise": out.TotalNet}, "")
	})
	return
}

func (s *Service) MarkPaid(ctx context.Context, p middleware.Principal, id uuid.UUID) (out RunView, err error) {
	err = s.tx(ctx, p, "payroll run", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		prev, err := scanRun(tx.QueryRow(ctx, `SELECT `+runCols+` FROM payroll_runs WHERE id=$1 AND company_id=$2 FOR UPDATE`, id, cid))
		if err != nil {
			return err
		}
		if prev.Status != "LOCKED" {
			return httpx.Conflict("only a LOCKED run can be marked paid (this one is " + prev.Status + ")")
		}
		out, err = scanRun(tx.QueryRow(ctx, `UPDATE payroll_runs SET status='PAID', paid_at=now() WHERE id=$1 RETURNING `+runCols, id))
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "PAYROLL_RUN_PAID", "payroll_runs", id.String(), prev, out, "")
	})
	return
}

// ---------------------------------------------------------------------------
// Employee self-service
// ---------------------------------------------------------------------------

type PayslipSummary struct {
	ID         uuid.UUID  `json:"id"`
	PayMonth   int        `json:"pay_month"`
	PayYear    int        `json:"pay_year"`
	PaidDays   float64    `json:"paid_days"`
	LOPDays    float64    `json:"lop_days"`
	Gross      int64      `json:"gross_paise"`
	Deductions int64      `json:"total_deductions_paise"`
	Net        int64      `json:"net_paise"`
	HasPDF     bool       `json:"has_pdf"`
	Lines      []LineView `json:"lines,omitempty"`
}

func (s *Service) MyPayslips(ctx context.Context, p middleware.Principal) (out []PayslipSummary, err error) {
	err = s.tx(ctx, p, "payslip", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		eid, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT i.id, r.pay_month, r.pay_year, i.paid_days::float8, i.lop_days::float8, i.gross_paise, i.total_deductions_paise, i.net_paise, i.payslip_minio_key IS NOT NULL
			FROM payroll_items i JOIN payroll_runs r ON r.id=i.run_id WHERE i.company_id=$1 AND i.employee_id=$2 AND r.status IN ('LOCKED','PAID') ORDER BY r.pay_year DESC, r.pay_month DESC`, cid, eid)
		if err != nil {
			return err
		}
		defer rows.Close()
		out = []PayslipSummary{}
		for rows.Next() {
			var v PayslipSummary
			if err := rows.Scan(&v.ID, &v.PayMonth, &v.PayYear, &v.PaidDays, &v.LOPDays, &v.Gross, &v.Deductions, &v.Net, &v.HasPDF); err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

func (s *Service) MyPayslip(ctx context.Context, p middleware.Principal, itemID uuid.UUID) (out PayslipSummary, err error) {
	err = s.tx(ctx, p, "payslip", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		eid, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `SELECT i.id, r.pay_month, r.pay_year, i.paid_days::float8, i.lop_days::float8, i.gross_paise, i.total_deductions_paise, i.net_paise, i.payslip_minio_key IS NOT NULL
			FROM payroll_items i JOIN payroll_runs r ON r.id=i.run_id WHERE i.id=$1 AND i.company_id=$2 AND i.employee_id=$3 AND r.status IN ('LOCKED','PAID')`, itemID, cid, eid).
			Scan(&out.ID, &out.PayMonth, &out.PayYear, &out.PaidDays, &out.LOPDays, &out.Gross, &out.Deductions, &out.Net, &out.HasPDF)
		if err != nil {
			return err
		}
		out.Lines, err = loadLines(ctx, tx, itemID)
		return err
	})
	return
}

type PresignedFile struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
	Filename  string    `json:"filename"`
}

func (s *Service) MyPayslipPDF(ctx context.Context, p middleware.Principal, itemID uuid.UUID) (out PresignedFile, err error) {
	if s.Store == nil {
		return out, httpx.Unavailable("object storage is not configured", nil)
	}
	var key, code string
	var m, y int
	err = s.tx(ctx, p, "payslip", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		eid, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT i.payslip_minio_key, e.emp_code, r.pay_month, r.pay_year FROM payroll_items i JOIN payroll_runs r ON r.id=i.run_id JOIN employees e ON e.id=i.employee_id
			WHERE i.id=$1 AND i.company_id=$2 AND i.employee_id=$3 AND r.status IN ('LOCKED','PAID') AND i.payslip_minio_key IS NOT NULL`, itemID, cid, eid).Scan(&key, &code, &m, &y)
	})
	if err != nil {
		return
	}
	name := fmt.Sprintf("payslip-%s-%d-%02d.pdf", code, y, m)
	out.URL, out.ExpiresAt, err = s.Store.PresignGet(ctx, key, name)
	out.Filename = name
	if err != nil {
		err = httpx.Internal(err)
	}
	return
}

func payslipKey(cid uuid.UUID, year, month int, code string) string {
	return fmt.Sprintf("%s/payslips/%d/%02d/%s.pdf", cid, year, month, code)
}

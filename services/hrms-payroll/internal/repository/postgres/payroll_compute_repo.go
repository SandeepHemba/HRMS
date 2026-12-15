package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
)

// The loaders below feed the pay-period pipeline. They read tables owned by sibling
// services (attendance, leave, inventory recoveries, insurance enrollments) in the same
// tenant transaction, exactly as the pipeline always has.

func (t *payrollTx) Employees(ctx context.Context, start, end time.Time) ([]payroll.EmpRow, error) {
	rows, err := t.tx.Query(ctx, `SELECT e.id, e.emp_code, trim(e.first_name || ' ' || e.last_name), COALESCE(e.gender::text,''), e.location_id, COALESCE(p.state_code::text,''),
			e.doj, e.exit_date, COALESCE(dg.name,''), COALESCE(dp.name,''), COALESCE(e.email::text,''),
			COALESCE(p.pan,''), COALESCE(p.uan,''), COALESCE(p.esic_no,''), COALESCE(p.bank_name,''), COALESCE(p.bank_account_last4,''), COALESCE(p.ifsc,''),
			COALESCE(sh.weekly_off, '{0}'::smallint[]), COALESCE(sh.full_day_min, 480), e.project_id, COALESCE(pr.code,'')
		FROM employees e
		LEFT JOIN employee_payroll_profiles p ON p.employee_id = e.id
		LEFT JOIN designations dg ON dg.id = e.designation_id
		LEFT JOIN departments dp ON dp.id = e.department_id
		LEFT JOIN shifts sh ON sh.id = e.shift_id
		LEFT JOIN projects pr ON pr.id = e.project_id
		WHERE e.company_id=$1 AND e.doj <= $3 AND (e.exit_date IS NULL OR e.exit_date >= $2)
		ORDER BY e.emp_code`, t.cid, start, end)
	return collect(rows, err, func(r pgx.Row) (e payroll.EmpRow, err error) {
		err = r.Scan(&e.ID, &e.Code, &e.Name, &e.Gender, &e.LocationID, &e.State, &e.DOJ, &e.ExitDate, &e.Designation, &e.Department, &e.Email,
			&e.PAN, &e.UAN, &e.ESIC, &e.BankName, &e.Last4, &e.IFSC, &e.WeeklyOff, &e.FullDayMin, &e.ProjectID, &e.ProjectCode)
		return
	})
}

// StructuresInForce returns the active structures in force on a date with their components.
func (t *payrollTx) StructuresInForce(ctx context.Context, on time.Time) ([]payroll.StructRow, error) {
	return t.structures(ctx, on, on)
}

// StructuresOverlapping returns the active structures in force on any day of the window, oldest first.
func (t *payrollTx) StructuresOverlapping(ctx context.Context, start, end time.Time) ([]payroll.StructRow, error) {
	return t.structures(ctx, start, end)
}

func (t *payrollTx) structures(ctx context.Context, start, end time.Time) ([]payroll.StructRow, error) {
	rows_structs, qerr_structs := t.tx.Query(ctx, `SELECT s.employee_id, s.id, s.monthly_gross_paise, s.effective_from FROM employee_salary_structures s
		WHERE s.company_id=$1 AND s.is_active AND s.effective_from <= $2 AND (s.effective_to IS NULL OR s.effective_to >= $3)
		ORDER BY s.employee_id, s.effective_from`, t.cid, end, start)
	structs, err := collect(rows_structs, qerr_structs,
		func(r pgx.Row) (x payroll.StructRow, err error) {
			err = r.Scan(&x.EmployeeID, &x.ID, &x.Gross, &x.From)
			return
		})
	if err != nil {
		return nil, err
	}
	at := make(map[uuid.UUID]int, len(structs))
	for i := range structs {
		at[structs[i].ID] = i
	}
	type comp struct {
		sid uuid.UUID
		c   payroll.StructComp
	}
	rows_comps, qerr_comps := t.tx.Query(ctx, `SELECT c.structure_id, h.code, c.amount_paise, c.formula_override FROM employee_salary_components c JOIN salary_heads h ON h.id=c.salary_head_id
		JOIN employee_salary_structures s ON s.id=c.structure_id WHERE c.company_id=$1 AND s.is_active AND s.effective_from <= $2 AND (s.effective_to IS NULL OR s.effective_to >= $3)`, t.cid, end, start)
	comps, err := collect(rows_comps, qerr_comps,
		func(r pgx.Row) (x comp, err error) {
			err = r.Scan(&x.sid, &x.c.Code, &x.c.Amount, &x.c.Override)
			return
		})
	if err != nil {
		return nil, err
	}
	for _, c := range comps {
		if i, ok := at[c.sid]; ok {
			structs[i].Comps = append(structs[i].Comps, c.c)
		}
	}
	return structs, nil
}

func (t *payrollTx) Attendance(ctx context.Context, start, end time.Time) ([]payroll.AttRecord, error) {
	rows, err := t.tx.Query(ctx, `SELECT employee_id, to_char(business_date,'YYYY-MM-DD'), status::text, worked_min FROM att_daily WHERE company_id=$1 AND business_date BETWEEN $2 AND $3`, t.cid, start, end)
	return collect(rows, err, func(r pgx.Row) (x payroll.AttRecord, err error) {
		err = r.Scan(&x.Emp, &x.Date, &x.Status, &x.Worked)
		return
	})
}

func (t *payrollTx) LeaveDays(ctx context.Context, start, end time.Time) ([]payroll.LeaveRecord, error) {
	rows, err := t.tx.Query(ctx, `SELECT d.employee_id, to_char(d.day,'YYYY-MM-DD'), t.paid FROM leave_days d JOIN leave_applications a ON a.id=d.application_id AND a.status='APPROVED'
		JOIN leave_types t ON t.id=a.leave_type_id WHERE d.company_id=$1 AND d.active AND d.day BETWEEN $2 AND $3`, t.cid, start, end)
	return collect(rows, err, func(r pgx.Row) (x payroll.LeaveRecord, err error) {
		err = r.Scan(&x.Emp, &x.Date, &x.Paid)
		return
	})
}

func (t *payrollTx) PublicHolidays(ctx context.Context, start, end time.Time) ([]payroll.HolidayRecord, error) {
	rows, err := t.tx.Query(ctx, `SELECT to_char(holiday_date,'YYYY-MM-DD'), location_id FROM holidays WHERE company_id=$1 AND kind='PUBLIC' AND holiday_date BETWEEN $2 AND $3`, t.cid, start, end)
	return collect(rows, err, func(r pgx.Row) (x payroll.HolidayRecord, err error) {
		err = r.Scan(&x.Date, &x.Location)
		return
	})
}

func (t *payrollTx) YearToDate(ctx context.Context, fromKey, toKey int) ([]payroll.YTDRecord, error) {
	// off-cycle payouts are income of the month they were paid in, with their own tax already withheld
	rows, err := t.tx.Query(ctx, `SELECT employee_id, COALESCE(sum(gross),0)::bigint, COALESCE(sum(tds),0)::bigint FROM (
			SELECT i.employee_id, i.taxable_gross_paise AS gross, i.tds_paise AS tds FROM payroll_items i JOIN payroll_runs r ON r.id=i.run_id
			WHERE i.company_id=$1 AND r.status IN ('LOCKED','PAID') AND (r.pay_year*12 + r.pay_month) >= $2 AND (r.pay_year*12 + r.pay_month) < $3
			UNION ALL
			SELECT employee_id, COALESCE(taxable_paise,0), COALESCE(tds_paise,0) FROM payroll_retro_adjustments
			WHERE company_id=$1 AND status='PAID' AND disbursement='OFF_CYCLE' AND (EXTRACT(year FROM paid_at)::int*12 + EXTRACT(month FROM paid_at)::int) BETWEEN $2 AND $3
		) x GROUP BY employee_id`,
		t.cid, fromKey, toKey)
	return collect(rows, err, func(r pgx.Row) (x payroll.YTDRecord, err error) {
		err = r.Scan(&x.Emp, &x.Gross, &x.TDS)
		return
	})
}

func (t *payrollTx) DeclarationDocs(ctx context.Context, fy string) ([]payroll.DeclRecord, error) {
	rows, err := t.tx.Query(ctx, `SELECT employee_id, regime, verification_status, declarations_json, verified_json, id FROM employee_tax_declarations WHERE company_id=$1 AND financial_year=$2`, t.cid, fy)
	var ids []uuid.UUID
	out, err := collect(rows, err, func(r pgx.Row) (x payroll.DeclRecord, err error) {
		var id uuid.UUID
		err = r.Scan(&x.Emp, &x.Regime, &x.Status, &x.Declared, &x.Proven, &id)
		ids = append(ids, id)
		return
	})
	if err != nil {
		return nil, err
	}
	rows, err = t.tx.Query(ctx, `SELECT `+declLineCols+` FROM employee_tax_declaration_lines l WHERE l.company_id=$1 AND l.declaration_id = ANY($2)`, t.cid, ids)
	lines, err := collect(rows, err, scanDeclLine)
	if err != nil {
		return nil, err
	}
	for i := range out {
		for _, l := range lines {
			if l.DeclarationID == ids[i] {
				out[i].Lines = append(out[i].Lines, l)
			}
		}
	}
	return out, nil
}

func (t *payrollTx) FnfStatus(ctx context.Context, emp uuid.UUID) (status string, err error) {
	err = t.tx.QueryRow(ctx, `SELECT COALESCE((SELECT status FROM fnf_settlements WHERE company_id=$1 AND employee_id=$2), '')`, t.cid, emp).Scan(&status)
	return
}

func (t *payrollTx) FnfEmployees(ctx context.Context) (map[uuid.UUID]int, error) {
	rows, err := t.tx.Query(ctx, `SELECT employee_id, CASE WHEN salary_included THEN salary_year*12+salary_month ELSE 0 END FROM fnf_settlements WHERE company_id=$1`, t.cid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]int{}
	for rows.Next() {
		var id uuid.UUID
		var from int
		if err := rows.Scan(&id, &from); err != nil {
			return nil, err
		}
		out[id] = from
	}
	return out, rows.Err()
}

func (t *payrollTx) PendingArrears(ctx context.Context, reserve *uuid.UUID) ([]payroll.ArrearRecord, error) {
	rows, err := t.tx.Query(ctx, `SELECT id, employee_id, kind, lop_delta::float8, delta_paise, source_month, source_year FROM payroll_arrears WHERE company_id=$1 AND status='PENDING' AND (applied_run_id IS NULL OR applied_run_id IS NOT DISTINCT FROM $2) ORDER BY created_at`, t.cid, reserve)
	return collect(rows, err, func(r pgx.Row) (x payroll.ArrearRecord, err error) {
		err = r.Scan(&x.ID, &x.Emp, &x.Kind, &x.LOP, &x.Delta, &x.SourceMonth, &x.SourceYear)
		return
	})
}

func (t *payrollTx) PendingUniform(ctx context.Context, reserve *uuid.UUID) ([]payroll.Balance, error) {
	rows, err := t.tx.Query(ctx, `SELECT id, employee_id, amount_paise - recovered_paise FROM inv_salary_recoveries
		WHERE company_id=$1 AND status='PENDING' AND amount_paise > recovered_paise AND (payroll_run_id IS NULL OR payroll_run_id IS NOT DISTINCT FROM $2) ORDER BY created_at`, t.cid, reserve)
	return collect(rows, err, func(r pgx.Row) (x payroll.Balance, err error) {
		err = r.Scan(&x.ID, &x.Emp, &x.Amount)
		return
	})
}

func (t *payrollTx) InsurancePremiums(ctx context.Context, start, end time.Time) ([]payroll.Premium, error) {
	rows, err := t.tx.Query(ctx, `SELECT n.employee_id, sum(p.employee_premium_paise)::bigint
		FROM employee_insurance_enrollments n JOIN insurance_policies p ON p.company_id=n.company_id AND p.id=n.policy_id
		WHERE n.company_id=$1 AND n.status='ACTIVE' AND p.is_active AND p.employee_premium_paise > 0 AND p.valid_from <= $3 AND p.valid_to >= $2
		GROUP BY n.employee_id`, t.cid, start, end)
	return collect(rows, err, func(r pgx.Row) (x payroll.Premium, err error) {
		err = r.Scan(&x.Emp, &x.Amount)
		return
	})
}

// DueInstalments returns due or overdue instalments of running loans first, then pending
// program-advance recoveries, oldest first.
func (t *payrollTx) DueInstalments(ctx context.Context, reserve *uuid.UUID, year, month int) ([]payroll.Instalment, error) {
	rows_loans, qerr_loans := t.tx.Query(ctx, `SELECT s.id, s.employee_id, s.emi_paise - s.paid_paise, h.category = 'SALARY_ADVANCE'
		FROM loan_repayment_schedule s JOIN employee_loans l ON l.id = s.loan_id JOIN loan_advance_heads h ON h.id = l.head_id
		WHERE s.company_id=$1 AND s.status='PENDING' AND l.status='DISBURSED' AND s.emi_paise > s.paid_paise AND (s.due_year*12 + s.due_month) <= ($3::int*12 + $4::int)
		AND (s.payroll_run_id IS NULL OR s.payroll_run_id IS NOT DISTINCT FROM $2) ORDER BY s.due_year, s.due_month, s.installment_no`, t.cid, reserve, year, month)
	loans, err := collect(rows_loans, qerr_loans,
		func(r pgx.Row) (x payroll.Instalment, err error) {
			x.Kind = payroll.ReserveLoanSchedule
			err = r.Scan(&x.ID, &x.Emp, &x.Balance, &x.Advance)
			return
		})
	if err != nil {
		return nil, err
	}
	rows_recs, qerr_recs := t.tx.Query(ctx, `SELECT id, employee_id, amount_paise - recovered_paise FROM finance_recoveries
		WHERE company_id=$1 AND status='PENDING' AND amount_paise > recovered_paise AND (payroll_run_id IS NULL OR payroll_run_id IS NOT DISTINCT FROM $2) ORDER BY created_at`, t.cid, reserve)
	recs, err := collect(rows_recs, qerr_recs,
		func(r pgx.Row) (x payroll.Instalment, err error) {
			x.Kind, x.Advance = payroll.ReserveFinanceRecovery, true
			err = r.Scan(&x.ID, &x.Emp, &x.Balance)
			return
		})
	if err != nil {
		return nil, err
	}
	return append(loans, recs...), nil
}

func (t *payrollTx) ReserveArrear(ctx context.Context, id, run uuid.UUID, delta int64) error {
	_, err := t.tx.Exec(ctx, `UPDATE payroll_arrears SET applied_run_id=$2, delta_paise=$3 WHERE id=$1`, id, run, delta)
	return err
}

func (t *payrollTx) ReserveUniform(ctx context.Context, id uuid.UUID, take int64, run uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `UPDATE inv_salary_recoveries SET reserved_paise=$2::bigint, payroll_run_id=CASE WHEN $2::bigint > 0 THEN $3::uuid ELSE NULL END WHERE id=$1`, id, take, run)
	return err
}

// ReserveInstalment reserves an amount against a loan instalment or a program-advance
// recovery. kind is one of the payroll.Reserve* constants, never user input.
func (t *payrollTx) ReserveInstalment(ctx context.Context, kind string, id uuid.UUID, take int64, run uuid.UUID) error {
	table := "finance_recoveries"
	if kind == payroll.ReserveLoanSchedule {
		table = "loan_repayment_schedule"
	}
	_, err := t.tx.Exec(ctx, `UPDATE `+table+` SET reserved_paise=$2::bigint, payroll_run_id=CASE WHEN $2::bigint > 0 THEN $3::uuid ELSE NULL END WHERE id=$1`, id, take, run)
	return err
}

func (t *payrollTx) ApprovedOT(ctx context.Context, start, end time.Time) (map[uuid.UUID]int, error) {
	rows, err := t.tx.Query(ctx, `SELECT s.employee_id, sum(att_ot_minutes(s.employee_id, s.business_date))::int
		FROM att_ot_slots s JOIN employees e ON e.id = s.employee_id
		WHERE s.company_id = $1 AND s.status = 'APPROVED' AND s.business_date BETWEEN $2 AND $3
		  AND s.business_date >= e.doj AND (e.exit_date IS NULL OR s.business_date <= e.exit_date)
		GROUP BY s.employee_id`, t.cid, start, end)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]int{}
	var emp uuid.UUID
	var mins int
	_, err = pgx.ForEachRow(rows, []any{&emp, &mins}, func() error {
		out[emp] = mins
		return nil
	})
	return out, err
}

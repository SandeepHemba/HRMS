package postgres

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
	"github.com/SandeepHemba/HRMS/shared/domain"
)

// Employee loads the attributes the calculation depends on; the payroll state falls back to
// the company's GST state.
func (t *payrollTx) Employee(ctx context.Context, id uuid.UUID) (payroll.EmpFacts, error) {
	var e payroll.EmpFacts
	var g, st *string
	err := t.tx.QueryRow(ctx, `SELECT e.id, e.emp_code, trim(e.first_name || ' ' || e.last_name), e.gender::text, e.location_id, p.state_code::text, e.doj
		FROM employees e LEFT JOIN employee_payroll_profiles p ON p.employee_id = e.id WHERE e.id=$1 AND e.company_id=$2`, id, t.cid).
		Scan(&e.ID, &e.Code, &e.Name, &g, &e.LocationID, &st, &e.DOJ)
	if err != nil {
		return e, nr(err)
	}
	if g != nil {
		e.Gender = *g
	}
	if st != nil && *st != "" {
		e.State = *st
	} else if e.State, err = t.CompanyState(ctx); err != nil {
		return e, err
	}
	return e, nil
}

const structCols = `id, to_char(effective_from,'YYYY-MM-DD'), to_char(effective_to,'YYYY-MM-DD'), annual_ctc_paise, monthly_gross_paise, monthly_net_paise, note`

func scanStructure(r pgx.Row) (v payroll.StructureView, err error) {
	err = r.Scan(&v.ID, &v.EffectiveFrom, &v.EffectiveTo, &v.AnnualCTCPaise, &v.MonthlyGrossPaise, &v.MonthlyNetPaise, &v.Note)
	return
}

func (t *payrollTx) Structures(ctx context.Context, emp uuid.UUID) ([]payroll.StructureView, error) {
	rows, err := t.tx.Query(ctx, `SELECT `+structCols+` FROM employee_salary_structures WHERE company_id=$1 AND employee_id=$2 AND is_active ORDER BY effective_from DESC`, t.cid, emp)
	return collect(rows, err, scanStructure)
}

func (t *payrollTx) StructureComponents(ctx context.Context, structID uuid.UUID) ([]payroll.ComponentView, error) {
	rows, err := t.tx.Query(ctx, `SELECT c.salary_head_id, h.code, h.name, c.amount_paise, c.formula_override FROM employee_salary_components c
		JOIN salary_heads h ON h.id = c.salary_head_id WHERE c.structure_id=$1 ORDER BY h.display_order, h.code`, structID)
	return collect(rows, err, func(r pgx.Row) (c payroll.ComponentView, err error) {
		err = r.Scan(&c.HeadID, &c.HeadCode, &c.HeadName, &c.AmountPaise, &c.FormulaOverride)
		return
	})
}

func (t *payrollTx) OpenStructureForUpdate(ctx context.Context, emp uuid.UUID) (*payroll.StructureView, error) {
	v, err := scanStructure(t.tx.QueryRow(ctx, `SELECT `+structCols+` FROM employee_salary_structures WHERE company_id=$1 AND employee_id=$2 AND is_active AND effective_to IS NULL FOR UPDATE`, t.cid, emp))
	if nr(err) == domain.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func (t *payrollTx) CloseStructure(ctx context.Context, id uuid.UUID, from time.Time) error {
	_, err := t.tx.Exec(ctx, `UPDATE employee_salary_structures SET effective_to = $2::date - 1 WHERE id=$1`, id, from)
	return err
}

func (t *payrollTx) InsertStructure(ctx context.Context, emp uuid.UUID, from time.Time, ctc, gross, net int64, note string, by uuid.UUID) (sid uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `INSERT INTO employee_salary_structures (company_id, employee_id, effective_from, annual_ctc_paise, monthly_gross_paise, monthly_net_paise, note, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),$8) RETURNING id`, t.cid, emp, from, ctc, gross, net, note, by).Scan(&sid)
	return
}

func (t *payrollTx) InsertComponent(ctx context.Context, structID, headID uuid.UUID, amount int64, override *string) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO employee_salary_components (company_id, structure_id, salary_head_id, amount_paise, formula_override) VALUES ($1,$2,$3,$4,$5)`,
		t.cid, structID, headID, amount, override)
	return err
}

func (t *payrollTx) ProcessedPeriods(ctx context.Context, emp uuid.UUID, from time.Time) ([]payroll.ProcessedPeriod, error) {
	rows, err := t.tx.Query(ctx, `SELECT r.pay_month, r.pay_year, i.paid_days, i.basis_days, r.cutoff_start_date, r.cutoff_end_date FROM payroll_runs r JOIN payroll_items i ON i.run_id = r.id
		WHERE r.company_id=$1 AND i.employee_id=$2 AND r.status IN ('PROCESSED','LOCKED','PAID') AND r.cutoff_end_date >= $3 ORDER BY r.pay_year, r.pay_month`, t.cid, emp, from)
	return collect(rows, err, func(r pgx.Row) (x payroll.ProcessedPeriod, err error) {
		err = r.Scan(&x.Month, &x.Year, &x.Paid, &x.Basis, &x.Start, &x.End)
		return
	})
}

func (t *payrollTx) InsertRevisionArrears(ctx context.Context, emp uuid.UUID, month, year int, reason string, delta int64, by uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO payroll_arrears (company_id, employee_id, kind, source_month, source_year, reason, delta_paise, created_by)
		VALUES ($1,$2,'REVISION',$3,$4,$5,$6,$7)`, t.cid, emp, month, year, reason, delta, by)
	return err
}

// Profile returns the stored profile, or an empty one carrying the employee id.
func (t *payrollTx) Profile(ctx context.Context, emp uuid.UUID) (out payroll.ProfileView, err error) {
	out.EmployeeID = emp
	err = t.tx.QueryRow(ctx, `SELECT pan, uan, esic_no, state_code::text, bank_name, bank_account_last4, ifsc FROM employee_payroll_profiles WHERE company_id=$1 AND employee_id=$2`, t.cid, emp).
		Scan(&out.PAN, &out.UAN, &out.ESICNo, &out.StateCode, &out.BankName, &out.BankAccountLast, &out.IFSC)
	if nr(err) == domain.ErrNoRows {
		err = nil
	}
	return
}

func (t *payrollTx) UpsertProfile(ctx context.Context, emp uuid.UUID, in payroll.ProfileInput, enc, last4 *string) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO employee_payroll_profiles (company_id, employee_id, pan, uan, esic_no, state_code, bank_name, bank_account_enc, bank_account_last4, ifsc)
		VALUES ($1,$2,NULLIF($3,''),NULLIF($4,''),NULLIF($5,''),NULLIF($6,''),NULLIF($7,''),$8,$9,NULLIF($10,''))
		ON CONFLICT (company_id, employee_id) DO UPDATE SET pan=EXCLUDED.pan, uan=EXCLUDED.uan, esic_no=EXCLUDED.esic_no, state_code=EXCLUDED.state_code, bank_name=EXCLUDED.bank_name,
		  bank_account_enc=COALESCE(EXCLUDED.bank_account_enc, employee_payroll_profiles.bank_account_enc),
		  bank_account_last4=COALESCE(EXCLUDED.bank_account_last4, employee_payroll_profiles.bank_account_last4), ifsc=EXCLUDED.ifsc`,
		t.cid, emp, in.PAN, in.UAN, in.ESICNo, in.StateCode, in.BankName, enc, last4, in.IFSC)
	return err
}

// ---------------------------------------------------------------------------
// Tax declarations
// ---------------------------------------------------------------------------

const declCols = `d.id, d.employee_id, e.emp_code, trim(e.first_name || ' ' || e.last_name), d.financial_year, d.regime, d.declarations_json, d.verified_json,
	d.declared_total_paise, d.verified_total_paise, d.verification_status, d.remarks, to_char(d.updated_at,'YYYY-MM-DD"T"HH24:MI:SS"Z"')`

const declFrom = ` FROM employee_tax_declarations d JOIN employees e ON e.id=d.employee_id `

func scanDecl(r pgx.Row) (v payroll.DeclView, err error) {
	var dj, vj []byte
	if err = r.Scan(&v.ID, &v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.FinancialYear, &v.Regime, &dj, &vj, &v.DeclaredTotalPaise, &v.VerifiedTotalPaise, &v.Status, &v.Remarks, &v.UpdatedAt); err != nil {
		return v, err
	}
	_ = json.Unmarshal(dj, &v.Declarations)
	_ = json.Unmarshal(vj, &v.Verified)
	return v, nil
}

func (t *payrollTx) DeclarationOf(ctx context.Context, emp uuid.UUID, fy string) (*payroll.DeclView, error) {
	d, err := scanDecl(t.tx.QueryRow(ctx, `SELECT `+declCols+declFrom+`WHERE d.company_id=$1 AND d.employee_id=$2 AND d.financial_year=$3`, t.cid, emp, fy))
	if nr(err) == domain.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func (t *payrollTx) Declaration(ctx context.Context, id uuid.UUID) (payroll.DeclView, error) {
	d, err := scanDecl(t.tx.QueryRow(ctx, `SELECT `+declCols+declFrom+`WHERE d.id=$1`, id))
	return d, nr(err)
}

func (t *payrollTx) DeclarationForUpdate(ctx context.Context, id uuid.UUID) (payroll.DeclView, error) {
	d, err := scanDecl(t.tx.QueryRow(ctx, `SELECT `+declCols+declFrom+`WHERE d.id=$1 AND d.company_id=$2 FOR UPDATE OF d`, id, t.cid))
	return d, nr(err)
}

func (t *payrollTx) UpsertDeclaration(ctx context.Context, emp uuid.UUID, fy, regime string, doc payroll.DeclDoc, total int64) (did uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `INSERT INTO employee_tax_declarations (company_id, employee_id, financial_year, regime, declarations_json, declared_total_paise)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (company_id, employee_id, financial_year) DO UPDATE SET regime=EXCLUDED.regime, declarations_json=EXCLUDED.declarations_json,
		  declared_total_paise=EXCLUDED.declared_total_paise, verification_status='PENDING', verified_json='{}', verified_total_paise=0, verified_by=NULL, verified_at=NULL, remarks=NULL
		RETURNING id`, t.cid, emp, fy, regime, jsonb(doc), total).Scan(&did)
	return
}

func (t *payrollTx) Declarations(ctx context.Context, status, fy string) ([]payroll.DeclView, error) {
	rows, err := t.tx.Query(ctx, `SELECT `+declCols+declFrom+`
		WHERE d.company_id=$1 AND d.financial_year=$2 AND ($3='' OR d.verification_status=$3) ORDER BY d.updated_at DESC LIMIT 500`, t.cid, fy, status)
	return collect(rows, err, scanDecl)
}

func (t *payrollTx) SetVerdict(ctx context.Context, id uuid.UUID, status string, doc payroll.DeclDoc, total int64, remarks string, by uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `UPDATE employee_tax_declarations SET verification_status=$3, verified_json=$4, verified_total_paise=$5, remarks=NULLIF($6,''), verified_by=$7, verified_at=now() WHERE id=$1 AND company_id=$2`,
		id, t.cid, status, jsonb(doc), total, remarks, by)
	return err
}

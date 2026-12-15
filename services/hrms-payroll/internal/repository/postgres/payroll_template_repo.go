package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
)

const templateCols = `t.id, t.code, t.name, t.description, t.project_id, pr.code, t.location_id, l.name, t.department_id, d.name, t.designation_id, g.name,
	t.area_code, t.annual_ctc_paise, t.monthly_gross_paise, t.is_active, t.updated_at`

const templateFrom = ` FROM salary_structure_templates t
	LEFT JOIN projects pr ON pr.id = t.project_id LEFT JOIN locations l ON l.id = t.location_id
	LEFT JOIN departments d ON d.id = t.department_id LEFT JOIN designations g ON g.id = t.designation_id `

func scanTemplate(r pgx.Row) (v payroll.TemplateView, err error) {
	err = r.Scan(&v.ID, &v.Code, &v.Name, &v.Description, &v.ProjectID, &v.Project, &v.LocationID, &v.Location, &v.DepartmentID, &v.Department,
		&v.DesignationID, &v.Designation, &v.AreaCode, &v.AnnualCTCPaise, &v.MonthlyGrossPaise, &v.IsActive, &v.UpdatedAt)
	v.Scope = "SCOPED"
	if v.ProjectID == nil && v.LocationID == nil && v.DepartmentID == nil && v.DesignationID == nil && v.AreaCode == "" {
		v.Scope = "GLOBAL"
	}
	return
}

func (t *payrollTx) Templates(ctx context.Context) ([]payroll.TemplateView, error) {
	rows, err := t.tx.Query(ctx, `SELECT `+templateCols+templateFrom+` WHERE t.company_id=$1 ORDER BY t.is_active DESC, t.code`, t.cid)
	return collect(rows, err, scanTemplate)
}

func (t *payrollTx) Template(ctx context.Context, id uuid.UUID) (payroll.TemplateView, error) {
	v, err := scanTemplate(t.tx.QueryRow(ctx, `SELECT `+templateCols+templateFrom+` WHERE t.id=$1 AND t.company_id=$2`, id, t.cid))
	if err != nil {
		return v, nr(err)
	}
	rows, err := t.tx.Query(ctx, `SELECT c.salary_head_id, h.code, h.name, c.amount_paise, c.formula_override FROM salary_template_components c
		JOIN salary_heads h ON h.id = c.salary_head_id WHERE c.template_id=$1 ORDER BY h.display_order, h.code`, id)
	v.Components, err = collect(rows, err, func(r pgx.Row) (c payroll.ComponentView, err error) {
		err = r.Scan(&c.HeadID, &c.HeadCode, &c.HeadName, &c.AmountPaise, &c.FormulaOverride)
		return
	})
	return v, err
}

func (t *payrollTx) InsertTemplate(ctx context.Context, w payroll.TemplateWrite, by uuid.UUID) (id uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `INSERT INTO salary_structure_templates (company_id, code, name, description, project_id, location_id, department_id, designation_id, area_code,
		annual_ctc_paise, monthly_gross_paise, is_active, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING id`,
		t.cid, w.Code, w.Name, w.Description, w.ProjectID, w.LocationID, w.DepartmentID, w.DesignationID, w.AreaCode, w.AnnualCTCPaise, w.MonthlyGrossPaise, w.Active, by).Scan(&id)
	return
}

func (t *payrollTx) UpdateTemplate(ctx context.Context, id uuid.UUID, w payroll.TemplateWrite) error {
	_, err := t.tx.Exec(ctx, `UPDATE salary_structure_templates SET name=$3, description=$4, project_id=$5, location_id=$6, department_id=$7, designation_id=$8, area_code=$9,
		annual_ctc_paise=$10, monthly_gross_paise=$11, is_active=$12 WHERE id=$1 AND company_id=$2`,
		id, t.cid, w.Name, w.Description, w.ProjectID, w.LocationID, w.DepartmentID, w.DesignationID, w.AreaCode, w.AnnualCTCPaise, w.MonthlyGrossPaise, w.Active)
	return err
}

func (t *payrollTx) ReplaceTemplateComponents(ctx context.Context, id uuid.UUID, comps []payroll.TemplateComponent) error {
	if _, err := t.tx.Exec(ctx, `DELETE FROM salary_template_components WHERE template_id=$1 AND company_id=$2`, id, t.cid); err != nil {
		return err
	}
	for _, c := range comps {
		if _, err := t.tx.Exec(ctx, `INSERT INTO salary_template_components (company_id, template_id, salary_head_id, amount_paise, formula_override) VALUES ($1,$2,$3,$4,$5)`,
			t.cid, id, c.HeadID, c.AmountPaise, c.FormulaOverride); err != nil {
			return err
		}
	}
	return nil
}

func (t *payrollTx) MatchEmployees(ctx context.Context, f payroll.MatchFilter, companyState string, limit int) ([]payroll.MatchedEmployee, error) {
	rows, err := t.tx.Query(ctx, `SELECT e.id, e.emp_code, trim(e.first_name || ' ' || e.last_name), e.gender::text, e.location_id, COALESCE(NULLIF(p.state_code::text, ''), $2), e.doj,
			COALESCE(d.name, ''), g.name, COALESCE(pr.code, ''), COALESCE(l.name, ''),
			to_char(s.effective_from, 'YYYY-MM-DD'), s.annual_ctc_paise, s.monthly_gross_paise,
			EXISTS (SELECT 1 FROM payroll_items i JOIN payroll_runs r ON r.id = i.run_id WHERE i.employee_id = e.id AND r.status = 'DRAFT')
		FROM employees e
		LEFT JOIN employee_payroll_profiles p ON p.employee_id = e.id
		LEFT JOIN departments d ON d.id = e.department_id LEFT JOIN designations g ON g.id = e.designation_id
		LEFT JOIN projects pr ON pr.id = e.project_id LEFT JOIN locations l ON l.id = e.location_id
		LEFT JOIN employee_salary_structures s ON s.employee_id = e.id AND s.is_active AND s.effective_to IS NULL
		WHERE e.company_id = $1 AND e.status IN ('ACTIVE', 'ON_NOTICE')
		  AND ($3::uuid IS NULL OR e.project_id = $3) AND ($4::uuid IS NULL OR e.location_id = $4)
		  AND ($5::uuid IS NULL OR e.department_id = $5) AND ($6::uuid IS NULL OR e.designation_id = $6)
		  AND ($7::text = '' OR COALESCE(NULLIF(p.state_code::text, ''), $2) = $7)
		ORDER BY e.emp_code LIMIT $8`,
		t.cid, companyState, f.ProjectID, f.LocationID, f.DepartmentID, f.DesignationID, f.AreaCode, limit)
	return collect(rows, err, func(r pgx.Row) (m payroll.MatchedEmployee, err error) {
		var gender *string
		err = r.Scan(&m.ID, &m.Code, &m.Name, &gender, &m.LocationID, &m.State, &m.DOJ, &m.Department, &m.Designation, &m.Project, &m.Location,
			&m.CurrentFrom, &m.CurrentCTCPaise, &m.CurrentGrossPaise, &m.InDraftRun)
		if gender != nil {
			m.Gender = *gender
		}
		return
	})
}

func (t *payrollTx) SetStructureTemplate(ctx context.Context, structID, template uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `UPDATE employee_salary_structures SET template_id=$2 WHERE id=$1 AND company_id=$3`, structID, template, t.cid)
	return err
}

func (t *payrollTx) InsertTemplateApplication(ctx context.Context, tmpl uuid.UUID, from time.Time, applied, skipped int, overwrite bool, note string, by uuid.UUID) (id uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `INSERT INTO salary_template_applications (company_id, template_id, effective_from, applied_count, skipped_count, overwrite, note, applied_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, t.cid, tmpl, from, applied, skipped, overwrite, note, by).Scan(&id)
	return
}

func (t *payrollTx) TemplateApplications(ctx context.Context, tmpl uuid.UUID) ([]payroll.TemplateApplication, error) {
	rows, err := t.tx.Query(ctx, `SELECT a.id, a.template_id, to_char(a.effective_from, 'YYYY-MM-DD'), a.applied_count, a.skipped_count, a.overwrite, a.note, COALESCE(u.full_name, ''), a.created_at
		FROM salary_template_applications a LEFT JOIN users u ON u.id = a.applied_by WHERE a.company_id=$1 AND a.template_id=$2 ORDER BY a.created_at DESC LIMIT 50`, t.cid, tmpl)
	return collect(rows, err, func(r pgx.Row) (a payroll.TemplateApplication, err error) {
		err = r.Scan(&a.ID, &a.TemplateID, &a.EffectiveFrom, &a.Applied, &a.Skipped, &a.Overwrite, &a.Note, &a.AppliedBy, &a.CreatedAt)
		return
	})
}

package payroll

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/engine"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

// DeclDoc is the declaration payload (all amounts annual, paise).
type DeclDoc struct {
	Sec80C        int64 `json:"sec_80c_paise" binding:"min=0,max=10000000000"`
	Sec80D        int64 `json:"sec_80d_paise" binding:"min=0,max=10000000000"`
	NPS80CCD1B    int64 `json:"nps_80ccd1b_paise" binding:"min=0,max=10000000000"`
	HRARentAnnual int64 `json:"hra_rent_annual_paise" binding:"min=0,max=10000000000"`
	HRAMetro      bool  `json:"hra_metro"`
	Other         int64 `json:"other_paise" binding:"min=0,max=10000000000"`
	HRAExemption  int64 `json:"hra_exemption_paise"` // derived by the server; admins may override on verification
}

type DeclInput struct {
	Regime        string  `json:"regime" binding:"required,oneof=NEW OLD"`
	FinancialYear string  `json:"financial_year"`
	Declarations  DeclDoc `json:"declarations"`
}

type RegimeProjection struct {
	Regime           string `json:"regime"`
	AnnualGrossPaise int64  `json:"annual_taxable_gross_paise"`
	TaxablePaise     int64  `json:"taxable_income_paise"`
	AnnualTaxPaise   int64  `json:"annual_tax_paise"`
	MonthlyTDSPaise  int64  `json:"monthly_tds_paise"`
}

type DeclView struct {
	ID                 uuid.UUID `json:"id"`
	EmployeeID         uuid.UUID `json:"employee_id"`
	EmpCode            string    `json:"emp_code,omitempty"`
	EmployeeName       string    `json:"employee_name,omitempty"`
	FinancialYear      string    `json:"financial_year"`
	Regime             string    `json:"regime"`
	Declarations       DeclDoc   `json:"declarations"`
	Verified           DeclDoc   `json:"verified"`
	DeclaredTotalPaise int64     `json:"declared_total_paise"`
	VerifiedTotalPaise int64     `json:"verified_total_paise"`
	Status             string    `json:"verification_status"`
	Remarks            *string   `json:"remarks"`
	UpdatedAt          string    `json:"updated_at"`
}

type MyDecl struct {
	FinancialYear string             `json:"financial_year"`
	Declaration   *DeclView          `json:"declaration"`
	Projection    []RegimeProjection `json:"projection"`
	HasStructure  bool               `json:"has_structure"`
}

const declCols = `d.id, d.employee_id, e.emp_code, trim(e.first_name || ' ' || e.last_name), d.financial_year, d.regime, d.declarations_json, d.verified_json,
	d.declared_total_paise, d.verified_total_paise, d.verification_status, d.remarks, to_char(d.updated_at,'YYYY-MM-DD"T"HH24:MI:SS"Z"')`

func scanDecl(r pgx.Row) (DeclView, error) {
	var v DeclView
	var dj, vj []byte
	err := r.Scan(&v.ID, &v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.FinancialYear, &v.Regime, &dj, &vj, &v.DeclaredTotalPaise, &v.VerifiedTotalPaise, &v.Status, &v.Remarks, &v.UpdatedAt)
	if err != nil {
		return v, err
	}
	_ = json.Unmarshal(dj, &v.Declarations)
	_ = json.Unmarshal(vj, &v.Verified)
	return v, nil
}

func (d DeclDoc) total() int64 {
	return min64(d.Sec80C, 15000000) + min64(d.Sec80D, 10000000) + min64(d.NPS80CCD1B, 5000000) + d.HRAExemption + d.Other
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func (d DeclDoc) engine() engine.Declaration {
	return engine.Declaration{Sec80C: d.Sec80C, Sec80D: d.Sec80D, HRAExemption: d.HRAExemption, NPS80CCD1B: d.NPS80CCD1B, Other: d.Other}
}

// hraExemption = min(HRA received, rent − 10% of basic, 50% (metro) or 40% of basic), floored at zero.
func hraExemption(d DeclDoc, annualHRA, annualBasic int64) int64 {
	if d.HRARentAnnual <= 0 || annualHRA <= 0 {
		return 0
	}
	pct := int64(40)
	if d.HRAMetro {
		pct = 50
	}
	ex := min64(annualHRA, min64(d.HRARentAnnual-annualBasic/10, annualBasic*pct/100))
	if ex < 0 {
		return 0
	}
	return ex
}

// annualFigures returns the employee's annual taxable gross, HRA and basic from the current structure.
func (s *Service) annualFigures(ctx context.Context, tx pgx.Tx, cid, empID uuid.UUID) (gross, hra, basic int64, ok bool, err error) {
	hist, err := loadHistory(ctx, tx, cid, empID)
	if err != nil || hist.Current == nil {
		return 0, 0, 0, false, err
	}
	heads, err := loadHeads(ctx, tx, cid, true)
	if err != nil {
		return 0, 0, 0, false, err
	}
	byID := map[uuid.UUID]HeadView{}
	for _, h := range heads {
		byID[h.ID] = h
	}
	for _, c := range hist.Current.Components {
		h := byID[c.HeadID]
		if h.HeadType == "EARNING" && h.IsTaxable {
			gross += c.AmountPaise * 12
		}
		switch h.Code {
		case "HRA":
			hra = c.AmountPaise * 12
		case "BASIC":
			basic = c.AmountPaise * 12
		}
	}
	return gross, hra, basic, true, nil
}

func (s *Service) project(ctx context.Context, tx pgx.Tx, cid uuid.UUID, fy string, gross int64, doc DeclDoc, status string) ([]RegimeProjection, error) {
	out := []RegimeProjection{}
	for _, r := range []engine.Regime{engine.NewRegime, engine.OldRegime} {
		cfg, err := loadRegime(ctx, tx, cid, fy, r)
		if err != nil {
			return nil, err
		}
		d := engine.Declaration{}
		if r == engine.OldRegime && status != "REJECTED" {
			d = doc.engine()
		}
		t := engine.TaxableIncome(gross, r, cfg, d)
		tax := engine.AnnualTax(t, cfg)
		out = append(out, RegimeProjection{Regime: string(r), AnnualGrossPaise: gross, TaxablePaise: t, AnnualTaxPaise: tax, MonthlyTDSPaise: engine.Pct(tax, 1, 12, engine.RoundNearestRupee)})
	}
	return out, nil
}

func (s *Service) MyTaxDeclaration(ctx context.Context, p middleware.Principal, fy string) (out MyDecl, err error) {
	if fy == "" {
		fy = defaultFY
	}
	out.FinancialYear = fy
	out.Projection = []RegimeProjection{}
	err = s.tx(ctx, p, "tax declaration", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		id, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		var doc DeclDoc
		status := ""
		d, err := scanDecl(tx.QueryRow(ctx, `SELECT `+declCols+` FROM employee_tax_declarations d JOIN employees e ON e.id=d.employee_id WHERE d.company_id=$1 AND d.employee_id=$2 AND d.financial_year=$3`, cid, id, fy))
		if err == nil {
			out.Declaration = &d
			doc, status = effectiveDoc(d), d.Status
		} else if err != pgx.ErrNoRows {
			return err
		}
		gross, _, _, ok, err := s.annualFigures(ctx, tx, cid, id)
		if err != nil {
			return err
		}
		out.HasStructure = ok
		if ok {
			out.Projection, err = s.project(ctx, tx, cid, fy, gross, doc, status)
		}
		return err
	})
	return
}

// effectiveDoc: verified figures once verified, the employee's own figures while pending.
func effectiveDoc(d DeclView) DeclDoc {
	if d.Status == "VERIFIED" {
		return d.Verified
	}
	return d.Declarations
}

func (s *Service) SubmitTaxDeclaration(ctx context.Context, p middleware.Principal, in DeclInput) (out MyDecl, err error) {
	fy := in.FinancialYear
	if fy == "" {
		fy = defaultFY
	}
	if !fyRe.MatchString(fy) {
		return out, httpx.Validation(map[string]string{"financial_year": "use e.g. 2026-27"})
	}
	err = s.tx(ctx, p, "tax declaration", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		id, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		_, hra, basic, _, err := s.annualFigures(ctx, tx, cid, id)
		if err != nil {
			return err
		}
		doc := in.Declarations
		doc.HRAExemption = hraExemption(doc, hra, basic)
		var prev any
		if pd, perr := scanDecl(tx.QueryRow(ctx, `SELECT `+declCols+` FROM employee_tax_declarations d JOIN employees e ON e.id=d.employee_id WHERE d.company_id=$1 AND d.employee_id=$2 AND d.financial_year=$3`, cid, id, fy)); perr == nil {
			prev = pd
		}
		var did uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO employee_tax_declarations (company_id, employee_id, financial_year, regime, declarations_json, declared_total_paise)
			VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (company_id, employee_id, financial_year) DO UPDATE SET regime=EXCLUDED.regime, declarations_json=EXCLUDED.declarations_json,
			  declared_total_paise=EXCLUDED.declared_total_paise, verification_status='PENDING', verified_json='{}', verified_total_paise=0, verified_by=NULL, verified_at=NULL, remarks=NULL
			RETURNING id`, cid, id, fy, in.Regime, jsonb(doc), doc.total()).Scan(&did); err != nil {
			return err
		}
		nd, err := scanDecl(tx.QueryRow(ctx, `SELECT `+declCols+` FROM employee_tax_declarations d JOIN employees e ON e.id=d.employee_id WHERE d.id=$1`, did))
		if err != nil {
			return err
		}
		if err := auditLog(ctx, q, cid, "TAX_DECLARATION_SUBMITTED", "employee_tax_declarations", did.String(), prev, nd, ""); err != nil {
			return err
		}
		out = MyDecl{FinancialYear: fy, Declaration: &nd}
		gross, _, _, ok, err := s.annualFigures(ctx, tx, cid, id)
		if err != nil {
			return err
		}
		out.HasStructure = ok
		out.Projection = []RegimeProjection{}
		if ok {
			out.Projection, err = s.project(ctx, tx, cid, fy, gross, doc, "PENDING")
		}
		return err
	})
	return
}

func (s *Service) ListDeclarations(ctx context.Context, p middleware.Principal, status, fy string) (out []DeclView, err error) {
	if fy == "" {
		fy = defaultFY
	}
	err = s.tx(ctx, p, "tax declaration", func(ctx context.Context, tx pgx.Tx, _ *db.Queries, cid uuid.UUID) error {
		rows, err := tx.Query(ctx, `SELECT `+declCols+` FROM employee_tax_declarations d JOIN employees e ON e.id=d.employee_id
			WHERE d.company_id=$1 AND d.financial_year=$2 AND ($3='' OR d.verification_status=$3) ORDER BY d.updated_at DESC LIMIT 500`, cid, fy, status)
		if err != nil {
			return err
		}
		defer rows.Close()
		out = []DeclView{}
		for rows.Next() {
			v, err := scanDecl(rows)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

type VerifyInput struct {
	Status   string   `json:"status" binding:"required,oneof=VERIFIED REJECTED"`
	Verified *DeclDoc `json:"verified"` // defaults to the declared figures
	Remarks  string   `json:"remarks" binding:"max=300"`
}

func (s *Service) VerifyDeclaration(ctx context.Context, p middleware.Principal, id uuid.UUID, in VerifyInput) (out DeclView, err error) {
	if in.Status == "REJECTED" && len(in.Remarks) < 3 {
		return out, httpx.Validation(map[string]string{"remarks": "give a reason for rejecting"})
	}
	err = s.tx(ctx, p, "tax declaration", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		prev, err := scanDecl(tx.QueryRow(ctx, `SELECT `+declCols+` FROM employee_tax_declarations d JOIN employees e ON e.id=d.employee_id WHERE d.id=$1 AND d.company_id=$2 FOR UPDATE OF d`, id, cid))
		if err != nil {
			return err
		}
		doc := prev.Declarations
		if in.Verified != nil {
			doc = *in.Verified
		}
		vt := doc.total()
		if in.Status == "REJECTED" {
			doc, vt = DeclDoc{}, 0
		}
		if _, err := tx.Exec(ctx, `UPDATE employee_tax_declarations SET verification_status=$3, verified_json=$4, verified_total_paise=$5, remarks=NULLIF($6,''), verified_by=$7, verified_at=now() WHERE id=$1 AND company_id=$2`,
			id, cid, in.Status, jsonb(doc), vt, in.Remarks, p.UserID); err != nil {
			return err
		}
		out, err = scanDecl(tx.QueryRow(ctx, `SELECT `+declCols+` FROM employee_tax_declarations d JOIN employees e ON e.id=d.employee_id WHERE d.id=$1`, id))
		if err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "TDS_DECLARATION_"+in.Status, "employee_tax_declarations", id.String(), prev, out, in.Remarks)
	})
	return
}

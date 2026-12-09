package payroll

import (
	"context"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/engine"
	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// TaxDeclTx is the persistence behind employee tax declarations.
type TaxDeclTx interface {
	DeclarationOf(ctx context.Context, emp uuid.UUID, fy string) (*DeclView, error) // nil when none
	Declaration(ctx context.Context, id uuid.UUID) (DeclView, error)
	DeclarationForUpdate(ctx context.Context, id uuid.UUID) (DeclView, error)
	// UpsertDeclaration stores a submission and resets its verification; returns its id.
	UpsertDeclaration(ctx context.Context, emp uuid.UUID, fy, regime string, doc DeclDoc, total int64) (uuid.UUID, error)
	Declarations(ctx context.Context, status, fy string) ([]DeclView, error)
	SetVerdict(ctx context.Context, id uuid.UUID, status string, doc DeclDoc, total int64, remarks string, by uuid.UUID) error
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

// effectiveDoc: verified figures once verified, the employee's own figures while pending.
func effectiveDoc(d DeclView) DeclDoc {
	if d.Status == "VERIFIED" {
		return d.Verified
	}
	return d.Declarations
}

// annualFigures returns the employee's annual taxable gross, HRA and basic from the current structure.
func annualFigures(ctx context.Context, tx Tx, empID uuid.UUID) (gross, hra, basic int64, ok bool, err error) {
	hist, err := loadHistory(ctx, tx, empID)
	if err != nil || hist.Current == nil {
		return 0, 0, 0, false, err
	}
	heads, err := tx.Heads(ctx, true)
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

func project(ctx context.Context, tx Tx, fy string, gross int64, doc DeclDoc, status string) ([]RegimeProjection, error) {
	out := []RegimeProjection{}
	for _, r := range []engine.Regime{engine.NewRegime, engine.OldRegime} {
		cfg, err := loadRegime(ctx, tx, fy, r)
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

func (s *Service) MyTaxDeclaration(ctx context.Context, a domain.Actor, fy string) (out MyDecl, err error) {
	if fy == "" {
		fy = DefaultFY
	}
	out.FinancialYear = fy
	out.Projection = []RegimeProjection{}
	err = s.do(ctx, a, "tax declaration", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		id, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		var doc DeclDoc
		status := ""
		d, err := tx.DeclarationOf(ctx, id, fy)
		if err != nil {
			return err
		}
		if d != nil {
			out.Declaration = d
			doc, status = effectiveDoc(*d), d.Status
		}
		gross, _, _, ok, err := annualFigures(ctx, tx, id)
		if err != nil {
			return err
		}
		out.HasStructure = ok
		if ok {
			out.Projection, err = project(ctx, tx, fy, gross, doc, status)
		}
		return err
	})
	return
}

func (s *Service) SubmitTaxDeclaration(ctx context.Context, a domain.Actor, in DeclInput) (out MyDecl, err error) {
	fy := in.FinancialYear
	if fy == "" {
		fy = DefaultFY
	}
	if !fyRe.MatchString(fy) {
		return out, domerr.Validation(map[string]string{"financial_year": "use e.g. 2026-27"})
	}
	err = s.do(ctx, a, "tax declaration", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		id, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		_, hra, basic, _, err := annualFigures(ctx, tx, id)
		if err != nil {
			return err
		}
		doc := in.Declarations
		doc.HRAExemption = hraExemption(doc, hra, basic)
		var prev any
		if pd, perr := tx.DeclarationOf(ctx, id, fy); perr == nil && pd != nil {
			prev = *pd
		}
		did, err := tx.UpsertDeclaration(ctx, id, fy, in.Regime, doc, doc.total())
		if err != nil {
			return err
		}
		nd, err := tx.Declaration(ctx, did)
		if err != nil {
			return err
		}
		if err := audit(ctx, tx, cid, "TAX_DECLARATION_SUBMITTED", "employee_tax_declarations", did.String(), prev, nd, ""); err != nil {
			return err
		}
		out = MyDecl{FinancialYear: fy, Declaration: &nd}
		gross, _, _, ok, err := annualFigures(ctx, tx, id)
		if err != nil {
			return err
		}
		out.HasStructure = ok
		out.Projection = []RegimeProjection{}
		if ok {
			out.Projection, err = project(ctx, tx, fy, gross, doc, "PENDING")
		}
		return err
	})
	return
}

func (s *Service) ListDeclarations(ctx context.Context, a domain.Actor, status, fy string) (out []DeclView, err error) {
	if fy == "" {
		fy = DefaultFY
	}
	err = s.do(ctx, a, "tax declaration", func(ctx context.Context, tx Tx, _ uuid.UUID) (err error) {
		out, err = tx.Declarations(ctx, status, fy)
		return
	})
	return
}

func (s *Service) VerifyDeclaration(ctx context.Context, a domain.Actor, id uuid.UUID, in VerifyInput) (out DeclView, err error) {
	if in.Status == "REJECTED" && len(in.Remarks) < 3 {
		return out, domerr.Validation(map[string]string{"remarks": "give a reason for rejecting"})
	}
	err = s.do(ctx, a, "tax declaration", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		prev, err := tx.DeclarationForUpdate(ctx, id)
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
		if err := tx.SetVerdict(ctx, id, in.Status, doc, vt, in.Remarks, a.UserID); err != nil {
			return err
		}
		if out, err = tx.Declaration(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "TDS_DECLARATION_"+in.Status, "employee_tax_declarations", id.String(), prev, out, in.Remarks)
	})
	return
}

package payroll

import (
	"context"
	"encoding/json"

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

// landlordPANAbove is the annual rent (₹1,00,000, in paise) above which the landlord's PAN must be declared.
const landlordPANAbove = 100_000_00

func checkLandlordPAN(d DeclDoc) error {
	switch {
	case d.LandlordPAN != "" && !panRe.MatchString(d.LandlordPAN):
		return domerr.Validation(map[string]string{"landlord_pan": "use the format ABCDE1234F"})
	case d.LandlordPAN == "" && d.HRARentAnnual > landlordPANAbove:
		return domerr.Validation(map[string]string{"landlord_pan": "required when annual rent is above ₹1,00,000"})
	}
	return nil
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

// taxDoc is what counts for TDS from a stored declaration.
func (r DeclRecord) taxDoc(proofOnly bool) DeclDoc {
	var declared, verified DeclDoc
	_ = json.Unmarshal(r.Declared, &declared)
	_ = json.Unmarshal(r.Proven, &verified)
	return taxDoc(r.Status, declared, verified, r.Lines, proofOnly)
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
		if out.ProofMode, err = tx.ProofMode(ctx, fy); err != nil {
			return err
		}
		out.ProofRequired = ProofRequired(out.ProofMode, int(s.now().Month()))
		d, err := tx.DeclarationOf(ctx, id, fy)
		if err != nil {
			return err
		}
		if d != nil {
			if err := withLines(ctx, tx, d); err != nil {
				return err
			}
			out.Declaration = d
			doc, status = taxDoc(d.Status, d.Declarations, d.Verified, d.Lines, out.ProofRequired), d.Status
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
	if err := checkLandlordPAN(in.Declarations); err != nil {
		return out, err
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
		old, rejected := []DeclLine(nil), false
		if p, ok := prev.(DeclView); ok {
			// lines of a declaration made before line reviews existed are written down first
			if old, err = ensureLines(ctx, tx, p); err != nil {
				return err
			}
			rejected = p.Status == "REJECTED"
		}
		did, err := tx.UpsertDeclaration(ctx, id, fy, in.Regime, doc, doc.total())
		if err != nil {
			return err
		}
		if rejected { // the whole declaration was turned down: every section is reviewed again
			for _, l := range old {
				if err := tx.DeleteDeclLine(ctx, did, l.Section); err != nil {
					return err
				}
			}
		}
		if err := syncLines(ctx, tx, did, doc); err != nil {
			return err
		}
		nd, err := tx.Declaration(ctx, did)
		if err != nil {
			return err
		}
		if err := summarise(ctx, tx, nd, nil); err != nil {
			return err
		}
		if nd, err = tx.Declaration(ctx, did); err != nil {
			return err
		}
		if err := withLines(ctx, tx, &nd); err != nil {
			return err
		}
		mode, err := tx.ProofMode(ctx, fy)
		if err != nil {
			return err
		}
		if err := audit(ctx, tx, cid, "TAX_DECLARATION_SUBMITTED", "employee_tax_declarations", did.String(), prev, nd, ""); err != nil {
			return err
		}
		out = MyDecl{FinancialYear: fy, Declaration: &nd, ProofMode: mode, ProofRequired: ProofRequired(mode, int(s.now().Month()))}
		gross, _, _, ok, err := annualFigures(ctx, tx, id)
		if err != nil {
			return err
		}
		out.HasStructure = ok
		out.Projection = []RegimeProjection{}
		if ok {
			out.Projection, err = project(ctx, tx, fy, gross, taxDoc(nd.Status, nd.Declarations, nd.Verified, nd.Lines, out.ProofRequired), nd.Status)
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
		lines, err := ensureLines(ctx, tx, prev)
		if err != nil {
			return err
		}
		if err := tx.SetVerdict(ctx, id, in.Status, doc, vt, in.Remarks, a.UserID); err != nil {
			return err
		}
		// a verdict on the whole declaration is a verdict on each of its sections
		now := s.now()
		for _, l := range lines {
			l.Status, l.ReviewedBy, l.ReviewedAt, l.Remarks, l.Verified, l.VerifiedEligible = LineRejected, &a.UserID, &now, nil, nil, nil
			if in.Remarks != "" {
				l.Remarks = &in.Remarks
			}
			if in.Status != "REJECTED" {
				v := declaredBySection(doc)[l.Section]
				l.Status, l.Verified, l.VerifiedEligible = LineApproved, &v[0], &v[1]
			}
			if err := tx.SaveDeclLine(ctx, l); err != nil {
				return err
			}
		}
		if out, err = tx.Declaration(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "TDS_DECLARATION_"+in.Status, "employee_tax_declarations", id.String(), prev, out, in.Remarks)
	})
	return
}

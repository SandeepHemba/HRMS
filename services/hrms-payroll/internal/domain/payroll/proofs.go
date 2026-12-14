package payroll

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

// Declared sections that are reviewed one by one.
const (
	Section80C   = "80C"
	Section80D   = "80D"
	SectionHRA   = "HRA"
	Section80CCD = "80CCD"
	SectionOther = "OTHER"
)

var sections = []string{Section80C, Section80D, SectionHRA, Section80CCD, SectionOther}

// Review status of one declared section.
const (
	LinePending  = "PENDING"
	LineApproved = "APPROVED"
	LineRejected = "REJECTED"
)

// Actual-proof mode: while it applies, a section counts only once HR has approved it.
const (
	ProofModeOff = "OFF" // pending declarations are used provisionally
	ProofModeQ4  = "Q4"  // proofs are required for January to March
	ProofModeOn  = "ON"  // proofs are required now
)

// ProofRequired tells whether the pay month must use approved amounts only.
func ProofRequired(mode string, month int) bool {
	return mode == ProofModeOn || (mode == ProofModeQ4 && month <= 3)
}

const (
	// MaxProofBytes is the largest accepted proof file.
	MaxProofBytes   = 5 << 20
	maxProofsPerTax = 10
)

// DeclLine is one declared section with its review. For HRA the declared and verified amounts are the annual
// rent and the eligible amounts are the exemption derived from it.
type DeclLine struct {
	DeclarationID    uuid.UUID  `json:"-"`
	Section          string     `json:"section"`
	Declared         int64      `json:"declared_paise"`
	DeclaredEligible int64      `json:"declared_eligible_paise"`
	Status           string     `json:"status"`
	Verified         *int64     `json:"verified_paise"`
	VerifiedEligible *int64     `json:"verified_eligible_paise"`
	Remarks          *string    `json:"reviewer_remarks"`
	ReviewedBy       *uuid.UUID `json:"reviewed_by"`
	ReviewedByName   string     `json:"reviewed_by_name,omitempty"`
	ReviewedAt       *time.Time `json:"reviewed_at"`
	Proofs           []Proof    `json:"proofs"`
}

// Proof is one uploaded file.
type Proof struct {
	ID            uuid.UUID `json:"id"`
	DeclarationID uuid.UUID `json:"-"`
	Section       string    `json:"section"`
	FileName      string    `json:"file_name"`
	ContentType   string    `json:"content_type"`
	Size          int64     `json:"size_bytes"`
	Key           string    `json:"-"`
	UploadedAt    time.Time `json:"uploaded_at"`
}

// ProofFile is a stored proof with its bytes.
type ProofFile struct {
	Proof
	Data []byte
}

// ReviewInput is HR's decision on one section.
type ReviewInput struct {
	Status   string `json:"status" binding:"required,oneof=APPROVED REJECTED"`
	Verified *int64 `json:"verified_paise" binding:"omitempty,min=0,max=10000000000"`
	Remarks  string `json:"remarks" binding:"max=300"`
}

// ProofSettings is the actual-proof mode of one financial year.
type ProofSettings struct {
	FinancialYear string `json:"financial_year"`
	Mode          string `json:"mode" binding:"required,oneof=OFF Q4 ON"`
}

// ProofTx is the persistence behind reviewed declaration lines and their files.
type ProofTx interface {
	DeclLines(ctx context.Context, decl uuid.UUID) ([]DeclLine, error)
	SaveDeclLine(ctx context.Context, l DeclLine) error
	DeleteDeclLine(ctx context.Context, decl uuid.UUID, section string) error
	// SetDeclSummary stores what the line reviews add up to.
	SetDeclSummary(ctx context.Context, decl uuid.UUID, status string, verified DeclDoc, total int64, by *uuid.UUID) error
	Proofs(ctx context.Context, decl uuid.UUID) ([]Proof, error)
	Proof(ctx context.Context, id uuid.UUID) (Proof, uuid.UUID, error) // the proof and its employee
	InsertProof(ctx context.Context, p Proof, by uuid.UUID) error
	RemoveProof(ctx context.Context, id uuid.UUID) error
	ProofMode(ctx context.Context, fy string) (string, error)
	SetProofMode(ctx context.Context, fy, mode string, by uuid.UUID) error
}

// objectReader is the optional ability of the object store to hand the bytes back, so that a proof can be
// shown in the browser instead of only being downloaded.
type objectReader interface {
	Get(ctx context.Context, key string) (io.ReadCloser, error)
}

// declaredBySection is what a submitted document claims per section: the amount and the part that counts.
func declaredBySection(d DeclDoc) map[string][2]int64 {
	return map[string][2]int64{
		Section80C: {d.Sec80C, d.Sec80C}, Section80D: {d.Sec80D, d.Sec80D}, SectionHRA: {d.HRARentAnnual, d.HRAExemption},
		Section80CCD: {d.NPS80CCD1B, d.NPS80CCD1B}, SectionOther: {d.Other, d.Other},
	}
}

func (d *DeclDoc) set(section string, amount, eligible int64) {
	switch section {
	case Section80C:
		d.Sec80C = eligible
	case Section80D:
		d.Sec80D = eligible
	case SectionHRA:
		d.HRARentAnnual, d.HRAExemption = amount, eligible
	case Section80CCD:
		d.NPS80CCD1B = eligible
	case SectionOther:
		d.Other = eligible
	}
}

// taxDoc is the deductions that count for TDS. An approved section counts what HR verified and a rejected one
// nothing; a pending one counts as declared, unless actual proof is required.
func taxDoc(status string, declared, verified DeclDoc, lines []DeclLine, proofOnly bool) DeclDoc {
	if status == "REJECTED" {
		return DeclDoc{}
	}
	if len(lines) == 0 { // declared before line reviews existed
		if status == "VERIFIED" {
			return verified
		}
		if proofOnly {
			return DeclDoc{}
		}
		return declared
	}
	out := DeclDoc{HRAMetro: declared.HRAMetro, LandlordPAN: declared.LandlordPAN}
	for _, l := range lines {
		switch {
		case l.Status == LineApproved && l.Verified != nil && l.VerifiedEligible != nil:
			out.set(l.Section, *l.Verified, *l.VerifiedEligible)
		case l.Status == LinePending && !proofOnly:
			out.set(l.Section, l.Declared, l.DeclaredEligible)
		}
	}
	return out
}

// ensureLines returns the reviewable lines of a declaration, creating them for one that was submitted before
// line reviews existed.
func ensureLines(ctx context.Context, tx Tx, d DeclView) ([]DeclLine, error) {
	lines, err := tx.DeclLines(ctx, d.ID)
	if err != nil || len(lines) > 0 {
		return lines, err
	}
	verified := declaredBySection(d.Verified)
	for _, s := range sections {
		v := declaredBySection(d.Declarations)[s]
		if v[0] <= 0 {
			continue
		}
		l := DeclLine{DeclarationID: d.ID, Section: s, Declared: v[0], DeclaredEligible: v[1], Status: LinePending}
		switch d.Status {
		case "VERIFIED":
			amount, eligible := verified[s][0], verified[s][1]
			l.Status, l.Verified, l.VerifiedEligible = LineApproved, &amount, &eligible
		case "REJECTED":
			l.Status = LineRejected
		}
		if err := tx.SaveDeclLine(ctx, l); err != nil {
			return nil, err
		}
	}
	return tx.DeclLines(ctx, d.ID)
}

// syncLines follows a new submission: a section whose figures changed goes back to PENDING, an unchanged one
// keeps its review and a section no longer declared is dropped.
func syncLines(ctx context.Context, tx Tx, decl uuid.UUID, doc DeclDoc) error {
	old, err := tx.DeclLines(ctx, decl)
	if err != nil {
		return err
	}
	by := map[string]DeclLine{}
	for _, l := range old {
		by[l.Section] = l
	}
	for _, s := range sections {
		v := declaredBySection(doc)[s]
		l, had := by[s]
		switch {
		case v[0] <= 0:
			if had {
				err = tx.DeleteDeclLine(ctx, decl, s)
			}
		case !had || l.Declared != v[0] || l.DeclaredEligible != v[1]:
			err = tx.SaveDeclLine(ctx, DeclLine{DeclarationID: decl, Section: s, Declared: v[0], DeclaredEligible: v[1], Status: LinePending})
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// summarise stores on the declaration what its lines add up to: PENDING while any section waits for review.
func summarise(ctx context.Context, tx Tx, d DeclView, by *uuid.UUID) error {
	lines, err := tx.DeclLines(ctx, d.ID)
	if err != nil || len(lines) == 0 {
		return err
	}
	status := "VERIFIED"
	for _, l := range lines {
		if l.Status == LinePending {
			status, by = "PENDING", nil
		}
	}
	doc := taxDoc("VERIFIED", d.Declarations, d.Verified, lines, true)
	return tx.SetDeclSummary(ctx, d.ID, status, doc, doc.total(), by)
}

// withLines attaches the lines and their files to a declaration.
func withLines(ctx context.Context, tx Tx, d *DeclView) error {
	lines, err := ensureLines(ctx, tx, *d)
	if err != nil {
		return err
	}
	proofs, err := tx.Proofs(ctx, d.ID)
	if err != nil {
		return err
	}
	for i := range lines {
		lines[i].Proofs = []Proof{}
		for _, p := range proofs {
			if p.Section == lines[i].Section {
				lines[i].Proofs = append(lines[i].Proofs, p)
			}
		}
	}
	d.Lines = lines
	return nil
}

func lineOf(lines []DeclLine, section string) *DeclLine {
	for i := range lines {
		if lines[i].Section == section {
			return &lines[i]
		}
	}
	return nil
}

// DeclarationDetail is one declaration with its reviewable lines and files.
func (s *Service) DeclarationDetail(ctx context.Context, a domain.Actor, id uuid.UUID) (out DeclView, err error) {
	err = s.do(ctx, a, "tax declaration", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		if out, err = tx.Declaration(ctx, id); err != nil {
			return err
		}
		return withLines(ctx, tx, &out)
	})
	return
}

// UploadProof stores a receipt against one declared section of the caller's own declaration.
func (s *Service) UploadProof(ctx context.Context, a domain.Actor, fy, section, filename string, r io.Reader, size int64) (out DeclView, err error) {
	if fy == "" {
		fy = DefaultFY
	}
	types := map[string]string{".pdf": "application/pdf", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg"}
	name := path.Base(strings.ReplaceAll(filename, "\\", "/"))
	ext := strings.ToLower(path.Ext(name))
	want, ok := types[ext]
	switch {
	case !ok:
		return out, domerr.Validation(map[string]string{"file": "only PDF, JPG or PNG receipts are accepted"})
	case size <= 0 || size > MaxProofBytes:
		return out, domerr.Validation(map[string]string{"file": "the file must be under 5 MB"})
	case len(name) > 200:
		return out, domerr.Validation(map[string]string{"file": "the file name is too long"})
	}
	// trust the bytes, not the name
	br := bufio.NewReader(r)
	head, _ := br.Peek(512)
	if http.DetectContentType(head) != want {
		return out, domerr.Validation(map[string]string{"file": "the file content does not match a PDF, JPG or PNG"})
	}
	if s.Store == nil {
		return out, domerr.Unavailable("object storage is not configured", nil)
	}
	err = s.do(ctx, a, "tax declaration", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		emp, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		d, err := tx.DeclarationOf(ctx, emp, fy)
		if err != nil {
			return err
		}
		if d == nil {
			return domerr.Conflict("submit your declaration before uploading proofs")
		}
		if _, err := tx.DeclarationForUpdate(ctx, d.ID); err != nil {
			return err
		}
		if err := withLines(ctx, tx, d); err != nil {
			return err
		}
		l := lineOf(d.Lines, section)
		if l == nil {
			return domerr.Validation(map[string]string{"section": "declare an amount under this section first"})
		}
		if l.Status == LineApproved {
			return domerr.Conflict("this section is already approved")
		}
		if len(l.Proofs) >= maxProofsPerTax {
			return domerr.Conflict(fmt.Sprintf("at most %d files per section", maxProofsPerTax))
		}
		p := Proof{ID: uuid.New(), DeclarationID: d.ID, Section: section, FileName: name, ContentType: want, Size: size}
		p.Key = fmt.Sprintf("tax-proofs/%s/%s/%s/%s%s", cid, emp, fy, p.ID, ext)
		if err := s.Store.Put(ctx, p.Key, br, size, want); err != nil {
			return err
		}
		if err := tx.InsertProof(ctx, p, a.UserID); err != nil {
			return err
		}
		if l.Status == LineRejected { // new evidence goes back for review
			if err := tx.SaveDeclLine(ctx, DeclLine{DeclarationID: d.ID, Section: section, Declared: l.Declared, DeclaredEligible: l.DeclaredEligible, Status: LinePending}); err != nil {
				return err
			}
			if err := summarise(ctx, tx, *d, nil); err != nil {
				return err
			}
			if err := s.rebuildDrafts(ctx, tx, cid); err != nil {
				return err
			}
		}
		if err := audit(ctx, tx, cid, "TAX_PROOF_UPLOADED", "employee_tax_declarations", d.ID.String(), nil, map[string]any{"section": section, "file": name, "proof_id": p.ID}, ""); err != nil {
			return err
		}
		if out, err = tx.Declaration(ctx, d.ID); err != nil {
			return err
		}
		return withLines(ctx, tx, &out)
	})
	return
}

// RemoveProof takes a file of the caller's own declaration away again, until its section is approved.
func (s *Service) RemoveProof(ctx context.Context, a domain.Actor, id uuid.UUID) error {
	return s.do(ctx, a, "tax proof", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		emp, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		p, owner, err := tx.Proof(ctx, id)
		if err != nil {
			return err
		}
		if owner != emp {
			return domain.ErrNoRows
		}
		lines, err := tx.DeclLines(ctx, p.DeclarationID)
		if err != nil {
			return err
		}
		if l := lineOf(lines, p.Section); l != nil && l.Status == LineApproved {
			return domerr.Conflict("this section is already approved")
		}
		if err := tx.RemoveProof(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "TAX_PROOF_REMOVED", "employee_tax_declarations", p.DeclarationID.String(), map[string]any{"section": p.Section, "file": p.FileName}, nil, "")
	})
}

// ProofContent reads a stored proof. own restricts it to the caller's own files.
func (s *Service) ProofContent(ctx context.Context, a domain.Actor, id uuid.UUID, own bool) (out ProofFile, err error) {
	store, ok := s.Store.(objectReader)
	if !ok {
		return out, domerr.Unavailable("object storage is not configured", nil)
	}
	err = s.do(ctx, a, "tax proof", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		p, owner, err := tx.Proof(ctx, id)
		if err != nil {
			return err
		}
		if own {
			emp, err := employeeOf(ctx, tx, a)
			if err != nil {
				return err
			}
			if owner != emp {
				return domain.ErrNoRows
			}
		}
		out.Proof = p
		return nil
	})
	if err != nil {
		return
	}
	rc, err := store.Get(ctx, out.Key)
	if err != nil {
		return out, err
	}
	defer rc.Close()
	out.Data, err = io.ReadAll(io.LimitReader(rc, MaxProofBytes))
	return
}

// ReviewDeclLine approves or rejects one section and recalculates the open draft runs.
func (s *Service) ReviewDeclLine(ctx context.Context, a domain.Actor, id uuid.UUID, section string, in ReviewInput) (out DeclView, err error) {
	remarks := strings.TrimSpace(in.Remarks)
	if in.Status == LineRejected && len([]rune(remarks)) < 3 {
		return out, domerr.Validation(map[string]string{"remarks": "give a reason for rejecting"})
	}
	if in.Status == LineApproved && in.Verified == nil {
		return out, domerr.Validation(map[string]string{"verified_paise": "enter the approved amount"})
	}
	err = s.do(ctx, a, "tax declaration", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		d, err := tx.DeclarationForUpdate(ctx, id)
		if err != nil {
			return err
		}
		lines, err := ensureLines(ctx, tx, d)
		if err != nil {
			return err
		}
		l := lineOf(lines, section)
		if l == nil {
			return domain.ErrNoRows
		}
		if in.Status == LineApproved && *in.Verified > l.Declared {
			return domerr.Validation(map[string]string{"verified_paise": "cannot be more than the declared amount"})
		}
		prev := *l
		now := s.now()
		l.Status, l.ReviewedBy, l.ReviewedAt, l.Verified, l.VerifiedEligible, l.Remarks = in.Status, &a.UserID, &now, nil, nil, nil
		if remarks != "" {
			l.Remarks = &remarks
		}
		if in.Status == LineApproved {
			amount, eligible := *in.Verified, *in.Verified
			if section == SectionHRA { // the approved rent decides the exemption
				_, hra, basic, _, err := annualFigures(ctx, tx, d.EmployeeID)
				if err != nil {
					return err
				}
				doc := d.Declarations
				doc.HRARentAnnual = amount
				eligible = hraExemption(doc, hra, basic)
			}
			l.Verified, l.VerifiedEligible = &amount, &eligible
		}
		if err := tx.SaveDeclLine(ctx, *l); err != nil {
			return err
		}
		if err := summarise(ctx, tx, d, &a.UserID); err != nil {
			return err
		}
		if err := audit(ctx, tx, cid, "TAX_PROOF_"+in.Status, "employee_tax_declarations", id.String(), prev, *l, remarks); err != nil {
			return err
		}
		if err := s.rebuildDrafts(ctx, tx, cid); err != nil {
			return err
		}
		if out, err = tx.Declaration(ctx, id); err != nil {
			return err
		}
		return withLines(ctx, tx, &out)
	})
	return
}

// rebuildDrafts recalculates the open DRAFT runs, so their TDS follows a changed declaration at once.
func (s *Service) rebuildDrafts(ctx context.Context, tx Tx, cid uuid.UUID) error {
	runs, err := tx.Runs(ctx)
	if err != nil {
		return err
	}
	for _, r := range runs {
		if r.Status != "DRAFT" {
			continue
		}
		if _, err := tx.RunForUpdate(ctx, r.ID); err != nil {
			return err
		}
		if _, err := s.buildDraft(ctx, tx, cid, r.ID, r.PayMonth, r.PayYear, true); err != nil {
			return err
		}
	}
	return nil
}

// GetProofSettings returns the actual-proof mode of a financial year.
func (s *Service) GetProofSettings(ctx context.Context, a domain.Actor, fy string) (out ProofSettings, err error) {
	if fy == "" {
		fy = DefaultFY
	}
	out.FinancialYear = fy
	err = s.do(ctx, a, "proof settings", func(ctx context.Context, tx Tx, _ uuid.UUID) (err error) {
		out.Mode, err = tx.ProofMode(ctx, fy)
		return
	})
	return
}

// PutProofSettings switches the actual-proof mode and recalculates the open draft runs.
func (s *Service) PutProofSettings(ctx context.Context, a domain.Actor, in ProofSettings) (out ProofSettings, err error) {
	if in.FinancialYear == "" {
		in.FinancialYear = DefaultFY
	}
	if !fyRe.MatchString(in.FinancialYear) {
		return out, domerr.Validation(map[string]string{"financial_year": "use e.g. 2026-27"})
	}
	err = s.do(ctx, a, "proof settings", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		prev, err := tx.ProofMode(ctx, in.FinancialYear)
		if err != nil {
			return err
		}
		if err := tx.SetProofMode(ctx, in.FinancialYear, in.Mode, a.UserID); err != nil {
			return err
		}
		if err := audit(ctx, tx, cid, "TAX_PROOF_MODE_SET", "tax_proof_settings", in.FinancialYear, map[string]any{"mode": prev}, map[string]any{"mode": in.Mode}, ""); err != nil {
			return err
		}
		return s.rebuildDrafts(ctx, tx, cid)
	})
	return in, err
}

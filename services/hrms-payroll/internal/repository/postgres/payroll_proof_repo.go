package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-payroll/internal/domain/payroll"
)

const declLineCols = `l.declaration_id, l.section, l.declared_paise, l.declared_eligible_paise, l.status, l.verified_paise, l.verified_eligible_paise,
	l.reviewer_remarks, l.reviewed_by, COALESCE((SELECT u.full_name FROM users u WHERE u.id = l.reviewed_by), ''), l.reviewed_at`

func scanDeclLine(r pgx.Row) (l payroll.DeclLine, err error) {
	err = r.Scan(&l.DeclarationID, &l.Section, &l.Declared, &l.DeclaredEligible, &l.Status, &l.Verified, &l.VerifiedEligible, &l.Remarks, &l.ReviewedBy, &l.ReviewedByName, &l.ReviewedAt)
	return
}

func (t *payrollTx) DeclLines(ctx context.Context, decl uuid.UUID) ([]payroll.DeclLine, error) {
	rows, err := t.tx.Query(ctx, `SELECT `+declLineCols+` FROM employee_tax_declaration_lines l WHERE l.company_id=$1 AND l.declaration_id=$2
		ORDER BY array_position(ARRAY['80C','80D','HRA','80CCD','OTHER'], l.section)`, t.cid, decl)
	return collect(rows, err, scanDeclLine)
}

func (t *payrollTx) SaveDeclLine(ctx context.Context, l payroll.DeclLine) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO employee_tax_declaration_lines (company_id, declaration_id, section, declared_paise, declared_eligible_paise, status,
			verified_paise, verified_eligible_paise, reviewer_remarks, reviewed_by, reviewed_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		ON CONFLICT (declaration_id, section) DO UPDATE SET declared_paise=EXCLUDED.declared_paise, declared_eligible_paise=EXCLUDED.declared_eligible_paise,
			status=EXCLUDED.status, verified_paise=EXCLUDED.verified_paise, verified_eligible_paise=EXCLUDED.verified_eligible_paise,
			reviewer_remarks=EXCLUDED.reviewer_remarks, reviewed_by=EXCLUDED.reviewed_by, reviewed_at=EXCLUDED.reviewed_at, updated_at=now()`,
		t.cid, l.DeclarationID, l.Section, l.Declared, l.DeclaredEligible, l.Status, l.Verified, l.VerifiedEligible, l.Remarks, l.ReviewedBy, l.ReviewedAt)
	return err
}

func (t *payrollTx) DeleteDeclLine(ctx context.Context, decl uuid.UUID, section string) error {
	_, err := t.tx.Exec(ctx, `DELETE FROM employee_tax_declaration_lines WHERE company_id=$1 AND declaration_id=$2 AND section=$3`, t.cid, decl, section)
	return err
}

func (t *payrollTx) SetDeclSummary(ctx context.Context, decl uuid.UUID, status string, verified payroll.DeclDoc, total int64, by *uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `UPDATE employee_tax_declarations SET verification_status=$3, verified_json=$4, verified_total_paise=$5, remarks=NULL,
		verified_by=$6, verified_at=CASE WHEN $6::uuid IS NULL THEN NULL ELSE now() END WHERE id=$1 AND company_id=$2`, decl, t.cid, status, jsonb(verified), total, by)
	return err
}

const proofCols = `p.id, p.declaration_id, p.section, p.file_name, p.content_type, p.size_bytes, p.minio_key, p.uploaded_at`

func scanProof(r pgx.Row) (p payroll.Proof, err error) {
	err = r.Scan(&p.ID, &p.DeclarationID, &p.Section, &p.FileName, &p.ContentType, &p.Size, &p.Key, &p.UploadedAt)
	return
}

func (t *payrollTx) Proofs(ctx context.Context, decl uuid.UUID) ([]payroll.Proof, error) {
	rows, err := t.tx.Query(ctx, `SELECT `+proofCols+` FROM employee_tax_proofs p WHERE p.company_id=$1 AND p.declaration_id=$2 AND p.removed_at IS NULL ORDER BY p.uploaded_at, p.id`, t.cid, decl)
	return collect(rows, err, scanProof)
}

func (t *payrollTx) Proof(ctx context.Context, id uuid.UUID) (p payroll.Proof, emp uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `SELECT `+proofCols+`, d.employee_id FROM employee_tax_proofs p JOIN employee_tax_declarations d ON d.id=p.declaration_id
		WHERE p.company_id=$1 AND p.id=$2 AND p.removed_at IS NULL`, t.cid, id).
		Scan(&p.ID, &p.DeclarationID, &p.Section, &p.FileName, &p.ContentType, &p.Size, &p.Key, &p.UploadedAt, &emp)
	return p, emp, nr(err)
}

func (t *payrollTx) InsertProof(ctx context.Context, p payroll.Proof, by uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO employee_tax_proofs (id, company_id, declaration_id, section, file_name, content_type, size_bytes, minio_key, uploaded_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, p.ID, t.cid, p.DeclarationID, p.Section, p.FileName, p.ContentType, p.Size, p.Key, by)
	return err
}

func (t *payrollTx) RemoveProof(ctx context.Context, id uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `UPDATE employee_tax_proofs SET removed_at=now() WHERE company_id=$1 AND id=$2`, t.cid, id)
	return err
}

func (t *payrollTx) ProofMode(ctx context.Context, fy string) (mode string, err error) {
	err = t.tx.QueryRow(ctx, `SELECT COALESCE((SELECT mode FROM tax_proof_settings WHERE company_id=$1 AND financial_year=$2), 'OFF')`, t.cid, fy).Scan(&mode)
	return
}

func (t *payrollTx) SetProofMode(ctx context.Context, fy, mode string, by uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO tax_proof_settings (company_id, financial_year, mode, updated_by) VALUES ($1,$2,$3,$4)
		ON CONFLICT (company_id, financial_year) DO UPDATE SET mode=EXCLUDED.mode, updated_by=EXCLUDED.updated_by, updated_at=now()`, t.cid, fy, mode, by)
	return err
}

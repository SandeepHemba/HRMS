package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-operations/internal/domain/people"
)

const docSelect = `SELECT d.id, d.employee_id, e.emp_code, trim(e.first_name||' '||e.last_name), d.doc_type, d.title, d.content_type, d.size_bytes, d.is_verified, d.verified_at, d.uploaded_by, d.created_at
	FROM employee_documents d JOIN employees e ON e.company_id=d.company_id AND e.id=d.employee_id`

func scanDoc(r pgx.Row) (v people.DocumentView, err error) {
	err = r.Scan(&v.ID, &v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.DocType, &v.Title, &v.ContentType, &v.SizeBytes, &v.IsVerified, &v.VerifiedAt, &v.UploadedBy, &v.CreatedAt)
	return
}

func (t *peopleTx) InsertDocument(ctx context.Context, d people.NewDocument) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO employee_documents (id, company_id, employee_id, doc_type, title, file_minio_key, content_type, size_bytes, uploaded_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, d.ID, t.cid, d.EmployeeID, d.DocType, d.Title, d.Key, d.ContentType, d.Size, d.UploadedBy)
	return err
}

func (t *peopleTx) Document(ctx context.Context, id uuid.UUID) (people.DocumentView, error) {
	v, err := scanDoc(t.tx.QueryRow(ctx, docSelect+` WHERE d.id=$1 AND d.company_id=$2`, id, t.cid))
	return v, nr(err)
}

func (t *peopleTx) ListDocuments(ctx context.Context, employee *uuid.UUID, verified string, size, offset int) ([]people.DocumentView, error) {
	rows, err := t.tx.Query(ctx, docSelect+` WHERE d.company_id=$1 AND ($2::uuid IS NULL OR d.employee_id=$2) AND ($3='' OR d.is_verified=($3='true'))
		ORDER BY d.created_at DESC LIMIT $4 OFFSET $5`, t.cid, employee, verified, size, offset)
	return collect(rows, err, scanDoc)
}

func (t *peopleTx) DocumentRef(ctx context.Context, id uuid.UUID) (key, title string, employee uuid.UUID, err error) {
	err = t.tx.QueryRow(ctx, `SELECT file_minio_key, title, employee_id FROM employee_documents WHERE id=$1 AND company_id=$2`, id, t.cid).Scan(&key, &title, &employee)
	return key, title, employee, nr(err)
}

func (t *peopleTx) SetDocumentVerified(ctx context.Context, id uuid.UUID, verified bool, by uuid.UUID) (bool, error) {
	tag, err := t.tx.Exec(ctx, `UPDATE employee_documents SET is_verified=$3, verified_by=CASE WHEN $3 THEN $4::uuid END, verified_at=CASE WHEN $3 THEN now() END WHERE id=$1 AND company_id=$2`, id, t.cid, verified, by)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (t *peopleTx) OwnDocument(ctx context.Context, id, employee uuid.UUID) (key string, verified bool, err error) {
	err = t.tx.QueryRow(ctx, `SELECT file_minio_key, is_verified FROM employee_documents WHERE id=$1 AND company_id=$2 AND employee_id=$3`, id, t.cid, employee).Scan(&key, &verified)
	return key, verified, nr(err)
}

func (t *peopleTx) DeleteDocument(ctx context.Context, id uuid.UUID) error {
	_, err := t.tx.Exec(ctx, `DELETE FROM employee_documents WHERE id=$1 AND company_id=$2`, id, t.cid)
	return err
}

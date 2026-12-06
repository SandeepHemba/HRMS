package people

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/middleware"
)

var docTypes = map[string]bool{"PAN": true, "GOV_ID": true, "DRIVING_LICENCE": true, "OFFER_LETTER": true, "APPOINTMENT_LETTER": true, "EXPERIENCE_LETTER": true, "OTHER": true}

type DocumentView struct {
	ID           uuid.UUID  `json:"id"`
	EmployeeID   uuid.UUID  `json:"employee_id"`
	EmpCode      string     `json:"emp_code"`
	EmployeeName string     `json:"employee_name"`
	DocType      string     `json:"doc_type"`
	Title        string     `json:"title"`
	ContentType  string     `json:"content_type"`
	SizeBytes    int64      `json:"size_bytes"`
	IsVerified   bool       `json:"is_verified"`
	VerifiedAt   *time.Time `json:"verified_at"`
	UploadedBy   uuid.UUID  `json:"uploaded_by"`
	CreatedAt    time.Time  `json:"created_at"`
}

const docSelect = `SELECT d.id, d.employee_id, e.emp_code, trim(e.first_name||' '||e.last_name), d.doc_type, d.title, d.content_type, d.size_bytes, d.is_verified, d.verified_at, d.uploaded_by, d.created_at
	FROM employee_documents d JOIN employees e ON e.company_id=d.company_id AND e.id=d.employee_id`

func scanDoc(r pgx.Row) (v DocumentView, err error) {
	err = r.Scan(&v.ID, &v.EmployeeID, &v.EmpCode, &v.EmployeeName, &v.DocType, &v.Title, &v.ContentType, &v.SizeBytes, &v.IsVerified, &v.VerifiedAt, &v.UploadedBy, &v.CreatedAt)
	return
}

// UploadDocument stores a file in the vault. An employee uploads for themselves (employee == nil);
// an administrator names the employee (offer and appointment letters).
func (s *Service) UploadDocument(ctx context.Context, p middleware.Principal, employee *uuid.UUID, docType, title, filename string, r io.Reader, size int64) (out DocumentView, err error) {
	title = clean(title)
	if !docTypes[docType] {
		return out, httpx.Validation(map[string]string{"doc_type": "unknown document type"})
	}
	if title == "" || len(title) > 160 {
		return out, httpx.Validation(map[string]string{"title": "title is required (up to 160 characters)"})
	}
	body, ext, ct, err := checkFile(filename, size, r)
	if err != nil {
		return out, err
	}
	if s.Store == nil {
		return out, httpx.Conflict("file storage is not configured")
	}
	err = s.tx(ctx, p, "document", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		emp := uuid.Nil
		if employee != nil {
			if p.Role != "COMPANY_ADMIN" {
				return httpx.Forbidden("you may only upload your own documents")
			}
			emp = *employee
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM employees WHERE id=$1 AND company_id=$2)`, emp, cid).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return httpx.NotFound("employee not found")
			}
		} else {
			me, err := employeeOf(ctx, tx, p)
			if err != nil {
				return err
			}
			emp = me
		}
		id := uuid.New()
		key := fmt.Sprintf("documents/%s/%s/%s%s", cid, emp, id, ext)
		if err := s.Store.Put(ctx, key, body, size, ct); err != nil {
			return httpx.Unavailable("file storage is unavailable", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO employee_documents (id, company_id, employee_id, doc_type, title, file_minio_key, content_type, size_bytes, uploaded_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id, cid, emp, docType, title, key, ct, size, p.UserID); err != nil {
			_ = s.Store.Remove(ctx, key)
			return err
		}
		if err := auditLog(ctx, q, cid, "document.upload", "employee_document", id.String(), nil, map[string]any{"employee_id": emp, "doc_type": docType}, ""); err != nil {
			return err
		}
		out, err = scanDoc(tx.QueryRow(ctx, docSelect+` WHERE d.id=$1 AND d.company_id=$2`, id, cid))
		return err
	})
	return
}

// ListDocuments lists the caller's own vault, or (admin) a company-wide view filtered by employee or verification.
func (s *Service) ListDocuments(ctx context.Context, p middleware.Principal, admin bool, employee *uuid.UUID, verified string, page, size int) (out []DocumentView, err error) {
	out = []DocumentView{}
	if verified != "" && verified != "true" && verified != "false" {
		return out, httpx.Validation(map[string]string{"verified": "use true or false"})
	}
	err = s.tx(ctx, p, "document", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		scope := employee
		if !admin {
			me, err := employeeOf(ctx, tx, p)
			if err != nil {
				return err
			}
			scope = &me
		}
		rows, err := tx.Query(ctx, docSelect+` WHERE d.company_id=$1 AND ($2::uuid IS NULL OR d.employee_id=$2) AND ($3='' OR d.is_verified=($3='true'))
			ORDER BY d.created_at DESC LIMIT $4 OFFSET $5`, cid, scope, verified, size, (page-1)*size)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v, err := scanDoc(rows)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}

func (s *Service) DocumentURL(ctx context.Context, p middleware.Principal, admin bool, id uuid.UUID) (url string, exp time.Time, err error) {
	if s.Store == nil {
		return "", exp, httpx.Conflict("file storage is not configured")
	}
	err = s.tx(ctx, p, "document", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		var key, title string
		var emp uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT file_minio_key, title, employee_id FROM employee_documents WHERE id=$1 AND company_id=$2`, id, cid).Scan(&key, &title, &emp); err != nil {
			if err == pgx.ErrNoRows {
				return httpx.NotFound("document not found")
			}
			return err
		}
		if !admin {
			me, err := employeeOf(ctx, tx, p)
			if err != nil {
				return err
			}
			if me != emp {
				return httpx.NotFound("document not found")
			}
		}
		url, exp, err = s.Store.PresignGet(ctx, key, title)
		return err
	})
	return
}

func (s *Service) VerifyDocument(ctx context.Context, p middleware.Principal, id uuid.UUID, verified bool) (out DocumentView, err error) {
	err = s.tx(ctx, p, "document", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		tag, err := tx.Exec(ctx, `UPDATE employee_documents SET is_verified=$3, verified_by=CASE WHEN $3 THEN $4::uuid END, verified_at=CASE WHEN $3 THEN now() END WHERE id=$1 AND company_id=$2`, id, cid, verified, p.UserID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("document not found")
		}
		if err := auditLog(ctx, q, cid, "document.verify", "employee_document", id.String(), nil, map[string]bool{"verified": verified}, ""); err != nil {
			return err
		}
		out, err = scanDoc(tx.QueryRow(ctx, docSelect+` WHERE d.id=$1 AND d.company_id=$2`, id, cid))
		return err
	})
	return
}

// DeleteDocument lets an employee withdraw their own unverified upload.
func (s *Service) DeleteDocument(ctx context.Context, p middleware.Principal, id uuid.UUID) error {
	var key string
	err := s.tx(ctx, p, "document", func(ctx context.Context, tx pgx.Tx, q *db.Queries, cid uuid.UUID) error {
		me, err := employeeOf(ctx, tx, p)
		if err != nil {
			return err
		}
		var verified bool
		if err := tx.QueryRow(ctx, `SELECT file_minio_key, is_verified FROM employee_documents WHERE id=$1 AND company_id=$2 AND employee_id=$3`, id, cid, me).Scan(&key, &verified); err != nil {
			if err == pgx.ErrNoRows {
				return httpx.NotFound("document not found")
			}
			return err
		}
		if verified {
			return httpx.Conflict("a verified document cannot be removed")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM employee_documents WHERE id=$1 AND company_id=$2`, id, cid); err != nil {
			return err
		}
		return auditLog(ctx, q, cid, "document.delete", "employee_document", id.String(), nil, nil, "")
	})
	if err == nil && s.Store != nil {
		_ = s.Store.Remove(ctx, key)
	}
	return err
}

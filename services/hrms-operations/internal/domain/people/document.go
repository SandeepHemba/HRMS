package people

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
)

var docTypes = map[string]bool{"PAN": true, "GOV_ID": true, "DRIVING_LICENCE": true, "OFFER_LETTER": true, "APPOINTMENT_LETTER": true, "EXPERIENCE_LETTER": true, "OTHER": true}

// UploadDocument stores a file in the vault. An employee uploads for themselves
// (employee == nil); an administrator names the employee (offer and appointment letters).
func (s *Service) UploadDocument(ctx context.Context, a domain.Actor, employee *uuid.UUID, docType, title, filename string, r io.Reader, size int64) (out DocumentView, err error) {
	title = clean(title)
	if !docTypes[docType] {
		return out, domerr.Validation(map[string]string{"doc_type": "unknown document type"})
	}
	if title == "" || len(title) > 160 {
		return out, domerr.Validation(map[string]string{"title": "title is required (up to 160 characters)"})
	}
	body, ext, ct, err := checkFile(filename, size, r)
	if err != nil {
		return out, err
	}
	if s.Store == nil {
		return out, domerr.Conflict("file storage is not configured")
	}
	err = s.do(ctx, a, "document", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		emp := uuid.Nil
		if employee != nil {
			if a.Role != "COMPANY_ADMIN" {
				return domerr.Forbidden("you may only upload your own documents")
			}
			emp = *employee
			ok, err := tx.EmployeeInCompany(ctx, emp)
			if err != nil {
				return err
			}
			if !ok {
				return domerr.NotFound("employee not found")
			}
		} else {
			me, err := employeeOf(ctx, tx, a)
			if err != nil {
				return err
			}
			emp = me
		}
		id := uuid.New()
		key := fmt.Sprintf("documents/%s/%s/%s%s", cid, emp, id, ext)
		if err := s.Store.Put(ctx, key, body, size, ct); err != nil {
			return domerr.Unavailable("file storage is unavailable", err)
		}
		if err := tx.InsertDocument(ctx, NewDocument{ID: id, EmployeeID: emp, DocType: docType, Title: title, Key: key, ContentType: ct, Size: size, UploadedBy: a.UserID}); err != nil {
			_ = s.Store.Remove(ctx, key)
			return err
		}
		if err := audit(ctx, tx, cid, "document.upload", "employee_document", id.String(), nil, map[string]any{"employee_id": emp, "doc_type": docType}, ""); err != nil {
			return err
		}
		out, err = tx.Document(ctx, id)
		return err
	})
	return
}

// ListDocuments lists the caller's own vault, or (admin) a company-wide view filtered by
// employee or verification.
func (s *Service) ListDocuments(ctx context.Context, a domain.Actor, admin bool, employee *uuid.UUID, verified string, page, size int) (out []DocumentView, err error) {
	if verified != "" && verified != "true" && verified != "false" {
		return []DocumentView{}, domerr.Validation(map[string]string{"verified": "use true or false"})
	}
	err = s.do(ctx, a, "document", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		scope := employee
		if !admin {
			me, err := employeeOf(ctx, tx, a)
			if err != nil {
				return err
			}
			scope = &me
		}
		out, err = tx.ListDocuments(ctx, scope, verified, size, (page-1)*size)
		return err
	})
	return nonNil(out), err
}

// DocumentURL returns a short-lived download link; an employee sees only their own documents.
func (s *Service) DocumentURL(ctx context.Context, a domain.Actor, admin bool, id uuid.UUID) (url string, exp time.Time, err error) {
	if s.Store == nil {
		return "", exp, domerr.Conflict("file storage is not configured")
	}
	err = s.do(ctx, a, "document", func(ctx context.Context, tx Tx, _ uuid.UUID) error {
		key, title, emp, err := tx.DocumentRef(ctx, id)
		if err != nil {
			if noRows(err) {
				return domerr.NotFound("document not found")
			}
			return err
		}
		if !admin {
			me, err := employeeOf(ctx, tx, a)
			if err != nil {
				return err
			}
			if me != emp {
				return domerr.NotFound("document not found")
			}
		}
		url, exp, err = s.Store.PresignGet(ctx, key, title)
		return err
	})
	return
}

func (s *Service) VerifyDocument(ctx context.Context, a domain.Actor, id uuid.UUID, verified bool) (out DocumentView, err error) {
	err = s.do(ctx, a, "document", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		ok, err := tx.SetDocumentVerified(ctx, id, verified, a.UserID)
		if err != nil {
			return err
		}
		if !ok {
			return domerr.NotFound("document not found")
		}
		if err := audit(ctx, tx, cid, "document.verify", "employee_document", id.String(), nil, map[string]bool{"verified": verified}, ""); err != nil {
			return err
		}
		out, err = tx.Document(ctx, id)
		return err
	})
	return
}

// DeleteDocument lets an employee withdraw their own unverified upload.
func (s *Service) DeleteDocument(ctx context.Context, a domain.Actor, id uuid.UUID) error {
	var key string
	err := s.do(ctx, a, "document", func(ctx context.Context, tx Tx, cid uuid.UUID) error {
		me, err := employeeOf(ctx, tx, a)
		if err != nil {
			return err
		}
		k, verified, err := tx.OwnDocument(ctx, id, me)
		if err != nil {
			if noRows(err) {
				return domerr.NotFound("document not found")
			}
			return err
		}
		key = k
		if verified {
			return domerr.Conflict("a verified document cannot be removed")
		}
		if err := tx.DeleteDocument(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, cid, "document.delete", "employee_document", id.String(), nil, nil, "")
	})
	if err == nil && s.Store != nil {
		_ = s.Store.Remove(ctx, key)
	}
	return err
}

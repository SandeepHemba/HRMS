package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/services/hrms-identity/internal/domain/company"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/outbox"
	pg "github.com/SandeepHemba/HRMS/shared/platform/postgres"
)

// CompanyUnitOfWork implements company.UnitOfWork.
type CompanyUnitOfWork struct{ Store *Store }

var _ company.UnitOfWork = (*CompanyUnitOfWork)(nil)

// Do runs fn in a transaction in the given scope.
func (u *CompanyUnitOfWork) Do(ctx context.Context, scope domain.Scope, fn func(ctx context.Context, tx company.Tx) error) error {
	return u.Store.run(ctx, scope, "", func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
		return fn(ctx, &companyTx{tx: tx, q: q})
	})
}

type companyTx struct {
	tx pgx.Tx
	q  *db.Queries
}

func (t *companyTx) Audit(ctx context.Context, e domain.AuditEntry) error {
	return auditWith(ctx, t.q, e)
}

func (t *companyTx) Enqueue(ctx context.Context, companyID *uuid.UUID, subject string, payload any) error {
	return outbox.Enqueue(ctx, t.q, companyID, subject, payload)
}

func companyOf(c db.Company) company.Company {
	return company.Company{ID: c.ID, Code: c.Code, LegalName: c.LegalName, TradeName: c.TradeName, GSTIN: c.Gstin, PAN: c.Pan,
		StateCode: string(c.GstStateCode), Address: c.RegisteredAddress, City: c.City, Pincode: c.Pincode, ContactEmail: c.ContactEmail,
		ContactMobile: c.ContactMobile, Status: string(c.Status), CertKey: c.GstCertificateKey, CertName: c.GstCertificateName,
		SubmittedAt: c.SubmittedAt, ApprovedAt: c.ApprovedAt, RejectionReason: c.RejectionReason, CreatedAt: c.CreatedAt}
}

func (t *companyTx) ExpireDraftsByGSTIN(ctx context.Context, gstin string) ([]company.ExpiredDraft, error) {
	rows, err := t.q.ExpireDraftsByGSTIN(ctx, gstin)
	if err != nil {
		return nil, err
	}
	out := make([]company.ExpiredDraft, len(rows))
	for i, r := range rows {
		out[i] = company.ExpiredDraft{ID: r.ID, OldKey: r.OldKey}
	}
	return out, nil
}

func (t *companyTx) CreateDraft(ctx context.Context, d company.NewDraft, newCode func() (string, error)) (string, error) {
	for attempt := 0; ; attempt++ {
		code, err := newCode()
		if err != nil {
			return "", err
		}
		// Savepoint: a code collision must not abort the surrounding transaction.
		sp, err := t.tx.Begin(ctx)
		if err != nil {
			return "", err
		}
		_, err = t.q.WithTx(sp).CreateDraftCompany(ctx, db.CreateDraftCompanyParams{
			ID: d.ID, Code: code, LegalName: d.LegalName, TradeName: d.TradeName,
			Gstin: d.GSTIN, Pan: d.PAN, GstStateCode: d.StateCode,
			RegisteredAddress: d.Address, City: d.City, Pincode: d.Pincode,
			ContactEmail: d.ContactEmail, ContactMobile: d.ContactMobile,
			GstCertificateKey: &d.CertKey, GstCertificateName: ptr(d.CertName),
			GstCertificateMime: &d.CertMime, GstCertificateSize: ptr(d.CertSize),
			OnboardingTokenHash: d.TokenHash, OnboardingExpiresAt: &d.ExpiresAt,
		})
		if err == nil {
			if err = sp.Commit(ctx); err != nil {
				return "", err
			}
			return code, nil
		}
		_ = sp.Rollback(ctx)
		if c, uq := pg.UniqueViolation(err); uq {
			if c == "companies_code_uq" && attempt < 5 {
				continue
			}
			if c == "companies_gstin_uq" {
				return "", company.ErrGSTINTaken
			}
		}
		return "", err
	}
}

func (t *companyTx) DraftByToken(ctx context.Context, hash []byte) (*company.Draft, error) {
	c, err := t.q.GetDraftCompanyByTokenForUpdate(ctx, hash)
	if err == pgx.ErrNoRows {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return &company.Draft{ID: c.ID, Code: c.Code, Status: string(c.Status)}, nil
}

func (t *companyTx) CreateAdmin(ctx context.Context, a company.NewAdmin) (company.Admin, error) {
	cid := a.CompanyID
	u, err := t.q.CreateUser(ctx, db.CreateUserParams{CompanyID: &cid, Role: db.UserRoleCOMPANYADMIN, Status: db.UserStatusACTIVE,
		FullName: a.FullName, Email: &a.Email, Mobile: &a.Mobile, PasswordHash: a.Hash})
	if err != nil {
		if _, uq := pg.UniqueViolation(err); uq {
			return company.Admin{}, company.ErrContactInUse
		}
		return company.Admin{}, err
	}
	return company.Admin{ID: u.ID, Role: string(u.Role), FullName: u.FullName, Email: u.Email}, nil
}

func (t *companyTx) SubmitCompany(ctx context.Context, id uuid.UUID) (company.Company, error) {
	c, err := t.q.SubmitCompany(ctx, id)
	return companyOf(c), err
}

func (t *companyTx) Company(ctx context.Context, id uuid.UUID) (company.Company, error) {
	c, err := t.q.GetCompanyByID(ctx, id)
	return companyOf(c), err
}

func (t *companyTx) List(ctx context.Context, status *string, limit, offset int32) ([]company.Company, error) {
	var st *db.CompanyStatus
	if status != nil {
		v := db.CompanyStatus(*status)
		st = &v
	}
	rows, err := t.q.ListCompanies(ctx, db.ListCompaniesParams{Status: st, PageLimit: limit, PageOffset: offset})
	if err != nil {
		return nil, err
	}
	out := make([]company.Company, len(rows))
	for i, r := range rows {
		out[i] = companyOf(r)
	}
	return out, nil
}

func (t *companyTx) Decide(ctx context.Context, id uuid.UUID, status string, by uuid.UUID, reason *string) (*company.Company, error) {
	c, err := t.q.DecideCompany(ctx, db.DecideCompanyParams{ID: id, Status: db.CompanyStatus(status), DecidedBy: &by, RejectionReason: reason})
	if err == pgx.ErrNoRows {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	v := companyOf(c)
	return &v, nil
}

func (t *companyTx) CompanyAdmin(ctx context.Context, companyID uuid.UUID) (company.Admin, error) {
	u, err := t.q.GetCompanyAdmin(ctx, &companyID)
	return company.Admin{ID: u.ID, Role: string(u.Role), FullName: u.FullName, Email: u.Email}, err
}

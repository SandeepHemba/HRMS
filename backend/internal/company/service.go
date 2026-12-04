// Package company implements two-step self-service onboarding (company + GST,
// then primary admin) and the platform-admin approval workflow.
package company

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"mime/multipart"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SandeepHemba/HRMS/backend/internal/audit"
	"github.com/SandeepHemba/HRMS/backend/internal/auth"
	"github.com/SandeepHemba/HRMS/backend/internal/config"
	"github.com/SandeepHemba/HRMS/backend/internal/db"
	"github.com/SandeepHemba/HRMS/backend/internal/events"
	"github.com/SandeepHemba/HRMS/backend/internal/httpx"
	"github.com/SandeepHemba/HRMS/backend/internal/middleware"
	"github.com/SandeepHemba/HRMS/backend/internal/outbox"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/crypto"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/minio"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/postgres"
)

// ObjectStore is the subset of object storage the company module needs.
type ObjectStore interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
	Remove(ctx context.Context, key string) error
	PresignGet(ctx context.Context, key, filename string) (string, time.Time, error)
}

var _ ObjectStore = (*minio.Client)(nil)

type Service struct {
	DB    *postgres.DB
	Store ObjectStore
	Auth  *auth.Service
	Cfg   config.Onboarding
	Log   *slog.Logger
}

var (
	pincodeRe = regexp.MustCompile(`^[1-9][0-9]{5}$`)
	certExt   = map[string]string{"application/pdf": "pdf", "image/jpeg": "jpg", "image/png": "png"}
)

// ---------------------------------------------------------------------------
// Step 1 - company & GST details
// ---------------------------------------------------------------------------

type Step1Input struct {
	LegalName     string
	TradeName     string
	GSTIN         string
	Address       string
	City          string
	Pincode       string
	ContactEmail  string
	ContactMobile string
	Certificate   *multipart.FileHeader
}

type GSTInfo struct {
	GSTIN     string `json:"gstin"`
	PAN       string `json:"pan"`
	StateCode string `json:"state_code"`
	StateName string `json:"state_name"`
}

type Step1Result struct {
	OnboardingToken string    `json:"onboarding_token"`
	ExpiresAt       time.Time `json:"expires_at"`
	CompanyCode     string    `json:"company_code"`
	GST             GSTInfo   `json:"gst"`
}

func (s *Service) StartOnboarding(ctx context.Context, in Step1Input) (*Step1Result, error) {
	fields := map[string]string{}
	in.LegalName, in.TradeName = clean(in.LegalName), clean(in.TradeName)
	if l := len([]rune(in.LegalName)); l < 2 || l > 200 {
		fields["legal_name"] = "must be 2-200 characters"
	}
	if l := len([]rune(in.TradeName)); l < 2 || l > 200 {
		fields["trade_name"] = "must be 2-200 characters"
	}
	gst, gerr := crypto.ParseGSTIN(in.GSTIN)
	if gerr != nil {
		fields["gstin"] = gerr.Error()
	}
	in.Address = clean(in.Address)
	if l := len([]rune(in.Address)); l < 5 || l > 500 {
		fields["registered_address"] = "must be 5-500 characters"
	}
	in.City, in.Pincode = clean(in.City), strings.TrimSpace(in.Pincode)
	if len([]rune(in.City)) > 100 {
		fields["city"] = "too long"
	}
	if in.Pincode != "" && !pincodeRe.MatchString(in.Pincode) {
		fields["pincode"] = "must be a 6-digit PIN code"
	}
	email, ok := auth.NormalizeEmail(in.ContactEmail)
	if !ok {
		fields["contact_email"] = "invalid e-mail address"
	}
	mobile, ok := auth.NormalizeMobile(in.ContactMobile)
	if !ok {
		fields["contact_mobile"] = "invalid Indian mobile number"
	}
	if in.Certificate == nil {
		fields["gst_certificate"] = "required"
	} else if in.Certificate.Size <= 0 || in.Certificate.Size > s.Cfg.MaxCertBytes {
		fields["gst_certificate"] = fmt.Sprintf("size must be 1 byte to %d MiB", s.Cfg.MaxCertBytes>>20)
	}
	if len(fields) > 0 {
		return nil, httpx.Validation(fields)
	}

	data, mime, err := readCertificate(in.Certificate, s.Cfg)
	if err != nil {
		return nil, err
	}

	companyID := uuid.New()
	key := fmt.Sprintf("companies/%s/gst-certificate/%s.%s", companyID, uuid.NewString(), certExt[mime])
	if err := s.Store.Put(ctx, key, bytes.NewReader(data), int64(len(data)), mime); err != nil {
		return nil, httpx.Unavailable("document storage unavailable", err)
	}

	tok, err := crypto.RandomToken(32)
	if err != nil {
		_ = s.Store.Remove(ctx, key)
		return nil, httpx.Internal(err)
	}
	expires := time.Now().Add(s.Cfg.TokenTTL)

	var (
		code    string
		staleCR []string
	)
	err = s.DB.WithSystemTx(ctx, func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
		stale, err := q.ExpireDraftsByGSTIN(ctx, gst.Number)
		if err != nil {
			return err
		}
		for _, d := range stale {
			if d.OldKey != "" {
				staleCR = append(staleCR, d.OldKey)
			}
			id := d.ID
			if err := audit.Record(ctx, q, audit.Entry{CompanyID: &id, Action: "COMPANY_ONBOARDING_EXPIRED", EntityType: "company", EntityID: id.String(),
				Previous: map[string]any{"status": "DRAFT"}, New: map[string]any{"status": "REJECTED"}}); err != nil {
				return err
			}
		}
		for attempt := 0; ; attempt++ {
			code, err = newCompanyCode(in.TradeName)
			if err != nil {
				return err
			}
			// Savepoint: a code collision must not abort the surrounding transaction.
			sp, err := tx.Begin(ctx)
			if err != nil {
				return err
			}
			_, err = q.WithTx(sp).CreateDraftCompany(ctx, db.CreateDraftCompanyParams{
				ID: companyID, Code: code, LegalName: in.LegalName, TradeName: in.TradeName,
				Gstin: gst.Number, Pan: gst.PAN, GstStateCode: gst.StateCode,
				RegisteredAddress: in.Address, City: in.City, Pincode: in.Pincode,
				ContactEmail: email, ContactMobile: mobile,
				GstCertificateKey: &key, GstCertificateName: ptr(safeName(in.Certificate.Filename)),
				GstCertificateMime: &mime, GstCertificateSize: ptr(int64(len(data))),
				OnboardingTokenHash: crypto.HashToken(tok), OnboardingExpiresAt: &expires,
			})
			if err == nil {
				if err = sp.Commit(ctx); err != nil {
					return err
				}
				break
			}
			_ = sp.Rollback(ctx)
			if c, uq := postgres.UniqueViolation(err); uq && c == "companies_code_uq" && attempt < 5 {
				continue
			}
			return err
		}
		return audit.Record(ctx, q, audit.Entry{CompanyID: &companyID, Action: "COMPANY_ONBOARDING_STARTED", EntityType: "company",
			EntityID: companyID.String(), New: map[string]any{"code": code, "legal_name": in.LegalName, "gstin": gst.Number, "state_code": gst.StateCode}})
	})
	if err != nil {
		_ = s.Store.Remove(context.WithoutCancel(ctx), key)
		if c, uq := postgres.UniqueViolation(err); uq && c == "companies_gstin_uq" {
			return nil, httpx.Conflict("a company with this GSTIN is already registered or onboarding is in progress")
		}
		return nil, httpx.Internal(err)
	}
	for _, k := range staleCR {
		_ = s.Store.Remove(context.WithoutCancel(ctx), k)
	}
	return &Step1Result{
		OnboardingToken: tok, ExpiresAt: expires, CompanyCode: code,
		GST: GSTInfo{GSTIN: gst.Number, PAN: gst.PAN, StateCode: gst.StateCode, StateName: gst.StateName},
	}, nil
}

func readCertificate(fh *multipart.FileHeader, cfg config.Onboarding) ([]byte, string, error) {
	f, err := fh.Open()
	if err != nil {
		return nil, "", httpx.BadRequest("cannot read uploaded file")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, cfg.MaxCertBytes+1))
	if err != nil {
		return nil, "", httpx.BadRequest("cannot read uploaded file")
	}
	if int64(len(data)) > cfg.MaxCertBytes {
		return nil, "", httpx.Validation(map[string]string{"gst_certificate": "file too large"})
	}
	mime := http.DetectContentType(data) // content sniffing, not the client-declared type
	for _, a := range cfg.AllowedCertMIME {
		if mime == a {
			return data, mime, nil
		}
	}
	return nil, "", httpx.Validation(map[string]string{"gst_certificate": "must be a PDF, JPEG or PNG file"})
}

// ---------------------------------------------------------------------------
// Step 2 - primary company admin
// ---------------------------------------------------------------------------

type Step2Input struct {
	Token    string
	FullName string
	Email    string
	Mobile   string
	Password string
}

type Step2Result struct {
	CompanyID   uuid.UUID `json:"company_id"`
	CompanyCode string    `json:"company_code"`
	Status      string    `json:"status"`
	Message     string    `json:"message"`
}

func (s *Service) CompleteOnboarding(ctx context.Context, in Step2Input) (*Step2Result, error) {
	fields := map[string]string{}
	in.FullName = clean(in.FullName)
	if l := len([]rune(in.FullName)); l < 2 || l > 150 {
		fields["full_name"] = "must be 2-150 characters"
	}
	email, ok := auth.NormalizeEmail(in.Email)
	if !ok {
		fields["email"] = "invalid e-mail address"
	}
	mobile, ok := auth.NormalizeMobile(in.Mobile)
	if !ok {
		fields["mobile"] = "invalid Indian mobile number"
	}
	if msg := auth.ValidatePassword(in.Password); msg != "" {
		fields["password"] = msg
	}
	if len(fields) > 0 {
		return nil, httpx.Validation(fields)
	}
	hash, err := s.Auth.HashPassword(in.Password)
	if err != nil {
		return nil, httpx.Internal(err)
	}

	var res Step2Result
	err = s.DB.WithSystemTx(ctx, func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		co, err := q.GetDraftCompanyByTokenForUpdate(ctx, crypto.HashToken(in.Token))
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.New(http.StatusUnauthorized, httpx.CodeUnauthorized, "onboarding session is invalid or has expired; start again")
			}
			return err
		}
		admin, err := q.CreateUser(ctx, db.CreateUserParams{
			CompanyID: &co.ID, Role: db.UserRoleCOMPANYADMIN, Status: db.UserStatusACTIVE,
			FullName: in.FullName, Email: &email, Mobile: &mobile, PasswordHash: hash,
		})
		if err != nil {
			if _, uq := postgres.UniqueViolation(err); uq {
				return httpx.Conflict("this e-mail or mobile number is already in use")
			}
			return err
		}
		sub, err := q.SubmitCompany(ctx, co.ID)
		if err != nil {
			return err
		}
		m := audit.MetaFrom(ctx)
		m.ActorUserID, m.ActorRole = &admin.ID, string(admin.Role)
		actx := audit.WithMeta(ctx, m)
		if err := audit.Record(actx, q, audit.Entry{CompanyID: &co.ID, Action: "USER_CREATED", EntityType: "user", EntityID: admin.ID.String(),
			New: map[string]any{"role": admin.Role, "email": email}}); err != nil {
			return err
		}
		if err := audit.Record(actx, q, audit.Entry{CompanyID: &co.ID, Action: "COMPANY_SUBMITTED", EntityType: "company", EntityID: co.ID.String(),
			Previous: map[string]any{"status": co.Status}, New: map[string]any{"status": sub.Status}}); err != nil {
			return err
		}
		if err := outbox.Enqueue(ctx, q, &co.ID, events.SubjectCompanySubmitted, eventOf(sub, admin, "")); err != nil {
			return err
		}
		res = Step2Result{CompanyID: co.ID, CompanyCode: co.Code, Status: string(sub.Status),
			Message: "Registration submitted. You will be notified by e-mail once the platform team approves your company."}
		return nil
	})
	if err != nil {
		var he *httpx.Error
		if errors.As(err, &he) {
			return nil, err
		}
		return nil, httpx.Internal(err)
	}
	return &res, nil
}

func eventOf(c db.Company, admin db.User, reason string) events.CompanyEvent {
	email := ""
	if admin.Email != nil {
		email = *admin.Email
	}
	return events.CompanyEvent{CompanyID: c.ID, CompanyCode: c.Code, LegalName: c.LegalName, GSTIN: c.Gstin,
		AdminName: admin.FullName, AdminEmail: email, ContactEmail: c.ContactEmail, Reason: reason}
}

// ---------------------------------------------------------------------------
// Platform review
// ---------------------------------------------------------------------------

type CompanyView struct {
	ID              uuid.UUID  `json:"id"`
	Code            string     `json:"code"`
	LegalName       string     `json:"legal_name"`
	TradeName       string     `json:"trade_name"`
	GSTIN           string     `json:"gstin"`
	PANMasked       string     `json:"pan_masked"`
	StateCode       string     `json:"state_code"`
	StateName       string     `json:"state_name"`
	Address         string     `json:"registered_address"`
	City            string     `json:"city"`
	Pincode         string     `json:"pincode"`
	ContactEmail    string     `json:"contact_email"`
	ContactMobile   string     `json:"contact_mobile"`
	Status          string     `json:"status"`
	HasCertificate  bool       `json:"has_gst_certificate"`
	SubmittedAt     *time.Time `json:"submitted_at,omitempty"`
	ApprovedAt      *time.Time `json:"decided_at,omitempty"`
	RejectionReason *string    `json:"rejection_reason,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
}

func toView(c db.Company) CompanyView {
	name, _ := crypto.StateName(string(c.GstStateCode))
	return CompanyView{
		ID: c.ID, Code: c.Code, LegalName: c.LegalName, TradeName: c.TradeName, GSTIN: c.Gstin,
		PANMasked: crypto.MaskPAN(c.Pan), StateCode: string(c.GstStateCode), StateName: name,
		Address: c.RegisteredAddress, City: c.City, Pincode: c.Pincode,
		ContactEmail: c.ContactEmail, ContactMobile: c.ContactMobile, Status: string(c.Status),
		HasCertificate: c.GstCertificateKey != nil, SubmittedAt: c.SubmittedAt, ApprovedAt: c.ApprovedAt,
		RejectionReason: c.RejectionReason, CreatedAt: c.CreatedAt,
	}
}

func (s *Service) List(ctx context.Context, p middleware.Principal, status string, limit, offset int32) ([]CompanyView, error) {
	var st *db.CompanyStatus
	if status != "" {
		v := db.CompanyStatus(strings.ToUpper(status))
		if !v.Valid() || v == db.CompanyStatusDRAFT {
			return nil, httpx.Validation(map[string]string{"status": "must be PENDING_APPROVAL, ACTIVE, REJECTED or SUSPENDED"})
		}
		st = &v
	}
	var rows []db.Company
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		var e error
		rows, e = q.ListCompanies(ctx, db.ListCompaniesParams{Status: st, PageLimit: limit, PageOffset: offset})
		return e
	})
	if err != nil {
		return nil, httpx.Internal(err)
	}
	out := make([]CompanyView, len(rows))
	for i, r := range rows {
		out[i] = toView(r)
	}
	return out, nil
}

func (s *Service) Get(ctx context.Context, p middleware.Principal, id uuid.UUID) (*CompanyView, error) {
	var c db.Company
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		var e error
		c, e = q.GetCompanyByID(ctx, id)
		return e
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.NotFound("company not found")
	} else if err != nil {
		return nil, httpx.Internal(err)
	}
	v := toView(c)
	return &v, nil
}

// Decide approves or rejects a pending company.
func (s *Service) Decide(ctx context.Context, p middleware.Principal, id uuid.UUID, approve bool, reason string) (*CompanyView, error) {
	reason = clean(reason)
	if !approve && (len([]rune(reason)) < 5 || len([]rune(reason)) > 500) {
		return nil, httpx.Validation(map[string]string{"reason": "a rejection reason of 5-500 characters is required"})
	}
	target, action, subject := db.CompanyStatusACTIVE, "COMPANY_APPROVED", events.SubjectCompanyApproved
	if !approve {
		target, action, subject = db.CompanyStatusREJECTED, "COMPANY_REJECTED", events.SubjectCompanyRejected
	}
	var out db.Company
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		before, err := q.GetCompanyByID(ctx, id)
		if err != nil {
			return err
		}
		var rr *string
		if !approve {
			rr = &reason
		}
		out, err = q.DecideCompany(ctx, db.DecideCompanyParams{ID: id, Status: target, DecidedBy: &p.UserID, RejectionReason: rr})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.Conflict("company is not awaiting approval (current status: " + string(before.Status) + ")")
			}
			return err
		}
		if approve {
			if err := q.SeedDefaultLeaveTypes(ctx, id); err != nil {
				return err
			}
		}
		admin, err := q.GetCompanyAdmin(ctx, &id)
		if err != nil {
			return err
		}
		if err := audit.Record(ctx, q, audit.Entry{CompanyID: &id, Action: action, EntityType: "company", EntityID: id.String(),
			Previous: map[string]any{"status": before.Status}, New: map[string]any{"status": out.Status}, Reason: reason}); err != nil {
			return err
		}
		return outbox.Enqueue(ctx, q, &id, subject, eventOf(out, admin, reason))
	})
	if err != nil {
		var he *httpx.Error
		if errors.As(err, &he) {
			return nil, err
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, httpx.NotFound("company not found")
		}
		return nil, httpx.Internal(err)
	}
	v := toView(out)
	return &v, nil
}

type CertificateLink struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
	FileName  string    `json:"file_name"`
}

// CertificateURL returns a short-lived presigned download link and audits the access.
func (s *Service) CertificateURL(ctx context.Context, p middleware.Principal, id uuid.UUID) (*CertificateLink, error) {
	var c db.Company
	err := s.DB.WithTenantTx(ctx, p.Tenant(), func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		var e error
		c, e = q.GetCompanyByID(ctx, id)
		if e != nil {
			return e
		}
		return audit.Record(ctx, q, audit.Entry{CompanyID: &id, Action: "GST_CERTIFICATE_ACCESSED", EntityType: "company", EntityID: id.String()})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.NotFound("company not found")
	} else if err != nil {
		return nil, httpx.Internal(err)
	}
	if c.GstCertificateKey == nil {
		return nil, httpx.NotFound("no GST certificate on file")
	}
	name := "gst-certificate"
	if c.GstCertificateName != nil {
		name = *c.GstCertificateName
	}
	u, exp, err := s.Store.PresignGet(ctx, *c.GstCertificateKey, name)
	if err != nil {
		return nil, httpx.Unavailable("document storage unavailable", err)
	}
	return &CertificateLink{URL: u, ExpiresAt: exp, FileName: name}, nil
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

func safeName(n string) string {
	n = clean(n)
	n = strings.NewReplacer("/", "_", "\\", "_", "\"", "_").Replace(n)
	if len(n) > 120 {
		n = n[len(n)-120:]
	}
	if n == "" {
		return "gst-certificate"
	}
	return n
}

// newCompanyCode builds a short public handle: up to 6 letters of the trade name
// plus 3 random digits, e.g. ACMETR482. Uniqueness is enforced by the database.
func newCompanyCode(trade string) (string, error) {
	var b strings.Builder
	for _, r := range strings.ToUpper(trade) {
		if r >= 'A' && r <= 'Z' {
			b.WriteRune(r)
			if b.Len() == 6 {
				break
			}
		}
	}
	for b.Len() < 4 {
		b.WriteByte('H')
	}
	n, err := rand.Int(rand.Reader, big.NewInt(1000))
	if err != nil {
		return "", fmt.Errorf("company code: %w", err)
	}
	return fmt.Sprintf("%s%03d", b.String(), n.Int64()), nil
}

func ptr[T any](v T) *T { return &v }

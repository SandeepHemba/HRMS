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
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/config"
	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/domerr"
	"github.com/SandeepHemba/HRMS/shared/events"
	"github.com/SandeepHemba/HRMS/shared/identity"
	"github.com/SandeepHemba/HRMS/shared/platform/crypto"
)

// Service implements onboarding and platform review.
type Service struct {
	UoW   UnitOfWork
	Store ObjectStore
	Cfg   config.Onboarding
	Log   *slog.Logger
	// HashPassword defaults to the platform Argon2id cost; tests replace it.
	HashPassword func(string) (string, error)
}

var (
	pincodeRe = regexp.MustCompile(`^[1-9][0-9]{5}$`)
	certExt   = map[string]string{"application/pdf": "pdf", "image/jpeg": "jpg", "image/png": "png"}
)

func (s *Service) hash(p string) (string, error) {
	if s.HashPassword != nil {
		return s.HashPassword(p)
	}
	return crypto.HashPassword(p, crypto.DefaultPasswordParams)
}

// ---------------------------------------------------------------------------
// Step 1 - company & GST details
// ---------------------------------------------------------------------------

// StartOnboarding validates the company, stores the GST certificate and opens a draft.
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
	email, ok := identity.NormalizeEmail(in.ContactEmail)
	if !ok {
		fields["contact_email"] = "invalid e-mail address"
	}
	mobile, ok := identity.NormalizeMobile(in.ContactMobile)
	if !ok {
		fields["contact_mobile"] = "invalid Indian mobile number"
	}
	if in.Certificate == nil {
		fields["gst_certificate"] = "required"
	} else if in.Certificate.Size <= 0 || in.Certificate.Size > s.Cfg.MaxCertBytes {
		fields["gst_certificate"] = fmt.Sprintf("size must be 1 byte to %d MiB", s.Cfg.MaxCertBytes>>20)
	}
	if len(fields) > 0 {
		return nil, domerr.Validation(fields)
	}

	data, mime, err := readCertificate(in.Certificate, s.Cfg)
	if err != nil {
		return nil, err
	}

	companyID := uuid.New()
	key := fmt.Sprintf("companies/%s/gst-certificate/%s.%s", companyID, uuid.NewString(), certExt[mime])
	if err := s.Store.Put(ctx, key, bytes.NewReader(data), int64(len(data)), mime); err != nil {
		return nil, domerr.Unavailable("document storage unavailable", err)
	}

	tok, err := crypto.RandomToken(32)
	if err != nil {
		_ = s.Store.Remove(ctx, key)
		return nil, domerr.Internal(err)
	}
	expires := time.Now().Add(s.Cfg.TokenTTL)

	var (
		code    string
		staleCR []string
	)
	err = s.UoW.Do(ctx, domain.SystemScope(), func(ctx context.Context, tx Tx) error {
		stale, err := tx.ExpireDraftsByGSTIN(ctx, gst.Number)
		if err != nil {
			return err
		}
		for _, d := range stale {
			if d.OldKey != "" {
				staleCR = append(staleCR, d.OldKey)
			}
			id := d.ID
			if err := tx.Audit(ctx, domain.AuditEntry{CompanyID: &id, Action: "COMPANY_ONBOARDING_EXPIRED", EntityType: "company", EntityID: id.String(),
				Previous: map[string]any{"status": "DRAFT"}, New: map[string]any{"status": "REJECTED"}}); err != nil {
				return err
			}
		}
		code, err = tx.CreateDraft(ctx, NewDraft{ID: companyID, LegalName: in.LegalName, TradeName: in.TradeName,
			GSTIN: gst.Number, PAN: gst.PAN, StateCode: gst.StateCode, Address: in.Address, City: in.City, Pincode: in.Pincode,
			ContactEmail: email, ContactMobile: mobile, CertKey: key, CertName: safeName(in.Certificate.Filename), CertMime: mime,
			CertSize: int64(len(data)), TokenHash: crypto.HashToken(tok), ExpiresAt: expires},
			func() (string, error) { return newCompanyCode(in.TradeName) })
		if err != nil {
			return err
		}
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &companyID, Action: "COMPANY_ONBOARDING_STARTED", EntityType: "company",
			EntityID: companyID.String(), New: map[string]any{"code": code, "legal_name": in.LegalName, "gstin": gst.Number, "state_code": gst.StateCode}})
	})
	if err != nil {
		_ = s.Store.Remove(context.WithoutCancel(ctx), key)
		if errors.Is(err, ErrGSTINTaken) {
			return nil, err
		}
		return nil, domerr.Internal(err)
	}
	for _, k := range staleCR {
		_ = s.Store.Remove(context.WithoutCancel(ctx), k)
	}
	return &Step1Result{
		OnboardingToken: tok, ExpiresAt: expires, CompanyCode: code,
		GST: GSTInfo{GSTIN: gst.Number, PAN: gst.PAN, StateCode: gst.StateCode, StateName: gst.StateName},
	}, nil
}

// readCertificate reads the upload and checks its real content type (magic bytes), not the declared one.
func readCertificate(c *Certificate, cfg config.Onboarding) ([]byte, string, error) {
	f, err := c.Open()
	if err != nil {
		return nil, "", domerr.BadRequest("cannot read uploaded file")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, cfg.MaxCertBytes+1))
	if err != nil {
		return nil, "", domerr.BadRequest("cannot read uploaded file")
	}
	if int64(len(data)) > cfg.MaxCertBytes {
		return nil, "", domerr.Validation(map[string]string{"gst_certificate": "file too large"})
	}
	mime := http.DetectContentType(data) // content sniffing, not the client-declared type
	for _, a := range cfg.AllowedCertMIME {
		if mime == a {
			return data, mime, nil
		}
	}
	return nil, "", domerr.Validation(map[string]string{"gst_certificate": "must be a PDF, JPEG or PNG file"})
}

// ---------------------------------------------------------------------------
// Step 2 - primary company admin
// ---------------------------------------------------------------------------

// CompleteOnboarding creates the primary administrator and submits the company for approval.
func (s *Service) CompleteOnboarding(ctx context.Context, in Step2Input) (*Step2Result, error) {
	fields := map[string]string{}
	in.FullName = clean(in.FullName)
	if l := len([]rune(in.FullName)); l < 2 || l > 150 {
		fields["full_name"] = "must be 2-150 characters"
	}
	email, ok := identity.NormalizeEmail(in.Email)
	if !ok {
		fields["email"] = "invalid e-mail address"
	}
	mobile, ok := identity.NormalizeMobile(in.Mobile)
	if !ok {
		fields["mobile"] = "invalid Indian mobile number"
	}
	if msg := identity.ValidatePassword(in.Password); msg != "" {
		fields["password"] = msg
	}
	if len(fields) > 0 {
		return nil, domerr.Validation(fields)
	}
	hash, err := s.hash(in.Password)
	if err != nil {
		return nil, domerr.Internal(err)
	}

	var res Step2Result
	err = s.UoW.Do(ctx, domain.SystemScope(), func(ctx context.Context, tx Tx) error {
		co, err := tx.DraftByToken(ctx, crypto.HashToken(in.Token))
		if err != nil {
			return err
		}
		if co == nil {
			return errOnboardingExpired()
		}
		admin, err := tx.CreateAdmin(ctx, NewAdmin{CompanyID: co.ID, FullName: in.FullName, Email: email, Mobile: mobile, Hash: hash})
		if err != nil {
			return err
		}
		sub, err := tx.SubmitCompany(ctx, co.ID)
		if err != nil {
			return err
		}
		meta := &domain.AuditMeta{ActorUserID: &admin.ID, ActorRole: admin.Role}
		if err := tx.Audit(ctx, domain.AuditEntry{CompanyID: &co.ID, Action: "USER_CREATED", EntityType: "user", EntityID: admin.ID.String(),
			New: map[string]any{"role": admin.Role, "email": email}, Meta: meta}); err != nil {
			return err
		}
		if err := tx.Audit(ctx, domain.AuditEntry{CompanyID: &co.ID, Action: "COMPANY_SUBMITTED", EntityType: "company", EntityID: co.ID.String(),
			Previous: map[string]any{"status": co.Status}, New: map[string]any{"status": sub.Status}, Meta: meta}); err != nil {
			return err
		}
		if err := tx.Enqueue(ctx, &co.ID, events.SubjectCompanySubmitted, eventOf(sub, admin, "")); err != nil {
			return err
		}
		res = Step2Result{CompanyID: co.ID, CompanyCode: co.Code, Status: sub.Status,
			Message: "Registration submitted. You will be notified by e-mail once the platform team approves your company."}
		return nil
	})
	if err != nil {
		return nil, internalUnlessTyped(err)
	}
	return &res, nil
}

func internalUnlessTyped(err error) error {
	if _, ok := domerr.As(err); ok {
		return err
	}
	return domerr.Internal(err)
}

func eventOf(c Company, admin Admin, reason string) events.CompanyEvent {
	email := ""
	if admin.Email != nil {
		email = *admin.Email
	}
	return events.CompanyEvent{CompanyID: c.ID, CompanyCode: c.Code, LegalName: c.LegalName, GSTIN: c.GSTIN,
		AdminName: admin.FullName, AdminEmail: email, ContactEmail: c.ContactEmail, Reason: reason}
}

// ---------------------------------------------------------------------------
// Platform review
// ---------------------------------------------------------------------------

func toView(c Company) CompanyView {
	name, _ := crypto.StateName(c.StateCode)
	return CompanyView{
		ID: c.ID, Code: c.Code, LegalName: c.LegalName, TradeName: c.TradeName, GSTIN: c.GSTIN,
		PANMasked: crypto.MaskPAN(c.PAN), StateCode: c.StateCode, StateName: name,
		Address: c.Address, City: c.City, Pincode: c.Pincode,
		ContactEmail: c.ContactEmail, ContactMobile: c.ContactMobile, Status: c.Status,
		HasCertificate: c.CertKey != nil, SubmittedAt: c.SubmittedAt, ApprovedAt: c.ApprovedAt,
		RejectionReason: c.RejectionReason, CreatedAt: c.CreatedAt,
	}
}

var listable = map[string]bool{"PENDING_APPROVAL": true, "ACTIVE": true, "REJECTED": true, "SUSPENDED": true}

// List pages companies for the platform reviewer.
func (s *Service) List(ctx context.Context, a domain.Actor, status string, limit, offset int32) ([]CompanyView, error) {
	var st *string
	if status != "" {
		v := strings.ToUpper(status)
		if !listable[v] {
			return nil, domerr.Validation(map[string]string{"status": "must be PENDING_APPROVAL, ACTIVE, REJECTED or SUSPENDED"})
		}
		st = &v
	}
	var rows []Company
	err := s.UoW.Do(ctx, domain.ForActor(a), func(ctx context.Context, tx Tx) error {
		var e error
		rows, e = tx.List(ctx, st, limit, offset)
		return e
	})
	if err != nil {
		return nil, domerr.Internal(err)
	}
	out := make([]CompanyView, len(rows))
	for i, r := range rows {
		out[i] = toView(r)
	}
	return out, nil
}

// Get returns one company.
func (s *Service) Get(ctx context.Context, a domain.Actor, id uuid.UUID) (*CompanyView, error) {
	var c Company
	err := s.UoW.Do(ctx, domain.ForActor(a), func(ctx context.Context, tx Tx) error {
		var e error
		c, e = tx.Company(ctx, id)
		return e
	})
	if errors.Is(err, domain.ErrNoRows) {
		return nil, domerr.NotFound("company not found")
	} else if err != nil {
		return nil, domerr.Internal(err)
	}
	v := toView(c)
	return &v, nil
}

// Decide approves or rejects a pending company.
func (s *Service) Decide(ctx context.Context, a domain.Actor, id uuid.UUID, approve bool, reason string) (*CompanyView, error) {
	reason = clean(reason)
	if !approve && (len([]rune(reason)) < 5 || len([]rune(reason)) > 500) {
		return nil, domerr.Validation(map[string]string{"reason": "a rejection reason of 5-500 characters is required"})
	}
	target, action, subject := "ACTIVE", "COMPANY_APPROVED", events.SubjectCompanyApproved
	if !approve {
		target, action, subject = "REJECTED", "COMPANY_REJECTED", events.SubjectCompanyRejected
	}
	var out Company
	err := s.UoW.Do(ctx, domain.ForActor(a), func(ctx context.Context, tx Tx) error {
		before, err := tx.Company(ctx, id)
		if err != nil {
			return err
		}
		var rr *string
		if !approve {
			rr = &reason
		}
		decided, err := tx.Decide(ctx, id, target, a.UserID, rr)
		if err != nil {
			return err
		}
		if decided == nil {
			return domerr.Conflict("company is not awaiting approval (current status: " + before.Status + ")")
		}
		out = *decided
		admin, err := tx.CompanyAdmin(ctx, id)
		if err != nil {
			return err
		}
		if err := tx.Audit(ctx, domain.AuditEntry{CompanyID: &id, Action: action, EntityType: "company", EntityID: id.String(),
			Previous: map[string]any{"status": before.Status}, New: map[string]any{"status": out.Status}, Reason: reason}); err != nil {
			return err
		}
		return tx.Enqueue(ctx, &id, subject, eventOf(out, admin, reason))
	})
	if err != nil {
		if _, ok := domerr.As(err); ok {
			return nil, err
		}
		if errors.Is(err, domain.ErrNoRows) {
			return nil, domerr.NotFound("company not found")
		}
		return nil, domerr.Internal(err)
	}
	v := toView(out)
	return &v, nil
}

// CertificateURL returns a short-lived presigned download link and audits the access.
func (s *Service) CertificateURL(ctx context.Context, a domain.Actor, id uuid.UUID) (*CertificateLink, error) {
	var c Company
	err := s.UoW.Do(ctx, domain.ForActor(a), func(ctx context.Context, tx Tx) error {
		var e error
		c, e = tx.Company(ctx, id)
		if e != nil {
			return e
		}
		return tx.Audit(ctx, domain.AuditEntry{CompanyID: &id, Action: "GST_CERTIFICATE_ACCESSED", EntityType: "company", EntityID: id.String()})
	})
	if errors.Is(err, domain.ErrNoRows) {
		return nil, domerr.NotFound("company not found")
	} else if err != nil {
		return nil, domerr.Internal(err)
	}
	if c.CertKey == nil {
		return nil, domerr.NotFound("no GST certificate on file")
	}
	name := "gst-certificate"
	if c.CertName != nil {
		name = *c.CertName
	}
	u, exp, err := s.Store.PresignGet(ctx, *c.CertKey, name)
	if err != nil {
		return nil, domerr.Unavailable("document storage unavailable", err)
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

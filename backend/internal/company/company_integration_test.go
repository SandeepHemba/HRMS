//go:build integration

package company

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/textproto"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/backend/internal/auth"
	"github.com/SandeepHemba/HRMS/backend/internal/config"
	"github.com/SandeepHemba/HRMS/backend/internal/httpx"
	"github.com/SandeepHemba/HRMS/backend/internal/middleware"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/crypto"
	"github.com/SandeepHemba/HRMS/backend/internal/platform/redis"
	"github.com/SandeepHemba/HRMS/backend/internal/testutil"
	"github.com/SandeepHemba/HRMS/backend/internal/token"
)

type memStore struct {
	mu sync.Mutex
	m  map[string][]byte
}

func (s *memStore) Put(_ context.Context, k string, r io.Reader, _ int64, _ string) error {
	b, _ := io.ReadAll(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[k] = b
	return nil
}
func (s *memStore) Remove(_ context.Context, k string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, k)
	return nil
}
func (s *memStore) PresignGet(_ context.Context, k, f string) (string, time.Time, error) {
	return "https://minio.test/" + k + "?sig=1", time.Now().Add(time.Minute), nil
}
func (s *memStore) n() int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.m) }

func fileHeader(t *testing.T, name string, content []byte) *multipart.FileHeader {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", `form-data; name="gst_certificate"; filename="`+name+`"`)
	h.Set("Content-Type", "application/octet-stream") // client-declared type is ignored
	p, _ := w.CreatePart(h)
	_, _ = p.Write(content)
	_ = w.Close()
	f, err := multipart.NewReader(&buf, w.Boundary()).ReadForm(1 << 20)
	if err != nil {
		t.Fatal(err)
	}
	return f.File["gst_certificate"][0]
}

var pdf = append([]byte("%PDF-1.4\n"), bytes.Repeat([]byte("x"), 200)...)

func newSvc(t *testing.T) (*Service, *testutil.Env, *memStore) {
	env := testutil.Start(t)
	mr := miniredis.RunT(t)
	rc, _ := redis.New(context.Background(), config.Redis{Addr: mr.Addr()})
	cipher, _ := crypto.NewFieldCipher(make([]byte, 32))
	acfg := config.Auth{JWTSecret: []byte("0123456789abcdef0123456789abcdef"), JWTIssuer: "hrms", AccessTTL: time.Minute, RefreshTTL: time.Hour, MaxFailedAttempts: 3, LockDuration: time.Minute, TOTPEnforcedRoles: map[string]bool{}}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	as, err := auth.NewService(env.App, rc, token.NewManager(acfg.JWTSecret, "hrms", time.Minute), cipher, acfg, log)
	if err != nil {
		t.Fatal(err)
	}
	st := &memStore{m: map[string][]byte{}}
	return &Service{DB: env.App, Store: st, Auth: as, Cfg: config.Onboarding{TokenTTL: time.Hour, MaxCertBytes: 1 << 20, AllowedCertMIME: []string{"application/pdf", "image/jpeg", "image/png"}}, Log: log}, env, st
}

func step1(t *testing.T, gstin string) Step1Input {
	return Step1Input{LegalName: "Acme Industries Pvt Ltd", TradeName: "Acme Industries", GSTIN: gstin, Address: "12 MG Road, Bengaluru",
		City: "Bengaluru", Pincode: "560001", ContactEmail: "Hr@Acme.co", ContactMobile: "98765 43210", Certificate: fileHeader(t, "gst.pdf", pdf)}
}

func TestOnboardingEndToEnd(t *testing.T) {
	ctx := context.Background()
	s, env, store := newSvc(t)

	// --- validation ---------------------------------------------------------
	bad := step1(t, "27AAPFU0939F1ZW") // wrong checksum
	_, err := s.StartOnboarding(ctx, bad)
	var he *httpx.Error
	if !errors.As(err, &he) || he.Code != httpx.CodeValidation || he.Details["gstin"] == "" {
		t.Fatalf("checksum failure must be a validation error on gstin: %v", err)
	}
	txt := step1(t, "27AAPFU0939F1ZV")
	txt.Certificate = fileHeader(t, "x.exe", []byte("MZ\x90\x00 not a document"))
	if _, err := s.StartOnboarding(ctx, txt); err == nil {
		t.Fatal("non-document upload accepted")
	}
	if store.n() != 0 {
		t.Fatal("rejected uploads must not reach object storage")
	}

	// --- step 1 -------------------------------------------------------------
	r1, err := s.StartOnboarding(ctx, step1(t, "27aapfu0939f1zv"))
	if err != nil {
		t.Fatalf("step1: %v", err)
	}
	if r1.GST.PAN != "AAPFU0939F" || r1.GST.StateCode != "27" || r1.GST.StateName != "Maharashtra" || r1.OnboardingToken == "" || !strings.HasPrefix(r1.CompanyCode, "ACMEIN") {
		t.Fatalf("derived data wrong: %+v", r1)
	}
	if store.n() != 1 {
		t.Fatal("GST certificate must be stored")
	}
	// the same GSTIN cannot be started again while a live draft exists
	if _, err := s.StartOnboarding(ctx, step1(t, "27AAPFU0939F1ZV")); err == nil {
		t.Fatal("duplicate GSTIN accepted")
	}
	if store.n() != 1 {
		t.Fatal("conflicting attempt must clean up its upload")
	}

	// --- step 2 -------------------------------------------------------------
	if _, err := s.CompleteOnboarding(ctx, Step2Input{Token: "bogus", FullName: "Priya", Email: "priya@acme.co", Mobile: "9811111111", Password: "Correct-Horse-9"}); err == nil {
		t.Fatal("bogus token accepted")
	}
	if _, err := s.CompleteOnboarding(ctx, Step2Input{Token: r1.OnboardingToken, FullName: "Priya", Email: "priya@acme.co", Mobile: "9811111111", Password: "weak"}); err == nil {
		t.Fatal("weak password accepted")
	}
	r2, err := s.CompleteOnboarding(ctx, Step2Input{Token: r1.OnboardingToken, FullName: "Priya Nair", Email: "Priya@Acme.co", Mobile: "98111 11111", Password: "Correct-Horse-9"})
	if err != nil {
		t.Fatalf("step2: %v", err)
	}
	if r2.Status != "PENDING_APPROVAL" || r2.CompanyCode != r1.CompanyCode {
		t.Fatalf("unexpected result: %+v", r2)
	}
	if _, err := s.CompleteOnboarding(ctx, Step2Input{Token: r1.OnboardingToken, FullName: "Priya Nair", Email: "x@acme.co", Mobile: "9811111112", Password: "Correct-Horse-9"}); err == nil {
		t.Fatal("onboarding token must be single-use")
	}

	// password stored as argon2id, never plaintext
	var ph string
	_ = env.Owner.QueryRow(ctx, `SELECT password_hash FROM users WHERE email='priya@acme.co'`).Scan(&ph)
	if !strings.HasPrefix(ph, "$argon2id$") || strings.Contains(ph, "Correct-Horse") {
		t.Fatalf("password hash: %q", ph)
	}

	// --- outbox + audit written atomically with the state change ------------------
	var ob, au int
	_ = env.Owner.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE subject='hrms.company.submitted'`).Scan(&ob)
	_ = env.Owner.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE action IN ('COMPANY_ONBOARDING_STARTED','USER_CREATED','COMPANY_SUBMITTED')`).Scan(&au)
	if ob != 1 || au != 3 {
		t.Fatalf("outbox=%d audit=%d", ob, au)
	}

	// --- platform review -----------------------------------------------------
	var pid uuid.UUID
	_ = env.Owner.QueryRow(ctx, `INSERT INTO users (role, full_name, email, password_hash) VALUES ('PLATFORM_ADMIN','Plat','plat@hrms.io','x') RETURNING id`).Scan(&pid)
	plat := middleware.Principal{UserID: pid, Role: "PLATFORM_ADMIN"}

	list, err := s.List(ctx, plat, "PENDING_APPROVAL", 10, 0)
	if err != nil || len(list) != 1 || list[0].PANMasked != "AA******9F" || list[0].StateName != "Maharashtra" {
		t.Fatalf("list: %v %+v", err, list)
	}
	if _, err := s.List(ctx, plat, "DRAFT", 10, 0); err == nil {
		t.Fatal("drafts must not be listable")
	}
	link, err := s.CertificateURL(ctx, plat, list[0].ID)
	if err != nil || !strings.HasPrefix(link.URL, "https://minio.test/companies/") {
		t.Fatalf("certificate link: %v", err)
	}
	// a company admin principal sees no other tenant's company even if it asks by id
	tenant := middleware.Principal{UserID: uuid.New(), CompanyID: ptr(uuid.New()), Role: "COMPANY_ADMIN"}
	if _, err := s.Get(ctx, tenant, list[0].ID); err == nil {
		t.Fatal("RLS must hide the company from another tenant")
	}

	if _, err := s.Decide(ctx, plat, list[0].ID, false, "no"); err == nil {
		t.Fatal("rejection without a proper reason accepted")
	}
	v, err := s.Decide(ctx, plat, list[0].ID, true, "")
	if err != nil || v.Status != "ACTIVE" {
		t.Fatalf("approve: %v", err)
	}
	if _, err := s.Decide(ctx, plat, list[0].ID, true, ""); err == nil {
		t.Fatal("double decision accepted")
	}
	var seeded int
	if err := env.Owner.QueryRow(ctx, `SELECT count(*) FROM leave_types WHERE company_id=$1`, list[0].ID).Scan(&seeded); err != nil || seeded != 4 {
		t.Fatalf("approval should seed the 4 default leave types, got %d (%v)", seeded, err)
	}
	_ = env.Owner.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE subject='hrms.company.approved'`).Scan(&ob)
	if ob != 1 {
		t.Fatal("approval event missing")
	}

	// --- the admin can now sign in --------------------------------------------
	sess, err := s.Auth.Login(ctx, auth.LoginInput{CompanyCode: r1.CompanyCode, Identifier: "priya@acme.co", Password: "Correct-Horse-9"})
	if err != nil || sess.User.Role != "COMPANY_ADMIN" {
		t.Fatalf("login after approval: %v", err)
	}

	// --- rejected company frees its GSTIN for a new application ------------------------
	r3, err := s.StartOnboarding(ctx, step1(t, "07AAGFF2194N1Z1"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CompleteOnboarding(ctx, Step2Input{Token: r3.OnboardingToken, FullName: "Ravi K", Email: "ravi@gff.co", Mobile: "9822222222", Password: "Correct-Horse-9"}); err != nil {
		t.Fatal(err)
	}
	var cid uuid.UUID
	_ = env.Owner.QueryRow(ctx, `SELECT id FROM companies WHERE gstin='07AAGFF2194N1Z1'`).Scan(&cid)
	if v, err := s.Decide(ctx, plat, cid, false, "GST certificate is illegible"); err != nil || v.Status != "REJECTED" {
		t.Fatalf("reject: %v", err)
	}
	if _, err := s.StartOnboarding(ctx, step1(t, "07AAGFF2194N1Z1")); err != nil {
		t.Fatalf("a rejected GSTIN must be re-registrable: %v", err)
	}

	// --- expired draft is replaced -------------------------------------------------
	if _, err := env.Owner.Exec(ctx, `UPDATE companies SET onboarding_expires_at = now() - interval '1 hour' WHERE status='DRAFT'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartOnboarding(ctx, step1(t, "07AAGFF2194N1Z1")); err != nil {
		t.Fatalf("expired draft must be replaced: %v", err)
	}
}

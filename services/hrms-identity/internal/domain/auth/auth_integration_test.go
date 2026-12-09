//go:build integration

package auth_test

import (
	"context"
	"github.com/SandeepHemba/HRMS/services/hrms-identity/internal/domain/auth"
	repo "github.com/SandeepHemba/HRMS/services/hrms-identity/internal/repository/postgres"
	cache "github.com/SandeepHemba/HRMS/services/hrms-identity/internal/repository/redis"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pquerna/otp/totp"

	"github.com/SandeepHemba/HRMS/shared/config"
	"github.com/SandeepHemba/HRMS/shared/db"
	"github.com/SandeepHemba/HRMS/shared/domain"
	"github.com/SandeepHemba/HRMS/shared/httpx"
	"github.com/SandeepHemba/HRMS/shared/platform/crypto"
	"github.com/SandeepHemba/HRMS/shared/platform/postgres"
	"github.com/SandeepHemba/HRMS/shared/platform/redis"
	"github.com/SandeepHemba/HRMS/shared/testutil"
	"github.com/SandeepHemba/HRMS/shared/token"
)

const goodPw = "Correct-Horse-9"

type rig struct {
	svc   *auth.Service
	env   *testutil.Env
	rc    *redis.Client
	co    uuid.UUID
	admin uuid.UUID
	emp   uuid.UUID
}

func setup(t *testing.T) *rig {
	t.Helper()
	ctx := context.Background()
	env := testutil.Start(t)
	mr := miniredis.RunT(t)
	rc, err := redis.New(ctx, config.Redis{Addr: mr.Addr()})
	if err != nil {
		t.Fatal(err)
	}
	cipher, _ := crypto.NewFieldCipher(make([]byte, 32))
	cfg := config.Auth{
		JWTSecret: []byte("0123456789abcdef0123456789abcdef"), JWTIssuer: "hrms", AccessTTL: 15 * time.Minute, RefreshTTL: 24 * time.Hour,
		MaxFailedAttempts: 3, LockDuration: 10 * time.Minute, TOTPIssuer: "HRMS",
		TOTPEnforcedRoles: map[string]bool{"COMPANY_ADMIN": true, "PLATFORM_ADMIN": true},
	}
	svc, err := auth.NewService(&repo.AuthUnitOfWork{Store: &repo.Store{DB: env.App}}, &cache.Cache{C: rc}, token.NewManager(cfg.JWTSecret, cfg.JWTIssuer, cfg.AccessTTL), cipher, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	svc.PasswordParams = crypto.PasswordParams{Memory: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLen: 16, KeyLen: 32}
	hash, _ := svc.HashPassword(goodPw)

	r := &rig{svc: svc, env: env, rc: rc, co: uuid.New(), admin: uuid.New(), emp: uuid.New()}
	must := func(_ any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(env.Owner.Exec(ctx, `INSERT INTO companies (id, code, legal_name, trade_name, gstin, pan, gst_state_code, registered_address, contact_email, contact_mobile, status)
		VALUES ($1,'ACME001','Acme','Acme','07AAGFF2194N1Z1','AAGFF2194N','07','1 Main Road, Delhi','a@acme.co','+919876543210','ACTIVE')`, r.co))
	must(env.Owner.Exec(ctx, `INSERT INTO users (id, company_id, role, full_name, email, mobile, password_hash) VALUES ($1,$2,'COMPANY_ADMIN','Admin','admin@acme.co','+919811111111',$3)`, r.admin, r.co, hash))
	must(env.Owner.Exec(ctx, `INSERT INTO users (id, company_id, role, full_name, employee_code, mobile, password_hash) VALUES ($1,$2,'EMPLOYEE','Shop Floor','SUP26-00042','+919822222222',$3)`, r.emp, r.co, hash))
	must(env.Owner.Exec(ctx, `INSERT INTO users (role, full_name, email, password_hash) VALUES ('PLATFORM_ADMIN','Plat','plat@hrms.io',$1)`, hash))
	return r
}

func (r *rig) login(ident, pw, code string) (*auth.Session, error) {
	return r.svc.Login(context.Background(), auth.LoginInput{CompanyCode: "acme001", Identifier: ident, Password: pw, TOTPCode: code, UserAgent: "test"})
}

func code(t *testing.T, err error, want httpx.Code) {
	t.Helper()
	var he *httpx.Error
	if !asHTTP(err, &he) || he.Code != want {
		t.Fatalf("want %s, got %v", want, err)
	}
}

func (r *rig) auditCount(t *testing.T, action string) int {
	t.Helper()
	var n int
	if err := r.env.Owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_logs WHERE action=$1`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// who is the authenticated caller plus the session the token belongs to.
type who struct {
	A         domain.Actor
	SID       uuid.UUID
	TOTPSetup bool
}

func asHTTP(err error, dst **httpx.Error) bool {
	if err == nil {
		return false
	}
	*dst = httpx.Normalize(err)
	return true
}

func genericMsg() string { return httpx.Normalize(auth.ErrInvalidCredentials()).Message }

func principal(t *testing.T, r *rig, s *auth.Session) who {
	t.Helper()
	c, err := r.svc.Tokens.Parse(s.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	uid, _ := c.UserID()
	return who{A: domain.Actor{UserID: uid, CompanyID: c.CompanyID, Role: c.Role}, SID: c.SessionID, TOTPSetup: c.TOTPSetup}
}

func TestLoginByEveryIdentifier(t *testing.T) {
	r := setup(t)
	for name, ident := range map[string]string{"email": "Admin@Acme.co", "mobile": "98111 11111", "employee id": "sup26-00042"} {
		want := "COMPANY_ADMIN"
		if name == "employee id" {
			want = "EMPLOYEE"
		}
		if name == "employee id" || name != "mobile" {
			s, err := r.login(ident, goodPw, "")
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if s.User.Role != want {
				t.Fatalf("%s: role %s", name, s.User.Role)
			}
		}
	}
	if s, err := r.login("9811111111", goodPw, ""); err != nil || s.User.Role != "COMPANY_ADMIN" {
		t.Fatalf("mobile login: %v", err)
	}
	if s, err := r.login("9822222222", goodPw, ""); err != nil || s.User.Role != "EMPLOYEE" {
		t.Fatalf("employee mobile login: %v", err)
	}
	// employees are not TOTP-enforced; admins are
	s, _ := r.login("sup26-00042", goodPw, "")
	if s.TOTPSetupRequired {
		t.Fatal("employee must not be forced into TOTP")
	}
	s, _ = r.login("admin@acme.co", goodPw, "")
	if !s.TOTPSetupRequired {
		t.Fatal("company admin must be forced to enrol TOTP")
	}
	// platform admin: no company code
	ps, err := r.svc.Login(context.Background(), auth.LoginInput{Identifier: "plat@hrms.io", Password: goodPw})
	if err != nil || ps.User.Role != "PLATFORM_ADMIN" || ps.User.CompanyID != nil {
		t.Fatalf("platform login: %v %+v", err, ps)
	}
	// a company user cannot use the company-less path, nor another company's code
	if _, err := r.svc.Login(context.Background(), auth.LoginInput{Identifier: "admin@acme.co", Password: goodPw}); err == nil {
		t.Fatal("company admin must not authenticate without a company code")
	}
	if _, err := r.svc.Login(context.Background(), auth.LoginInput{CompanyCode: "NOPE999", Identifier: "admin@acme.co", Password: goodPw}); err == nil {
		t.Fatal("unknown company accepted")
	}
	if r.auditCount(t, "LOGIN_SUCCESS") < 5 {
		t.Fatal("successful logins must be audited")
	}
}

func TestLockoutAndGenericErrors(t *testing.T) {
	r := setup(t)
	for i := 0; i < 2; i++ {
		_, err := r.login("admin@acme.co", "wrong-password-1", "")
		code(t, err, httpx.CodeUnauthorized)
	}
	_, err := r.login("admin@acme.co", "wrong-password-1", "") // 3rd failure -> lock
	code(t, err, httpx.CodeUnauthorized)
	_, err = r.login("admin@acme.co", goodPw, "") // even the right password is refused while locked
	code(t, err, httpx.CodeUnauthorized)
	// unknown user gets the same shape of error as a wrong password
	_, err = r.login("ghost@acme.co", "whatever-12345", "")
	var he *httpx.Error
	if !asHTTP(err, &he) || he.Message != genericMsg() {
		t.Fatalf("unknown user error must be generic: %v", err)
	}
	if r.auditCount(t, "LOGIN_FAILED") < 3 || r.auditCount(t, "ACCOUNT_LOCKED") != 1 {
		t.Fatal("failures and lockout must be audited")
	}
	// expire the lock -> login works and counter resets
	if _, err := r.env.Owner.Exec(context.Background(), `UPDATE users SET locked_until = now() - interval '1 minute' WHERE id=$1`, r.admin); err != nil {
		t.Fatal(err)
	}
	if _, err := r.login("admin@acme.co", goodPw, ""); err != nil {
		t.Fatalf("login after lock expiry: %v", err)
	}
}

func TestPendingCompanyCannotLogIn(t *testing.T) {
	r := setup(t)
	if _, err := r.env.Owner.Exec(context.Background(), `UPDATE companies SET status='PENDING_APPROVAL' WHERE id=$1`, r.co); err != nil {
		t.Fatal(err)
	}
	_, err := r.login("admin@acme.co", goodPw, "")
	code(t, err, httpx.CodeForbidden)
	_, err = r.login("admin@acme.co", "wrong-password-1", "")
	code(t, err, httpx.CodeUnauthorized) // status is only revealed after the password is proven
}

func TestTOTPLifecycleAndReplay(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	s, _ := r.login("admin@acme.co", goodPw, "")
	p := principal(t, r, s)
	if !p.TOTPSetup {
		t.Fatal("setup-restricted token expected")
	}
	setup, err := r.svc.BeginTOTP(ctx, p.A)
	if err != nil || setup.Secret == "" || setup.OTPAuthURL == "" {
		t.Fatalf("begin: %v", err)
	}
	var enc []byte
	_ = r.env.Owner.QueryRow(ctx, `SELECT totp_secret_enc FROM users WHERE id=$1`, r.admin).Scan(&enc)
	if len(enc) == 0 || string(enc) == setup.Secret {
		t.Fatal("secret must be stored encrypted")
	}
	if _, _, err := r.svc.EnableTOTP(ctx, p.A, p.SID, "000000"); err == nil {
		t.Fatal("wrong code enabled TOTP")
	}
	c1, _ := totp.GenerateCode(setup.Secret, time.Now())
	access, _, err := r.svc.EnableTOTP(ctx, p.A, p.SID, c1)
	if err != nil {
		t.Fatalf("enable: %v", err)
	}
	if cl, _ := r.svc.Tokens.Parse(access); cl.TOTPSetup {
		t.Fatal("token after enrolment must not be setup-restricted")
	}
	// the code just used is rejected at login (replay protection) ...
	_, err = r.login("admin@acme.co", goodPw, c1)
	code(t, err, httpx.CodeUnauthorized)
	// ... missing code is distinguishable, a fresh one (next step) works
	_, err = r.login("admin@acme.co", goodPw, "")
	code(t, err, httpx.CodeTOTPRequired)
	c2, _ := totp.GenerateCode(setup.Secret, time.Now().Add(30*time.Second))
	if s2, err := r.login("admin@acme.co", goodPw, c2); err != nil || s2.TOTPSetupRequired {
		t.Fatalf("login with totp: %v", err)
	}
	if r.auditCount(t, "TOTP_ENABLED") != 1 {
		t.Fatal("TOTP enablement must be audited")
	}
	// enforced role cannot disable
	if err := r.svc.DisableTOTP(ctx, p.A, goodPw, c2); err == nil {
		t.Fatal("company admin must not disable TOTP")
	}
}

func TestRefreshRotationAndReuseDetection(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	s1, _ := r.login("sup26-00042", goodPw, "")
	live := func(s *auth.Session) bool {
		ok, _ := r.rc.SessionLive(ctx, principal(t, r, s).SID.String())
		return ok
	}
	if !live(s1) {
		t.Fatal("session must be live after login")
	}
	s2, err := r.svc.Refresh(ctx, s1.RefreshToken, "ua", nil)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if s2.RefreshToken == s1.RefreshToken || live(s1) || !live(s2) {
		t.Fatal("rotation must replace the refresh token and retire the old session")
	}
	// replaying the old refresh token = theft signal: whole family dies
	if _, err := r.svc.Refresh(ctx, s1.RefreshToken, "attacker", nil); err == nil {
		t.Fatal("reused refresh token accepted")
	}
	if live(s2) {
		t.Fatal("family must be revoked after reuse")
	}
	if _, err := r.svc.Refresh(ctx, s2.RefreshToken, "ua", nil); err == nil {
		t.Fatal("legitimate token of a revoked family must be dead")
	}
	if r.auditCount(t, "REFRESH_TOKEN_REUSE_DETECTED") < 1 {
		t.Fatal("reuse must be audited")
	}
	if _, err := r.svc.Refresh(ctx, "garbage", "ua", nil); err == nil {
		t.Fatal("garbage token accepted")
	}
}

func TestLogoutRevokesImmediately(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	s, _ := r.login("sup26-00042", goodPw, "")
	p := principal(t, r, s)
	if err := r.svc.Logout(ctx, p.A, p.SID); err != nil {
		t.Fatal(err)
	}
	if ok, _ := r.rc.SessionLive(ctx, p.SID.String()); ok {
		t.Fatal("session still live after logout")
	}
	if _, err := r.svc.Refresh(ctx, s.RefreshToken, "ua", nil); err == nil {
		t.Fatal("refresh token usable after logout")
	}
	if r.auditCount(t, "LOGOUT") != 1 {
		t.Fatal("logout must be audited")
	}
	me, err := r.svc.Me(ctx, principal(t, r, s).A)
	if err != nil || me.EmployeeCode == nil || *me.EmployeeCode != "SUP26-00042" {
		t.Fatalf("me: %v", err)
	}
}

func TestBootstrapPlatformAdminIsIdempotent(t *testing.T) {
	r := setup(t) // fixture already holds a platform admin
	created, err := r.svc.EnsurePlatformAdmin(context.Background(), "boot@hrms.io", "Str0ng-Bootstrap-Pw", "Boot")
	if err != nil || created {
		t.Fatalf("must not create a second platform admin: created=%v err=%v", created, err)
	}
	_ = pgx.ErrNoRows
	_ = db.UserRolePLATFORMADMIN
	_ = postgres.SystemTenant
}

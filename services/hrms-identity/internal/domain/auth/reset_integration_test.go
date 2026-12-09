//go:build integration

package auth_test

import (
	"context"
	"github.com/SandeepHemba/HRMS/services/hrms-identity/internal/domain/auth"
	"net/http"
	"testing"

	"github.com/SandeepHemba/HRMS/shared/httpx"
)

func httpStatus(err error) int {
	var he *httpx.Error
	if asHTTP(err, &he) {
		return he.Status
	}
	return 0
}

// every failure path of Login must be indistinguishable (status, code and message)
func TestLoginFailuresAreIndistinguishable(t *testing.T) {
	r := setup(t)
	var got []*httpx.Error
	rec := func(err error) {
		t.Helper()
		var he *httpx.Error
		if !asHTTP(err, &he) {
			t.Fatalf("want http error, got %v", err)
		}
		got = append(got, he)
	}
	_, err := r.login("ghost@acme.co", "whatever-12345", "")
	rec(err)
	for i := 0; i < 3; i++ { // 3rd failure triggers the lock
		_, err = r.login("admin@acme.co", "wrong-password-1", "")
		rec(err)
	}
	_, err = r.login("admin@acme.co", "wrong-password-1", "") // while locked
	rec(err)
	_, err = r.login("admin@acme.co", goodPw, "") // correct password while locked
	rec(err)
	if _, e := r.env.Owner.Exec(context.Background(), `UPDATE users SET status='DISABLED' WHERE id=$1`, r.emp); e != nil {
		t.Fatal(e)
	}
	_, err = r.login("sup26-00042", goodPw, "") // disabled account
	rec(err)
	for _, e := range got {
		if e.Status != http.StatusUnauthorized || e.Code != httpx.CodeUnauthorized || e.Message != genericMsg() {
			t.Fatalf("non-uniform failure: %+v", e)
		}
	}
	if len(got) < 7 {
		t.Fatalf("only %d paths exercised", len(got))
	}
}

func (r *rig) changePw(t *testing.T, ident, cur, next string) error {
	t.Helper()
	s, err := r.login(ident, cur, "")
	if err != nil {
		t.Fatalf("login %s: %v", ident, err)
	}
	return r.svc.ChangePassword(context.Background(), principal(t, r, s).A, cur, next)
}

func TestPasswordPolicyAndHistory(t *testing.T) {
	r := setup(t)
	for _, bad := range []string{"My-admin@acme.co-1", "ADMIN-pass-77x", "Aa1-9811111111-x"} {
		err := r.changePw(t, "admin@acme.co", goodPw, bad)
		code(t, err, httpx.CodeValidation)
		if httpStatus(err) != 422 {
			t.Fatalf("%q: status %d", bad, httpStatus(err))
		}
	}
	if err := r.changePw(t, "sup26-00042", goodPw, "Worker-sup26-00042-9"); httpStatus(err) != 422 {
		t.Fatalf("employee code in password must be 422, got %v", err)
	}
	// rotate A(good) -> B -> C -> D; B, C, D are blocked, the original A is free again
	pws := []string{goodPw, "Second-Pass-22!", "Third-Pass-33!", "Fourth-Pass-44!"}
	for i := 1; i < len(pws); i++ {
		if err := r.changePw(t, "admin@acme.co", pws[i-1], pws[i]); err != nil {
			t.Fatalf("rotate %d: %v", i, err)
		}
	}
	for _, reuse := range pws[1:] {
		// current is D; changing to D is "same as current", B and C hit the history
		err := r.changePw(t, "admin@acme.co", pws[3], reuse)
		if httpStatus(err) != 422 {
			t.Fatalf("reuse of %q must be 422, got %v", reuse, err)
		}
	}
	if err := r.changePw(t, "admin@acme.co", pws[3], goodPw); err != nil {
		t.Fatalf("a password outside the last 3 may be reused: %v", err)
	}
	var n int
	if err := r.env.Owner.QueryRow(context.Background(), `SELECT count(*) FROM password_history WHERE user_id=$1`, r.admin).Scan(&n); err != nil || n != 3 {
		t.Fatalf("history must keep exactly 3 hashes, got %d (%v)", n, err)
	}
}

func (r *rig) forgot(t *testing.T, co, ident string) auth.ForgotResult {
	t.Helper()
	res, err := r.svc.ForgotPassword(context.Background(), auth.ForgotInput{CompanyCode: co, Identifier: ident})
	if err != nil {
		t.Fatalf("forgot: %v", err)
	}
	return res
}

func (r *rig) otpOf(t *testing.T, ident string) string {
	t.Helper()
	r.svc.Cfg.ExposeResetOTP = true
	return r.forgot(t, "ACME001", ident).DevOTP
}

func (r *rig) reset(otp, pw string) error {
	return r.svc.ResetPassword(context.Background(), auth.ResetInput{CompanyCode: "ACME001", Identifier: "admin@acme.co", OTP: otp, NewPassword: pw})
}

func TestForgotPasswordIsAccountBlindAndNeverLeaksOTP(t *testing.T) {
	r := setup(t)
	known := r.forgot(t, "ACME001", "admin@acme.co")
	unknown := r.forgot(t, "ACME001", "ghost@acme.co")
	noCompany := r.forgot(t, "NOPE999", "admin@acme.co")
	if known != unknown || known != noCompany || known.Message != auth.ForgotAccepted || known.DevOTP != "" {
		t.Fatalf("responses must be identical and OTP-free in production mode: %+v %+v %+v", known, unknown, noCompany)
	}
	var n int
	if err := r.env.Owner.QueryRow(context.Background(), `SELECT count(*) FROM outbox_events WHERE subject='hrms.auth.password_reset'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("exactly one reset e-mail must be queued, got %d (%v)", n, err)
	}
	if r.auditCount(t, "PASSWORD_RESET_REQUESTED") != 1 {
		t.Fatal("reset request must be audited once")
	}
}

func TestResetPasswordLifecycle(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	old, err := r.login("admin@acme.co", goodPw, "")
	if err != nil {
		t.Fatal(err)
	}
	otp := r.otpOf(t, "admin@acme.co")
	if len(otp) != 6 {
		t.Fatalf("otp %q", otp)
	}
	// policy violation does not burn the code
	if err := r.reset(otp, "Admin@acme.co-123"); httpStatus(err) != 422 {
		t.Fatalf("weak/personal password must be 422, got %v", err)
	}
	// history: the current password is rejected too
	if err := r.reset(otp, goodPw); httpStatus(err) != 422 {
		t.Fatalf("reuse must be 422, got %v", err)
	}
	if err := r.reset(otp, "Brand-New-Pass-55!"); err != nil {
		t.Fatalf("reset: %v", err)
	}
	// single use
	if err := r.reset(otp, "Another-Pass-66!"); httpStatus(err) != http.StatusBadRequest {
		t.Fatalf("replayed OTP must be refused, got %v", err)
	}
	// sessions revoked, old password dead, new works
	if live, _ := r.rc.SessionLive(ctx, old.User.ID.String()); live {
		t.Fatal("session key shape sanity")
	}
	var revoked int
	if err := r.env.Owner.QueryRow(ctx, `SELECT count(*) FROM user_sessions WHERE user_id=$1 AND revoked_at IS NULL`, r.admin).Scan(&revoked); err != nil || revoked != 0 {
		t.Fatalf("all sessions must be revoked, %d live (%v)", revoked, err)
	}
	if _, err := r.login("admin@acme.co", goodPw, ""); err == nil {
		t.Fatal("old password must stop working")
	}
	if _, err := r.login("admin@acme.co", "Brand-New-Pass-55!", ""); err != nil {
		t.Fatalf("new password: %v", err)
	}
	if r.auditCount(t, "PASSWORD_RESET_OTP") != 1 {
		t.Fatal("successful reset must be audited")
	}
}

func TestResetPasswordWrongAttemptCapAndExpiry(t *testing.T) {
	r := setup(t)
	otp := r.otpOf(t, "admin@acme.co")
	wrong := "000000"
	if otp == wrong {
		wrong = "111111"
	}
	for i := 0; i < auth.ResetMaxAttempts; i++ {
		if err := r.reset(wrong, "Brand-New-Pass-55!"); httpStatus(err) != http.StatusBadRequest {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	// 5 wrong attempts burn the code: even the right one is dead now
	if err := r.reset(otp, "Brand-New-Pass-55!"); httpStatus(err) != http.StatusBadRequest {
		t.Fatalf("code must be invalidated after %d wrong attempts, got %v", auth.ResetMaxAttempts, err)
	}
	// expiry
	otp = r.otpOf(t, "sup26-00042") // different user, own code
	_ = otp
	otp = r.otpOf(t, "admin@acme.co")
	mr := r.rc.Options().Addr
	_ = mr
	if err := r.rc.Del(context.Background(), "hrms:pwreset:otp:"+r.admin.String()).Err(); err != nil { // simulate TTL expiry
		t.Fatal(err)
	}
	if err := r.reset(otp, "Brand-New-Pass-55!"); httpStatus(err) != http.StatusBadRequest {
		t.Fatalf("expired code must be refused, got %v", err)
	}
	if _, err := r.login("admin@acme.co", goodPw, ""); err != nil {
		t.Fatalf("password must be unchanged: %v", err)
	}
}

func TestForgotAndResetRateLimits(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	// per-identifier: only auth.ForgotPerIdentifier codes are issued per window, answers stay identical
	r.svc.Cfg.ExposeResetOTP = true
	issued := 0
	for i := 0; i < auth.ForgotPerIdentifier+3; i++ {
		res, err := r.svc.ForgotPassword(ctx, auth.ForgotInput{CompanyCode: "ACME001", Identifier: "admin@acme.co"})
		if err != nil || res.Message != auth.ForgotAccepted {
			t.Fatalf("forgot %d: %v", i, err)
		}
		if res.DevOTP != "" {
			issued++
		}
	}
	if issued != auth.ForgotPerIdentifier {
		t.Fatalf("issued %d codes, want %d", issued, auth.ForgotPerIdentifier)
	}
	// per-IP: 429 once the hourly quota is spent
	var last error
	for i := 0; i < auth.ForgotPerIP+2; i++ {
		_, last = r.svc.ForgotPassword(ctx, auth.ForgotInput{CompanyCode: "ACME001", Identifier: "ghost@acme.co"})
	}
	if httpStatus(last) != http.StatusTooManyRequests {
		t.Fatalf("per-IP limit must yield 429, got %v", last)
	}
	// reset endpoint is throttled as well
	for i := 0; i < auth.ResetPerIdentifier+2; i++ {
		last = r.svc.ResetPassword(ctx, auth.ResetInput{CompanyCode: "ACME001", Identifier: "ghost@acme.co", OTP: "123456", NewPassword: "Whatever-Pass-1!"})
	}
	if httpStatus(last) != http.StatusTooManyRequests {
		t.Fatalf("reset must be throttled, got %v", last)
	}
}

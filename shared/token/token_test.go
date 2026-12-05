package token

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func TestIssueParse(t *testing.T) {
	m := NewManager([]byte("0123456789abcdef0123456789abcdef"), "hrms", time.Minute)
	uid, sid, cid := uuid.New(), uuid.New(), uuid.New()
	raw, _, err := m.Issue(IssueInput{UserID: uid, CompanyID: &cid, Role: "SUPERVISOR", SessionID: sid, TOTPSetup: true})
	if err != nil {
		t.Fatal(err)
	}
	c, err := m.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := c.UserID(); got != uid || c.SessionID != sid || *c.CompanyID != cid || c.Role != "SUPERVISOR" || !c.TOTPSetup {
		t.Fatalf("claims mismatch: %+v", c)
	}
}

func TestRejects(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	m := NewManager(secret, "hrms", time.Minute)
	good, _, _ := m.Issue(IssueInput{UserID: uuid.New(), Role: "EMPLOYEE", SessionID: uuid.New()})

	if _, err := m.Parse(good + "x"); err == nil {
		t.Error("tampered token accepted")
	}
	if _, err := NewManager([]byte("ffffffffffffffffffffffffffffffff"), "hrms", time.Minute).Parse(good); err == nil {
		t.Error("token signed with another key accepted")
	}
	if _, err := NewManager(secret, "other", time.Minute).Parse(good); err == nil {
		t.Error("wrong issuer accepted")
	}
	expired := NewManager(secret, "hrms", time.Minute)
	expired.now = func() time.Time { return time.Now().Add(-time.Hour) }
	old, _, _ := expired.Issue(IssueInput{UserID: uuid.New(), Role: "EMPLOYEE", SessionID: uuid.New()})
	if _, err := m.Parse(old); err == nil {
		t.Error("expired token accepted")
	}
	none := jwt.NewWithClaims(jwt.SigningMethodNone, Claims{RegisteredClaims: jwt.RegisteredClaims{Issuer: "hrms", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}})
	s, _ := none.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if _, err := m.Parse(s); err == nil {
		t.Error("alg=none accepted")
	}
}

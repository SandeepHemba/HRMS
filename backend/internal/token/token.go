// Package token issues and verifies the short-lived HS256 access JWTs.
package token

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// Claims carried in every access token.
type Claims struct {
	SessionID uuid.UUID  `json:"sid"`
	CompanyID *uuid.UUID `json:"cid,omitempty"`
	Role      string     `json:"role"`
	// TOTPSetup is true when the user's role requires TOTP but it is not yet enrolled:
	// the token is only valid for the TOTP enrolment endpoints.
	TOTPSetup bool `json:"tp,omitempty"`
	// PwChange is true while the user must replace a temporary/admin-set password.
	PwChange bool `json:"pw,omitempty"`
	jwt.RegisteredClaims
}

func (c Claims) UserID() (uuid.UUID, error) { return uuid.Parse(c.Subject) }

type Manager struct {
	secret []byte
	issuer string
	ttl    time.Duration
	now    func() time.Time
}

func NewManager(secret []byte, issuer string, ttl time.Duration) *Manager {
	return &Manager{secret: secret, issuer: issuer, ttl: ttl, now: time.Now}
}

type IssueInput struct {
	UserID    uuid.UUID
	CompanyID *uuid.UUID
	Role      string
	SessionID uuid.UUID
	TOTPSetup bool
	PwChange  bool
}

// Issue returns a signed access token and its expiry.
func (m *Manager) Issue(in IssueInput) (string, time.Time, error) {
	now := m.now()
	exp := now.Add(m.ttl)
	c := Claims{
		SessionID: in.SessionID,
		CompanyID: in.CompanyID,
		Role:      in.Role,
		TOTPSetup: in.TOTPSetup,
		PwChange:  in.PwChange,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    m.issuer,
			Subject:   in.UserID.String(),
			ID:        uuid.NewString(),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(exp),
		},
	}
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(m.secret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("token: sign: %w", err)
	}
	return s, exp, nil
}

var ErrInvalid = errors.New("token: invalid")

// Parse verifies signature, algorithm, issuer and time claims.
func (m *Manager) Parse(raw string) (*Claims, error) {
	var c Claims
	t, err := jwt.ParseWithClaims(raw, &c, func(t *jwt.Token) (any, error) { return m.secret, nil },
		jwt.WithValidMethods([]string{"HS256"}),
		jwt.WithIssuer(m.issuer),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(5*time.Second),
	)
	if err != nil || !t.Valid {
		return nil, ErrInvalid
	}
	return &c, nil
}

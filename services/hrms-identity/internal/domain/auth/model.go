// Package auth is the authentication domain: multi-identifier login with lockout,
// refresh-token rotation with reuse detection, logout, TOTP and the self-service
// password flows. It depends on repository and cache interfaces only; it has no SQL,
// pgx or HTTP code.
package auth

import (
	"net/netip"
	"time"

	"github.com/google/uuid"
)

// Account and company states the rules branch on.
const (
	UserActive    = "ACTIVE"
	CompanyActive = "ACTIVE"
)

// User is the stored identity record.
type User struct {
	ID                 uuid.UUID
	CompanyID          *uuid.UUID
	Role               string
	Status             string
	FullName           string
	Email              *string
	Mobile             *string
	EmployeeCode       *string
	PasswordHash       string
	MustChangePassword bool
	TOTPSecretEnc      []byte
	TOTPEnabled        bool
	FailedAttempts     int32
	LockedUntil        *time.Time
}

// Company is the part of a company the sign-in rules need.
type Company struct {
	ID     uuid.UUID
	Status string
}

// FindUser is the pre-authentication user look-up: a company (nil for platform
// administrators) plus whichever identifiers the login string could be.
type FindUser struct {
	CompanyID *uuid.UUID
	Email     *string
	Mobile    *string
	EmpCode   *string
}

// FailureResult is the lockout state after a failed attempt.
type FailureResult struct {
	Attempts    int32
	LockedUntil *time.Time
}

// NewSession is a refresh-token session to persist.
type NewSession struct {
	ID               uuid.UUID
	CompanyID        *uuid.UUID
	UserID           uuid.UUID
	FamilyID         uuid.UUID
	RefreshTokenHash []byte
	UserAgent        string
	IP               *netip.Addr
	TOTPSetupPending bool
	ExpiresAt        time.Time
}

// StoredSession is a persisted session looked up by its refresh-token hash.
type StoredSession struct {
	ID        uuid.UUID
	CompanyID *uuid.UUID
	UserID    uuid.UUID
	FamilyID  uuid.UUID
	RevokedAt *time.Time
	ExpiresAt time.Time
}

// LoginInput is a sign-in attempt.
type LoginInput struct {
	CompanyCode string // empty => platform administrator login
	Identifier  string // email | employee id | mobile
	Password    string
	TOTPCode    string
	UserAgent   string
	IP          *netip.Addr
}

// UserView is the profile returned to the signed-in user.
type UserView struct {
	ID                 uuid.UUID  `json:"id"`
	CompanyID          *uuid.UUID `json:"company_id,omitempty"`
	Role               string     `json:"role"`
	FullName           string     `json:"full_name"`
	Email              *string    `json:"email,omitempty"`
	Mobile             *string    `json:"mobile,omitempty"`
	EmployeeCode       *string    `json:"employee_code,omitempty"`
	TOTPEnabled        bool       `json:"totp_enabled"`
	MustChangePassword bool       `json:"must_change_password"`
}

// Session is the token pair issued at sign-in or refresh.
type Session struct {
	AccessToken            string    `json:"access_token"`
	AccessExpiresAt        time.Time `json:"access_expires_at"`
	RefreshToken           string    `json:"refresh_token"`
	RefreshExpiresAt       time.Time `json:"refresh_expires_at"`
	TOTPSetupRequired      bool      `json:"totp_setup_required"`
	PasswordChangeRequired bool      `json:"password_change_required"`
	User                   UserView  `json:"user"`
}

// TOTPSetup is the secret handed to the authenticator app.
type TOTPSetup struct {
	Secret     string `json:"secret"`
	OTPAuthURL string `json:"otpauth_url"`
}

func view(u User) UserView {
	return UserView{ID: u.ID, CompanyID: u.CompanyID, Role: u.Role, FullName: u.FullName,
		Email: u.Email, Mobile: u.Mobile, EmployeeCode: u.EmployeeCode, TOTPEnabled: u.TOTPEnabled, MustChangePassword: u.MustChangePassword}
}

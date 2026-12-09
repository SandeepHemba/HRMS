// Package company is the onboarding and platform-review domain: two-step self-service
// registration (company + GST certificate, then the primary administrator) and the
// platform administrator's approval workflow. It has no SQL, pgx or HTTP code.
package company

import (
	"context"
	"io"
	"time"

	"github.com/google/uuid"
)

// ObjectStore is the subset of object storage the company module needs.
type ObjectStore interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
	Remove(ctx context.Context, key string) error
	PresignGet(ctx context.Context, key, filename string) (string, time.Time, error)
}

// Certificate is an uploaded GST certificate, opened lazily by the transport layer.
type Certificate struct {
	Filename string
	Size     int64
	Open     func() (io.ReadCloser, error)
}

// Step1Input is the company + GST registration.
type Step1Input struct {
	LegalName     string
	TradeName     string
	GSTIN         string
	Address       string
	City          string
	Pincode       string
	ContactEmail  string
	ContactMobile string
	Certificate   *Certificate
}

// GSTInfo is what the GSTIN reveals.
type GSTInfo struct {
	GSTIN     string `json:"gstin"`
	PAN       string `json:"pan"`
	StateCode string `json:"state_code"`
	StateName string `json:"state_name"`
}

// Step1Result is the answer to registration step 1.
type Step1Result struct {
	OnboardingToken string    `json:"onboarding_token"`
	ExpiresAt       time.Time `json:"expires_at"`
	CompanyCode     string    `json:"company_code"`
	GST             GSTInfo   `json:"gst"`
}

// Step2Input is the primary administrator registration.
type Step2Input struct {
	Token    string
	FullName string
	Email    string
	Mobile   string
	Password string
}

// Step2Result is the answer to registration step 2.
type Step2Result struct {
	CompanyID   uuid.UUID `json:"company_id"`
	CompanyCode string    `json:"company_code"`
	Status      string    `json:"status"`
	Message     string    `json:"message"`
}

// Company is a stored company.
type Company struct {
	ID              uuid.UUID
	Code            string
	LegalName       string
	TradeName       string
	GSTIN           string
	PAN             string
	StateCode       string
	Address         string
	City            string
	Pincode         string
	ContactEmail    string
	ContactMobile   string
	Status          string
	CertKey         *string
	CertName        *string
	SubmittedAt     *time.Time
	ApprovedAt      *time.Time
	RejectionReason *string
	CreatedAt       time.Time
}

// Admin is a company administrator account.
type Admin struct {
	ID       uuid.UUID
	Role     string
	FullName string
	Email    *string
}

// Draft is an onboarding draft found by its token.
type Draft struct {
	ID     uuid.UUID
	Code   string
	Status string
}

// ExpiredDraft is a stale draft closed by a new registration for the same GSTIN.
type ExpiredDraft struct {
	ID     uuid.UUID
	OldKey string
}

// NewDraft is the data of a draft company.
type NewDraft struct {
	ID                                                  uuid.UUID
	LegalName, TradeName, GSTIN, PAN, StateCode         string
	Address, City, Pincode, ContactEmail, ContactMobile string
	CertKey, CertName, CertMime                         string
	CertSize                                            int64
	TokenHash                                           []byte
	ExpiresAt                                           time.Time
}

// NewAdmin is the primary administrator to create.
type NewAdmin struct {
	CompanyID                     uuid.UUID
	FullName, Email, Mobile, Hash string
}

// CompanyView is a company as the platform reviewer sees it.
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

// CertificateLink is a short-lived download link.
type CertificateLink struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
	FileName  string    `json:"file_name"`
}

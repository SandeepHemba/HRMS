// Package domain holds the small transport-neutral types every service's domain layer
// shares: the authenticated caller and the audit record a business operation emits.
// It has no HTTP, SQL or framework dependencies.
package domain

import "github.com/google/uuid"

// Actor is the caller of a business operation.
type Actor struct {
	UserID    uuid.UUID
	CompanyID *uuid.UUID
	Role      string
}

// AuditEntry is the audit-trail record a domain service asks its repository to write
// in the same transaction as the change it describes.
type AuditEntry struct {
	CompanyID  *uuid.UUID
	Action     string
	EntityType string
	EntityID   string
	Previous   any
	New        any
	Reason     string
}

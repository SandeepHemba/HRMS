// Package domain holds the small transport-neutral types every service's domain layer
// shares: the authenticated caller and the audit record a business operation emits.
// It has no HTTP, SQL or framework dependencies.
package domain

import (
	"errors"
	"net/netip"

	"github.com/google/uuid"
)

// ErrNoRows is returned by repositories when a lookup finds nothing (it replaces the
// driver-specific "no rows" error so domain code never imports the driver).
var ErrNoRows = errors.New("no rows")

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
	Meta       *AuditMeta
}

// AuditMeta overrides the request-scoped actor information of an audit entry. With
// Replace set it substitutes the whole record (used for anonymous or system actors);
// otherwise only the actor user and role are changed and the request's IP, agent and
// request id are kept.
type AuditMeta struct {
	Replace     bool
	ActorUserID *uuid.UUID
	ActorRole   string
	IP          *netip.Addr
	UserAgent   string
	RequestID   string
}

// Scope selects the database context a unit of work runs in.
type Scope struct {
	System    bool       // pre-authentication / system context (bypasses tenant RLS)
	Platform  bool       // cross-tenant platform administrator context
	CompanyID *uuid.UUID // tenant for company-scoped work
	UserID    *uuid.UUID
	Role      string
}

// SystemScope is the system context.
func SystemScope() Scope { return Scope{System: true} }

// ForActor scopes work to the authenticated caller: platform administrators and callers
// without a company get the platform context, everyone else their company.
func ForActor(a Actor) Scope {
	uid := a.UserID
	if a.Role == "PLATFORM_ADMIN" || a.CompanyID == nil {
		return Scope{Platform: true, UserID: &uid, Role: a.Role}
	}
	return Scope{CompanyID: a.CompanyID, UserID: &uid, Role: a.Role}
}

// ForUser scopes work to a stored user (company users to their company, others to the platform).
func ForUser(companyID *uuid.UUID, userID uuid.UUID, role string) Scope {
	if companyID == nil {
		return Scope{Platform: true, UserID: &userID, Role: role}
	}
	return Scope{CompanyID: companyID, UserID: &userID, Role: role}
}

// ForTenant scopes work to a company without a user (e.g. an anonymous request).
func ForTenant(companyID uuid.UUID, role string) Scope {
	return Scope{CompanyID: &companyID, Role: role}
}

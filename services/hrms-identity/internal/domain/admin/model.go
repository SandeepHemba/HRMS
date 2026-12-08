// Package admin is the company administrator's view of identity: user accounts, role
// permissions and the audit trail. Every change is audited in the same transaction.
// It holds the rules and repository contracts; it has no SQL, pgx or HTTP code.
package admin

import (
	"time"

	"github.com/google/uuid"
)

// Page-size limits (kept in step with httpx.PageParams).
const (
	DefaultPageSize = 20
	MaxPageSize     = 100
)

// UserView is a user account as the administrator sees it.
type UserView struct {
	ID                 uuid.UUID  `json:"id"`
	FullName           string     `json:"full_name"`
	Email              *string    `json:"email"`
	Mobile             *string    `json:"mobile"`
	EmployeeCode       *string    `json:"employee_code"`
	Role               string     `json:"role"`
	Status             string     `json:"status"`
	TOTPEnabled        bool       `json:"totp_enabled"`
	FailedAttempts     int        `json:"failed_attempts"`
	LockedUntil        *time.Time `json:"locked_until"`
	Locked             bool       `json:"locked"`
	MustChangePassword bool       `json:"must_change_password"`
	LastLoginAt        *time.Time `json:"last_login_at"`
	CreatedAt          time.Time  `json:"created_at"`
}

// UserFilter filters the user list.
type UserFilter struct {
	Q, Role, Status string
	Locked          bool
	Page, Size      int
}

// UserPage is one page of users.
type UserPage struct {
	Items []UserView `json:"items"`
	Total int        `json:"total"`
	Page  int        `json:"page"`
	Size  int        `json:"page_size"`
}

// RoleInput changes a user's role.
type RoleInput struct {
	Role   string `json:"role" binding:"required,oneof=EMPLOYEE SUPERVISOR COMPANY_ADMIN"`
	Reason string `json:"reason" binding:"max=300"`
}

// TempPassword is returned once after an administrator resets a password.
type TempPassword struct {
	UserView
	TemporaryPassword string `json:"temporary_password"`
}

// PermissionView is one permission of a role.
type PermissionView struct {
	Code        string `json:"code"`
	Description string `json:"description"`
}

// RoleView is a role with its permissions and head-count.
type RoleView struct {
	Role        string           `json:"role"`
	Users       int              `json:"users"`
	Permissions []PermissionView `json:"permissions"`
}

// AuditFilter filters the audit viewer.
type AuditFilter struct {
	From, To                  *time.Time // To is exclusive
	ActorID                   *uuid.UUID
	EntityType, Action, EntID string
	Q                         string
	Page, Size                int
}

// AuditRow is one audit-log entry.
type AuditRow struct {
	ID         uuid.UUID `json:"id"`
	At         time.Time `json:"created_at"`
	ActorID    *string   `json:"actor_user_id"`
	ActorName  *string   `json:"actor_name"`
	ActorRole  string    `json:"actor_role"`
	Action     string    `json:"action"`
	EntityType string    `json:"entity_type"`
	EntityID   string    `json:"entity_id"`
	Previous   any       `json:"previous_values"`
	New        any       `json:"new_values"`
	Reason     *string   `json:"reason"`
	IP         *string   `json:"ip_address"`
	UserAgent  *string   `json:"user_agent"`
}

// AuditPage is one page of audit entries.
type AuditPage struct {
	Items []AuditRow `json:"items"`
	Total int        `json:"total"`
	Page  int        `json:"page"`
	Size  int        `json:"page_size"`
}

// Facets feeds the viewer's filter drop-downs.
type Facets struct {
	Actions     []string `json:"actions"`
	EntityTypes []string `json:"entity_types"`
}

// PlatformRoles is the display order of the role tiers.
var PlatformRoles = []string{"PLATFORM_ADMIN", "COMPANY_ADMIN", "SUPERVISOR", "EMPLOYEE"}

// Package employee is the domain of the employee master: creation (with login account and
// generated employee ID), updates, lifecycle changes, scoped reads and bulk import. It
// holds models, validation and the repository contracts; it has no SQL, pgx or HTTP code.
package employee

import (
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/timeutil"
)

const dateLayout = "2006-01-02"

// Page-size limits for list reads (kept in step with httpx.PageParams).
const (
	DefaultPageSize = 20
	MaxPageSize     = 100
)

// Roles an employee record can carry.
const (
	RoleEmployee   = "EMPLOYEE"
	RoleSupervisor = "SUPERVISOR"
)

// Employment statuses.
const (
	StatusActive    = "ACTIVE"
	StatusOnNotice  = "ON_NOTICE"
	StatusSuspended = "SUSPENDED"
	StatusExited    = "EXITED"
)

// Login-account statuses written by lifecycle changes.
const (
	AccountActive   = "ACTIVE"
	AccountDisabled = "DISABLED"
)

var validStatus = map[string]bool{StatusActive: true, StatusOnNotice: true, StatusSuspended: true, StatusExited: true}

// Input is the create/update payload. Dates are YYYY-MM-DD.
type Input struct {
	FirstName     string     `json:"first_name" binding:"required,max=80"`
	LastName      string     `json:"last_name" binding:"max=80"`
	Gender        string     `json:"gender" binding:"omitempty,oneof=MALE FEMALE OTHER"`
	DOB           string     `json:"dob"`
	Email         string     `json:"email" binding:"max=254"`
	Mobile        string     `json:"mobile" binding:"max=20"`
	DepartmentID  *uuid.UUID `json:"department_id"`
	DesignationID uuid.UUID  `json:"designation_id" binding:"required"`
	LocationID    *uuid.UUID `json:"location_id"`
	ProjectID     *uuid.UUID `json:"project_id"`
	ShiftID       *uuid.UUID `json:"shift_id"`
	SupervisorID  *uuid.UUID `json:"supervisor_id"`
	DOJ           string     `json:"doj"` // required on create
	Role          string     `json:"role" binding:"omitempty,oneof=EMPLOYEE SUPERVISOR"`
}

// View is the employee as returned by the API.
type View struct {
	ID             uuid.UUID  `json:"id"`
	UserID         uuid.UUID  `json:"user_id"`
	EmpCode        string     `json:"emp_code"`
	FirstName      string     `json:"first_name"`
	LastName       string     `json:"last_name"`
	Gender         *string    `json:"gender,omitempty"`
	DOB            *string    `json:"dob,omitempty"`
	Email          *string    `json:"email,omitempty"`
	Mobile         *string    `json:"mobile,omitempty"`
	Role           string     `json:"role"`
	DepartmentID   *uuid.UUID `json:"department_id,omitempty"`
	Department     *string    `json:"department,omitempty"`
	DesignationID  uuid.UUID  `json:"designation_id"`
	Designation    *string    `json:"designation,omitempty"`
	LocationID     *uuid.UUID `json:"location_id,omitempty"`
	Location       *string    `json:"location,omitempty"`
	ProjectID      *uuid.UUID `json:"project_id,omitempty"`
	ProjectCode    *string    `json:"project_code,omitempty"`
	Project        *string    `json:"project,omitempty"`
	ShiftID        *uuid.UUID `json:"shift_id,omitempty"`
	Shift          *string    `json:"shift,omitempty"`
	SupervisorID   *uuid.UUID `json:"supervisor_id,omitempty"`
	SupervisorCode *string    `json:"supervisor_code,omitempty"`
	SupervisorName *string    `json:"supervisor_name,omitempty"`
	DOJ            string     `json:"doj"`
	// DOJLocked: attendance, leave or pay already depends on the joining date. Set on single-employee reads.
	DOJLocked     bool      `json:"doj_locked"`
	Status        string    `json:"status"`
	ExitDate      *string   `json:"exit_date,omitempty"`
	ExitReason    *string   `json:"exit_reason,omitempty"`
	AccountStatus string    `json:"account_status"`
	CreatedAt     time.Time `json:"created_at"`
}

// Created is returned once from creation / password reset: the temporary password
// is never stored in clear and cannot be retrieved again.
type Created struct {
	View
	TemporaryPassword string `json:"temporary_password"`
}

// StatusInput is the lifecycle-change payload.
type StatusInput struct {
	Status   string `json:"status" binding:"required,oneof=ACTIVE ON_NOTICE SUSPENDED EXITED"`
	ExitDate string `json:"exit_date"`
	Reason   string `json:"reason" binding:"max=500"`
}

// ListParams filters and pages the employee directory.
type ListParams struct {
	Status       string
	DepartmentID *uuid.UUID
	ProjectID    *uuid.UUID
	SupervisorID *uuid.UUID
	Q            string
	Page, Size   int
}

// Page is one page of the directory.
type Page struct {
	Items []View `json:"items"`
	Total int64  `json:"total"`
	Page  int    `json:"page"`
	Size  int    `json:"page_size"`
}

// Master is the part of an organisation master (designation, department, location,
// shift) the employee rules need.
type Master struct {
	Code     string
	IDPrefix string
	Active   bool
}

// ProjectRef is the part of a project the employee rules need.
type ProjectRef struct {
	Code, Status string
}

// Company carries the employee-ID settings of a company.
type Company struct {
	Code        string
	IDTemplate  string
	ResetYearly bool
}

// Record is the locked employee row used by lifecycle changes.
type Record struct {
	ID, UserID, CompanyID uuid.UUID
	Status                string
	Doj                   time.Time
}

// Fields are the editable employee columns after validation.
type Fields struct {
	FirstName, LastName                                        string
	Gender                                                     *string
	DOB                                                        *time.Time
	Email, Mobile                                              *string
	DepartmentID, LocationID, ProjectID, ShiftID, SupervisorID *uuid.UUID
	DesignationID                                              uuid.UUID
}

// NewEmployee is everything needed to create the login account and the employee row.
type NewEmployee struct {
	CompanyID    uuid.UUID
	CreatedBy    uuid.UUID
	Code         string
	FullName     string
	Role         string
	PasswordHash string
	Doj          time.Time
	Fields
}

// ListQuery is the storage-level directory query.
type ListQuery struct {
	Status                                                 *string
	DepartmentID, ProjectID, SupervisorID, ScopeSupervisor *uuid.UUID
	Q                                                      *string
	Size, Offset                                           int
}

func dstr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(dateLayout)
	return &s
}

func parseDate(s string) (time.Time, bool) {
	t, err := timeutil.ParseDate(strings.TrimSpace(s))
	return t, err == nil
}

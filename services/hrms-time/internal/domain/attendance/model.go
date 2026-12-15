// Package attendance is the domain of web check-in/out sessions, the 24-hour auto-absent
// rule, daily roll-ups and the regularization workflow. It holds the models, the business
// rules and the repository contracts; it knows nothing about SQL, pgx or HTTP.
package attendance

import (
	"net/netip"
	"time"

	"github.com/google/uuid"
)

// Roles the rules distinguish.
const (
	RoleCompanyAdmin = "COMPANY_ADMIN"
	RoleSupervisor   = "SUPERVISOR"
	RoleEmployee     = "EMPLOYEE"
)

// Day statuses of the daily roll-up.
const (
	DayPresent    = "PRESENT"
	DayHalfDay    = "HALF_DAY"
	DayAbsent     = "ABSENT"
	DayAutoAbsent = "AUTO_ABSENT"
	DayLeave      = "LEAVE"
	DayWeekOff    = "WEEK_OFF" // recorded explicitly by a supervisor, admin or client file
)

// Where a daily row came from. Anything but EMPLOYEE_PUNCH is a verified manual/imported day
// that the punch roll-up never overwrites.
const (
	SourcePunch           = "EMPLOYEE_PUNCH"
	SourceSupervisorEntry = "SUPERVISOR_ENTRY"
	SourceClientImport    = "CLIENT_IMPORT"
	SourceAdminOverride   = "ADMIN_OVERRIDE"
)

// Regularization statuses.
const (
	RegPending   = "PENDING"
	RegApproved  = "APPROVED"
	RegRejected  = "REJECTED"
	RegCancelled = "CANCELLED"
)

// Employee statuses that may record attendance.
const (
	StatusActive   = "ACTIVE"
	StatusOnNotice = "ON_NOTICE"
)

// Employee is the part of an employee record attendance needs.
type Employee struct {
	ID           uuid.UUID
	CompanyID    uuid.UUID
	UserID       uuid.UUID
	EmpCode      string
	FirstName    string
	LastName     string
	Email        *string
	Status       string
	ShiftID      *uuid.UUID
	LocationID   *uuid.UUID
	SupervisorID *uuid.UUID
	DOJ          time.Time
}

// Company carries the attendance policy of a tenant.
type Company struct {
	ID                    uuid.UUID
	Timezone              string
	AutoAbsentHours       int
	CheckoutReminderHours int
}

// Shift is a working pattern; start/end are minutes after midnight.
type Shift struct {
	ID         uuid.UUID
	StartMin   int
	EndMin     int
	Overnight  bool
	GraceInMin int
	HalfDayMin int
	FullDayMin int
}

// Session is one check-in/check-out span.
type Session struct {
	ID           uuid.UUID
	CompanyID    uuid.UUID
	EmployeeID   uuid.UUID
	BusinessDate time.Time
	ShiftID      *uuid.UUID
	State        string
	CheckInAt    time.Time
	CheckOutAt   *time.Time
	DeadlineAt   time.Time
	LateMin      int
	WorkedMin    int
	CheckInLat   *float64
}

// NewSession is the data of a check-in.
type NewSession struct {
	CompanyID    uuid.UUID
	EmployeeID   uuid.UUID
	BusinessDate time.Time
	ShiftID      *uuid.UUID
	CheckInAt    time.Time
	DeadlineAt   time.Time
	ReminderAt   time.Time
	LateMin      int
	IP           *netip.Addr
	UserAgent    *string
	Lat, Lng     *float64
}

// SessionClose is the data of a check-out.
type SessionClose struct {
	ID        uuid.UUID
	At        time.Time
	WorkedMin int
	IP        *netip.Addr
	Lat, Lng  *float64
}

// DaySummary aggregates the sessions of one employee-day.
type DaySummary struct {
	WorkedMin     int
	FirstIn       time.Time
	LastOut       time.Time
	LateMin       int
	HasAutoAbsent bool
	HasOpen       bool
}

// DailyRecord is a row of the daily roll-up.
type DailyRecord struct {
	CompanyID    uuid.UUID
	EmployeeID   uuid.UUID
	ProjectCode  *string
	BusinessDate time.Time
	Status       string
	FirstIn      *time.Time
	LastOut      *time.Time
	WorkedMin    int
	LateMin      int
	EmpCode      string
	EmployeeName string

	// Provenance and verification (zero values mean an ordinary punch-derived day).
	Source           string
	VerifiedBy       *uuid.UUID
	VerifiedAt       *time.Time
	VerificationNote string
	ClientReference  string

	ApprovedOTMin int // worked inside an approved overtime slot
}

// ManualDay is a day written by someone other than the employee's own punches.
type ManualDay struct {
	CompanyID       uuid.UUID
	EmployeeID      uuid.UUID
	BusinessDate    time.Time
	Status          string // PRESENT | HALF_DAY | ABSENT | WEEK_OFF
	In, Out         *time.Time
	Source          string // SUPERVISOR_ENTRY | CLIENT_IMPORT | ADMIN_OVERRIDE
	Reason          string // mandatory audit note
	ClientReference string
	ActorID         uuid.UUID
}

// DailyHistoryEntry is one append-only record of a manual add/update/verify/override.
type DailyHistoryEntry struct {
	ID              uuid.UUID
	CompanyID       uuid.UUID
	EmployeeID      uuid.UUID
	BusinessDate    time.Time
	Action          string // ADD | UPDATE | VERIFY | OVERRIDE | IMPORT
	OldStatus       string // "" when the day had no row
	NewStatus       string
	OldSource       string
	NewSource       string
	OldFirstIn      *time.Time
	OldLastOut      *time.Time
	NewFirstIn      *time.Time
	NewLastOut      *time.Time
	Reason          string
	ClientReference string
	ActorID         uuid.UUID
	CreatedAt       time.Time
}

// AutoAbsentEntry is a row of the auto-absent log.
type AutoAbsentEntry struct {
	EmployeeID       uuid.UUID
	EmpCode          string
	EmployeeName     string
	SessionID        uuid.UUID
	BusinessDate     time.Time
	CheckInAt        time.Time
	DeadlineAt       time.Time
	MarkedAt         time.Time
	CorrectedAt      *time.Time
	CorrectionReason *string
}

// Regularization is a request to correct a day's attendance.
type Regularization struct {
	ID           uuid.UUID
	EmployeeID   uuid.UUID
	EmpCode      string
	EmployeeName string
	BusinessDate time.Time
	ReqIn        time.Time
	ReqOut       time.Time
	Reason       string
	Status       string
	DecidedAt    *time.Time
	Remarks      *string
	CreatedAt    time.Time
}

// NewRegularization is the data of a filed request.
type NewRegularization struct {
	CompanyID    uuid.UUID
	EmployeeID   uuid.UUID
	BusinessDate time.Time
	ReqIn        time.Time
	ReqOut       time.Time
	Reason       string
}

// RegularizedSession is the session an approved request creates.
type RegularizedSession struct {
	CompanyID    uuid.UUID
	EmployeeID   uuid.UUID
	BusinessDate time.Time
	ShiftID      *uuid.UUID
	In, Out      time.Time
	WorkedMin    int
}

// RegFilter narrows the regularization list.
type RegFilter struct {
	Status          string
	EmployeeID      *uuid.UUID
	ScopeSupervisor *uuid.UUID
}

// TeamFilter narrows the team daily report.
type TeamFilter struct {
	From, To        time.Time
	ScopeSupervisor *uuid.UUID
	EmployeeID      *uuid.UUID
	ProjectID       *uuid.UUID
}

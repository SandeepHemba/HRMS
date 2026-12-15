// Package attnotify is the configurable attendance reminder and report engine (contract 3.3). Admins switch each
// notification type on or off, choose when it goes out and to whom; a worker evaluates the rules, respecting each
// employee's shift, weekly offs, holidays and leave, writes one delivery-log row per recipient (de-duplicated per cycle)
// and queues the e-mail through the outbox. The platform notifier mails it and settles the log row.
package attnotify

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/SandeepHemba/HRMS/shared/domain"
)

// Type names one kind of notification.
type Type string

const (
	CheckinReminder   Type = "CHECKIN_REMINDER"        // not checked in some minutes after the shift started
	CheckoutReminder  Type = "CHECKOUT_REMINDER"       // still checked in some minutes after the shift ended
	MissingPunch      Type = "MISSING_PUNCH"           // an open session long after the shift ended: the check-out is missing
	LateArrival       Type = "LATE_ARRIVAL"            // checked in after the grace period
	Absent            Type = "ABSENT"                  // no attendance at all on a working day
	RegReminder       Type = "REGULARIZATION_REMINDER" // recent auto-absent days nobody has asked to regularize
	PendingApproval   Type = "PENDING_APPROVAL"        // regularizations waiting for a decision
	SupervisorSummary Type = "SUPERVISOR_SUMMARY"      // team attendance summary
	AdminDaily        Type = "ADMIN_DAILY_REPORT"      // company attendance report
	AdminMonthly      Type = "ADMIN_MONTHLY_REPORT"    // company attendance report for the previous month
)

// Roles a notification can be addressed to.
const (
	RoleEmployee   = "EMPLOYEE"
	RoleSupervisor = "SUPERVISOR"
	RoleAdmin      = "ADMIN"
)

// Frequencies.
const (
	Daily   = "DAILY"
	Weekly  = "WEEKLY"
	Monthly = "MONTHLY"
)

// Timing says what a rule's schedule fields mean.
const (
	TimingShiftStart = "SHIFT_START" // offset_min after the employee's shift start
	TimingShiftEnd   = "SHIFT_END"   // offset_min after the employee's shift end
	TimingCheckIn    = "CHECK_IN"    // as soon as the event is seen
	TimingClock      = "CLOCK"       // send_minute on the company clock, on the chosen days
)

// Rule is one company's setting for one type.
type Rule struct {
	Type       Type      `json:"type"`
	Enabled    bool      `json:"enabled"`
	Frequency  string    `json:"frequency"`
	SendMinute int       `json:"send_minute"` // minutes after midnight, company time zone
	OffsetMin  int       `json:"offset_min"`
	WeekDay    int       `json:"week_day"`  // 0 = Sunday
	MonthDay   int       `json:"month_day"` // 1..28
	Recipients []string  `json:"recipients"`
	UpdatedAt  time.Time `json:"updated_at"`
	IsDefault  bool      `json:"is_default"`
}

// Meta describes a type to the settings screen and carries its default rule.
type Meta struct {
	Type        Type     `json:"type"`
	Label       string   `json:"label"`
	Description string   `json:"description"`
	Timing      string   `json:"timing"`
	Frequencies []string `json:"frequencies"`
	Roles       []string `json:"roles"` // who it may be sent to
	Default     Rule     `json:"-"`
}

func rule(t Type, enabled bool, freq string, minute, offset int, recipients ...string) Rule {
	return Rule{Type: t, Enabled: enabled, Frequency: freq, SendMinute: minute, OffsetMin: offset, WeekDay: 1, MonthDay: 1, Recipients: recipients, IsDefault: true}
}

// Catalog lists every type in display order. Everything but late-arrival alerts, which exist today, starts off.
func Catalog() []Meta {
	all := []string{RoleEmployee, RoleSupervisor, RoleAdmin}
	return []Meta{
		{CheckinReminder, "Check-in reminder", "Tells an employee who has not checked in yet, a set number of minutes after their shift starts. Skipped on weekly offs, holidays and approved leave.",
			TimingShiftStart, []string{Daily}, all, rule(CheckinReminder, false, Daily, 0, 15, RoleEmployee)},
		{CheckoutReminder, "Check-out reminder", "Tells an employee who is still checked in a set number of minutes after their shift ends, before the 24-hour auto-absent deadline.",
			TimingShiftEnd, []string{Daily}, all, rule(CheckoutReminder, false, Daily, 0, 15, RoleEmployee)},
		{MissingPunch, "Missing punch alert", "Warns when someone is still checked in long after their shift ended, so the missing check-out can be fixed in time.",
			TimingShiftEnd, []string{Daily}, all, rule(MissingPunch, false, Daily, 0, 120, RoleSupervisor)},
		{LateArrival, "Late arrival", "Tells the chosen people when an employee checks in after the grace period.",
			TimingCheckIn, []string{Daily}, all, rule(LateArrival, true, Daily, 0, 0, RoleEmployee, RoleSupervisor)},
		{Absent, "Absent", "Tells the chosen people when an employee has no attendance on a working day, a set number of minutes after their shift ends.",
			TimingShiftEnd, []string{Daily}, all, rule(Absent, false, Daily, 0, 60, RoleEmployee, RoleSupervisor)},
		{RegReminder, "Regularization reminder", "Reminds employees (or their supervisors) of auto-absent days in the last 7 days that have no regularization request.",
			TimingClock, []string{Daily, Weekly}, all, rule(RegReminder, false, Daily, 600, 0, RoleEmployee)},
		{PendingApproval, "Pending approval alert", "One message listing regularization requests still waiting for a decision, to each supervisor and/or the admins.",
			TimingClock, []string{Daily, Weekly}, []string{RoleSupervisor, RoleAdmin}, rule(PendingApproval, false, Daily, 600, 0, RoleSupervisor)},
		{SupervisorSummary, "Supervisor team summary", "Each supervisor's team attendance: present, half day, absent, late, on leave and no record. Weekly covers the last 7 days.",
			TimingClock, []string{Daily, Weekly}, []string{RoleSupervisor}, rule(SupervisorSummary, false, Daily, 1080, 0, RoleSupervisor)},
		{AdminDaily, "Admin attendance report", "Company-wide attendance totals with a line per team. Weekly covers the last 7 days.",
			TimingClock, []string{Daily, Weekly}, []string{RoleAdmin}, rule(AdminDaily, false, Daily, 1140, 0, RoleAdmin)},
		{AdminMonthly, "Admin monthly report", "Company-wide attendance totals for the previous month, sent on the chosen day.",
			TimingClock, []string{Monthly}, []string{RoleAdmin}, rule(AdminMonthly, false, Monthly, 540, 0, RoleAdmin)},
	}
}

// MetaOf returns the catalogue entry of a type.
func MetaOf(t Type) (Meta, bool) {
	for _, m := range Catalog() {
		if m.Type == t {
			return m, true
		}
	}
	return Meta{}, false
}

// Company is what the engine needs to know about a tenant.
type Company struct {
	ID       uuid.UUID
	Timezone string
}

// EmpDay is one employee's situation on one date, as the evaluator sees it.
type EmpDay struct {
	EmployeeID      uuid.UUID
	EmpCode         string
	Name            string
	Email           string // the employee's own address ("" if none)
	SupervisorID    *uuid.UUID
	SupervisorEmail string
	ShiftStartMin   int
	ShiftEndMin     int
	Overnight       bool
	WeeklyOff       bool
	Holiday         bool
	OnLeave         bool
	HasSession      bool
	OpenSession     bool
	LateMin         int
	DailyStatus     string // att_daily.status, "" when none
}

// Working reports whether the date is an ordinary working day for the employee.
func (d EmpDay) Working() bool { return !d.WeeklyOff && !d.Holiday && !d.OnLeave }

// Gap is an auto-absent day nobody has asked to regularize.
type Gap struct {
	EmployeeID      uuid.UUID
	Name, EmpCode   string
	Email           string
	SupervisorEmail string
	Date            time.Time
}

// PendingReg is a regularization request waiting for a decision.
type PendingReg struct {
	EmployeeID      uuid.UUID
	Name, EmpCode   string
	SupervisorEmail string
	Date            time.Time
	CreatedAt       time.Time
}

// ReportRow counts one employee's days in a period.
type ReportRow struct {
	EmployeeID                                                uuid.UUID
	Name, EmpCode                                             string
	SupervisorID                                              *uuid.UUID
	SupervisorName, SupervisorEmail                           string
	WorkDays, Present, HalfDay, Absent, Late, Leave, NoRecord int
}

// LogEntry is a delivery-log row to insert.
type LogEntry struct {
	CompanyID  uuid.UUID
	Type       Type
	Trigger    string
	Email      string
	Role       string
	EmployeeID *uuid.UUID
	Date       *time.Time
	Subject    string
	Status     string
	Error      string
	DedupeKey  string
}

// LogRow is a delivery-log row as listed.
type LogRow struct {
	ID           uuid.UUID  `json:"id"`
	Type         string     `json:"notification_type"`
	Trigger      string     `json:"trigger_event"`
	Email        string     `json:"recipient_email"`
	Role         string     `json:"recipient_role"`
	EmployeeID   *uuid.UUID `json:"employee_id"`
	EmployeeName string     `json:"employee_name"`
	EmpCode      string     `json:"emp_code"`
	Date         *string    `json:"attendance_date"`
	Channel      string     `json:"channel"`
	Subject      string     `json:"subject"`
	Status       string     `json:"status"`
	Error        string     `json:"error_message"`
	SentAt       *time.Time `json:"sent_at"`
	CreatedAt    time.Time  `json:"created_at"`
}

// LogFilter narrows the delivery log.
type LogFilter struct {
	From, To *time.Time // attendance_date or, with none, created date, inclusive
	Type     string
	Status   string
	Query    string // employee name/code or recipient address
	Limit    int
	Offset   int
}

// Tx is the persistence the engine and the settings API use inside one transaction.
type Tx interface {
	Company(ctx context.Context, id uuid.UUID) (Company, error)
	Rules(ctx context.Context, companyID uuid.UUID) ([]Rule, error)
	SaveRule(ctx context.Context, companyID uuid.UUID, r Rule, by uuid.UUID) error
	DayFacts(ctx context.Context, companyID uuid.UUID, date time.Time) ([]EmpDay, error)
	RegGaps(ctx context.Context, companyID uuid.UUID, from, to time.Time) ([]Gap, error)
	PendingRegs(ctx context.Context, companyID uuid.UUID) ([]PendingReg, error)
	Report(ctx context.Context, companyID uuid.UUID, from, to time.Time) ([]ReportRow, error)
	AdminEmails(ctx context.Context, companyID uuid.UUID) ([]string, error)
	// InsertLog adds a row unless the dedupe key exists; created reports whether it did.
	InsertLog(ctx context.Context, e LogEntry) (id uuid.UUID, created bool, err error)
	Logs(ctx context.Context, companyID uuid.UUID, f LogFilter) ([]LogRow, int, error)
	Publish(ctx context.Context, companyID uuid.UUID, subject string, payload any) error
	Audit(ctx context.Context, e domain.AuditEntry) error
}

// Repo opens transactions. Companies and System are for the worker; Do is tenant-scoped.
type Repo interface {
	Companies(ctx context.Context) ([]Company, error)
	System(ctx context.Context, fn func(ctx context.Context, tx Tx) error) error
	Do(ctx context.Context, a domain.Actor, what string, fn func(ctx context.Context, tx Tx) error) error
}

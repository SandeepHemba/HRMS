// Package events defines NATS subjects and payloads shared by API and worker.
package events

import "github.com/google/uuid"

const (
	SubjectCompanySubmitted = "hrms.company.submitted"
	SubjectCompanyApproved  = "hrms.company.approved"
	SubjectCompanyRejected  = "hrms.company.rejected"
	// ConsumerFilter selects every company lifecycle event.
	ConsumerFilter = "hrms.company.*"
)

// CompanyEvent is the payload of all hrms.company.* subjects. It deliberately
// carries only what the notifier needs (no PAN, no GST certificate location).
type CompanyEvent struct {
	CompanyID    uuid.UUID `json:"company_id"`
	CompanyCode  string    `json:"company_code"`
	LegalName    string    `json:"legal_name"`
	GSTIN        string    `json:"gstin"`
	AdminName    string    `json:"admin_name"`
	AdminEmail   string    `json:"admin_email"`
	ContactEmail string    `json:"contact_email"`
	Reason       string    `json:"reason,omitempty"`
}

const (
	SubjectAttLate         = "hrms.attendance.late"
	SubjectAttReminder     = "hrms.attendance.checkout_reminder"
	SubjectAttAutoAbsent   = "hrms.attendance.auto_absent"
	SubjectAttRegRequested = "hrms.attendance.reg_requested"
	SubjectAttRegDecided   = "hrms.attendance.reg_decided"
	SubjectAttVerified     = "hrms.attendance.verified"   // a supervisor verified a day
	SubjectAttOverridden   = "hrms.attendance.overridden" // a supervisor, client file or admin added or changed a day
	// SubjectAttNotice carries one scheduled reminder or report from the attendance notification engine; the notifier
	// mails it and records the outcome in attendance_notification_logs.
	SubjectAttNotice = "hrms.attendance.notice"
	// AttendanceFilter selects every attendance event.
	AttendanceFilter = "hrms.attendance.*"
)

// AttendanceEvent is the payload of all hrms.attendance.* subjects. To is resolved
// when the event is raised (employee, supervisor, admins per the D12 matrix).
type AttendanceEvent struct {
	CompanyID    uuid.UUID `json:"company_id"`
	EmployeeID   uuid.UUID `json:"employee_id"`
	EmpCode      string    `json:"emp_code"`
	EmployeeName string    `json:"employee_name"`
	BusinessDate string    `json:"business_date"`
	CheckInAt    string    `json:"check_in_at,omitempty"`
	DeadlineAt   string    `json:"deadline_at,omitempty"`
	LateMin      int       `json:"late_min,omitempty"`
	Decision     string    `json:"decision,omitempty"` // APPROVED | REJECTED
	Remarks      string    `json:"remarks,omitempty"`
	Reason       string    `json:"reason,omitempty"`
	To           []string  `json:"to"`
}

// AttendanceNotice is the payload of SubjectAttNotice: a finished message for one recipient plus the delivery-log row to update.
type AttendanceNotice struct {
	CompanyID uuid.UUID `json:"company_id"`
	LogID     uuid.UUID `json:"log_id"`
	To        []string  `json:"to"`
	Subject   string    `json:"subject"`
	Body      string    `json:"body"`
}

const (
	SubjectLeaveRequested = "hrms.leave.requested"
	SubjectLeaveDecided   = "hrms.leave.decided"
	// LeaveFilter selects every leave event.
	LeaveFilter = "hrms.leave.*"
)

// LeaveEvent is the payload of hrms.leave.* subjects.
type LeaveEvent struct {
	CompanyID    uuid.UUID `json:"company_id"`
	EmployeeID   uuid.UUID `json:"employee_id"`
	EmpCode      string    `json:"emp_code"`
	EmployeeName string    `json:"employee_name"`
	LeaveType    string    `json:"leave_type"`
	FromDate     string    `json:"from_date"`
	ToDate       string    `json:"to_date"`
	Days         float64   `json:"days"`
	Reason       string    `json:"reason,omitempty"`
	Decision     string    `json:"decision,omitempty"` // APPROVED | REJECTED | CANCELLED
	Remarks      string    `json:"remarks,omitempty"`
	To           []string  `json:"to"`
}

const (
	SubjectPayslipReady = "hrms.payroll.payslip_ready"
	// PayrollFilter selects every payroll event.
	PayrollFilter = "hrms.payroll.*"
)

// Missed-salary (retroactive attendance) adjustments. These deliberately sit outside hrms.payroll.* so the
// payslip notifier, which owns that filter, never sees them.
const (
	SubjectRetroQueued  = "hrms.retropay.queued"  // queued for the next regular run
	SubjectRetroApplied = "hrms.retropay.applied" // included in a regular run
	SubjectRetroPaid    = "hrms.retropay.paid"    // paid, in a regular run or off-cycle
)

// RetroPayEvent is the payload of hrms.retropay.* subjects.
type RetroPayEvent struct {
	CompanyID    uuid.UUID  `json:"company_id"`
	AdjustmentID uuid.UUID  `json:"adjustment_id"`
	EmployeeID   uuid.UUID  `json:"employee_id"`
	SourceMonth  int        `json:"source_month"`
	SourceYear   int        `json:"source_year"`
	GrossPaise   int64      `json:"gross_paise"`
	NetPaise     int64      `json:"net_paise"`
	RunID        *uuid.UUID `json:"run_id,omitempty"`
	Disbursement string     `json:"disbursement,omitempty"` // NEXT_RUN | OFF_CYCLE
	PaymentRef   string     `json:"payment_reference,omitempty"`
}

// PayslipEvent is the payload of hrms.payroll.* subjects: one per employee when a run is locked.
type PayslipEvent struct {
	CompanyID    uuid.UUID `json:"company_id"`
	EmployeeID   uuid.UUID `json:"employee_id"`
	EmpCode      string    `json:"emp_code"`
	EmployeeName string    `json:"employee_name"`
	Month        int       `json:"month"`
	Year         int       `json:"year"`
	NetPaise     int64     `json:"net_paise"`
	CompanyName  string    `json:"company_name"`
	To           []string  `json:"to"`
}

const (
	SubjectPasswordReset = "hrms.auth.password_reset"
	// AuthFilter selects every authentication event.
	AuthFilter = "hrms.auth.*"
)

// PasswordResetEvent carries a one-time reset code to the notifier. It is delivered through the
// outbox, so the code lives in the outbox row only until the published row is purged.
type PasswordResetEvent struct {
	To         string `json:"to"`
	Name       string `json:"name"`
	OTP        string `json:"otp"`
	TTLMinutes int    `json:"ttl_minutes"`
}

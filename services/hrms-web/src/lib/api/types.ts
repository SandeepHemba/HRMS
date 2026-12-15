// Wire types for the HRMS REST API (mirrors the Go view structs).

export type Role = 'PLATFORM_ADMIN' | 'COMPANY_ADMIN' | 'SUPERVISOR' | 'EMPLOYEE'

export interface UserView {
  id: string
  company_id?: string
  role: Role
  full_name: string
  email?: string
  mobile?: string
  employee_code?: string
  totp_enabled: boolean
  must_change_password: boolean
}

export interface Session {
  access_token: string
  access_expires_at: string
  refresh_token: string
  refresh_expires_at: string
  totp_setup_required: boolean
  password_change_required: boolean
  user: UserView
}

export interface LoginInput {
  company_code?: string
  identifier: string
  password: string
  totp_code?: string
}

export interface TotpSetup { secret: string; otpauth_url: string }

export interface Items<T> { items: T[] }

// ---- onboarding / platform ----
export interface GstInfo { gstin: string; pan: string; state_code: string; state_name: string }
export interface Step1Result { onboarding_token: string; expires_at: string; company_code: string; gst: GstInfo }
export interface Step2Result { company_id: string; company_code: string; status: string; message: string }
export type CompanyStatus = 'DRAFT' | 'PENDING_APPROVAL' | 'ACTIVE' | 'REJECTED' | 'SUSPENDED'
export interface CompanyView {
  id: string; code: string; legal_name: string; trade_name: string; gstin: string; pan_masked: string
  state_code: string; state_name: string; registered_address: string; city: string; pincode: string
  contact_email: string; contact_mobile: string; status: CompanyStatus; has_gst_certificate: boolean
  submitted_at?: string; decided_at?: string; rejection_reason?: string; created_at: string
}
export interface PresignedFile { url: string; expires_at: string }

// ---- org masters ----
export interface Department { id: string; code: string; name: string; parent_id?: string; active: boolean }
export interface Designation { id: string; code: string; name: string; id_prefix: string; active: boolean }
export interface Location { id: string; code: string; name: string; address: string; capture_gps: boolean; active: boolean }
export type ProjectStatus = 'PLANNED' | 'ACTIVE' | 'ON_HOLD' | 'COMPLETED'
export interface Project {
  id: string; code: string; name: string; client_name: string; location_id?: string; location?: string
  start_date?: string; end_date?: string; status: ProjectStatus; employee_count: number
}
export interface Shift {
  id: string; code: string; name: string; start_time: string; end_time: string; is_overnight: boolean
  grace_in_min: number; half_day_min: number; full_day_min: number; weekly_off: number[]; active: boolean
}

// ---- employees ----
export type EmployeeStatus = 'ACTIVE' | 'ON_NOTICE' | 'SUSPENDED' | 'EXITED'
export interface Employee {
  id: string; user_id: string; emp_code: string; first_name: string; last_name: string
  gender?: string; dob?: string; email?: string; mobile?: string; role: Role
  department_id?: string; department?: string; designation_id: string; designation?: string
  location_id?: string; location?: string; project_id?: string; project_code?: string; project?: string; shift_id?: string; shift?: string
  supervisor_id?: string; supervisor_code?: string; supervisor_name?: string
  doj: string; doj_locked?: boolean; status: EmployeeStatus; exit_date?: string; exit_reason?: string; account_status: string; created_at: string
}
export type MovementType = 'TRANSFER' | 'PROMOTION' | 'TRANSFER_AND_PROMOTION'
export interface MovementChange { from: string | null; to: string | null }
export interface Movement {
  id: string; type: MovementType; effective_date: string; remarks: string; source: 'ACTION' | 'PROFILE_UPDATE'; approved_by: string; created_at: string
  department?: MovementChange; designation?: MovementChange; location?: MovementChange; project?: MovementChange; supervisor?: MovementChange
}
export interface MovementInput {
  effective_date: string; remarks: string
  department_id?: string; designation_id?: string; location_id?: string; project_id?: string; supervisor_id?: string
}
export interface EmployeeCreated extends Employee { temporary_password: string }
export interface EmployeePage { items: Employee[]; total: number; page: number; page_size: number }
export interface EmployeeInput {
  first_name: string; last_name?: string; gender?: string; dob?: string; email?: string; mobile?: string
  department_id?: string | null; designation_id: string; location_id?: string | null; project_id?: string | null; shift_id?: string | null
  supervisor_id?: string | null; doj?: string; role?: 'EMPLOYEE' | 'SUPERVISOR'
}

// ---- attendance ----
export interface AttSession {
  id: string; business_date: string; state: string; check_in_at: string; check_out_at?: string
  deadline_at: string; late_min: number; worked_min: number
}
export interface Today {
  state: 'CHECKED_IN' | 'NOT_CHECKED_IN'; business_date: string; open_session?: AttSession; sessions: AttSession[]
}
export interface DayRow {
  employee_id: string; emp_code?: string; employee_name?: string; project_code?: string; business_date: string
  status: string; first_in?: string; last_out?: string; worked_min: number; late_min: number
  /** Payable overtime: time worked inside an approved slot. */
  approved_ot_minutes?: number
  /** Provenance of a manual / imported day; absent for punch-derived days. */
  source?: AttendanceSource; verified_by?: string; verified_at?: string; verification_note?: string; client_reference?: string
}
export type AttendanceSource = 'EMPLOYEE_PUNCH' | 'SUPERVISOR_ENTRY' | 'CLIENT_IMPORT' | 'ADMIN_OVERRIDE'
export type EntryStatus = 'PRESENT' | 'HALF_DAY' | 'ABSENT' | 'WEEK_OFF'
export interface OtSlot { id: string; employee_id: string; emp_code: string; employee_name: string; date: string; starts_at: string; ends_at: string; max_approved_minutes: number; approved_ot_minutes: number; reason: string; status: string }
export interface OtSlotInput { employee_id: string; date: string; start_time: string; end_time: string; max_approved_minutes: number | null; reason: string }
export interface ClosedPeriod { month: number; year: number; status: string }
export type SettleChoice = 'NEXT_RUN' | 'OFF_CYCLE'
export type SettleOutcome = 'QUEUED' | 'OFF_CYCLE' | 'RECOVERY_QUEUED' | 'NO_PAY_CHANGE' | 'NEEDS_REVIEW'
export interface EntryInput { employee_id: string; business_date: string; status: EntryStatus; in_time?: string | null; out_time?: string | null; reason: string; client_reference?: string }
export interface EntryResult { action: 'ADD' | 'UPDATE' | 'VERIFY'; day: DayRow }
export interface ImportRow { row: number; employee_id: string; name?: string; date: string; status: string; state: 'OK' | 'ERROR'; action?: 'ADD' | 'UPDATE' | 'UNCHANGED'; applied: boolean; errors?: Record<string, string> }
export interface ImportResult { mode: 'preview' | 'commit'; total: number; valid: number; invalid: number; added: number; updated: number; unchanged: number; rows: ImportRow[] }
export interface AutoAbsent {
  employee_id: string; emp_code: string; employee_name: string; session_id: string; business_date: string
  check_in_at: string; deadline_at: string; marked_at: string; corrected_at?: string; correction_reason?: string
}
export type DecisionStatus = 'PENDING' | 'APPROVED' | 'REJECTED' | 'CANCELLED'
export interface Regularization {
  id: string; employee_id: string; emp_code?: string; employee_name?: string; business_date: string
  req_in: string; req_out: string; reason: string; status: DecisionStatus; decided_at?: string; remarks?: string; created_at: string
}

// ---- leave ----
export interface LeaveType {
  id: string; code: string; name: string; paid: boolean; tracked: boolean; accrual: 'YEARLY' | 'MONTHLY' | 'NONE'
  annual_days: number; carry_forward_max: number; half_day_allowed: boolean; gender?: string
  max_consecutive_days?: number; count_weekly_offs: boolean; active: boolean
}
export interface LeaveTypeInput {
  code: string; name: string; paid: boolean; tracked: boolean; accrual: LeaveType['accrual']; annual_days: number; carry_forward_max: number
  half_day_allowed: boolean; gender?: string; max_consecutive_days?: number; count_weekly_offs: boolean; active: boolean
}
export interface Holiday { id: string; date: string; name: string; kind: 'PUBLIC' | 'OPTIONAL'; location_id?: string; location?: string }
export interface LeaveApplication {
  id: string; employee_id: string; emp_code?: string; employee_name?: string; leave_type_id: string; leave_type?: string
  from_date: string; to_date: string; half_day: string; days: number; reason: string; status: DecisionStatus
  decided_at?: string; remarks?: string; created_at: string
  applied_by?: string; decided_by?: string
}
export interface Notice { id: string; kind: string; title: string; body: string; link: string; read_at?: string; created_at: string }
export interface Inbox { items: Notice[]; unread: number }
export interface LeavePreview { leave_type: string; days: number; dates: string[]; tracked: boolean; balance?: number; remaining?: number }
export interface LeaveBalance {
  leave_type_id: string; code: string; name: string; paid: boolean; tracked: boolean
  balance: number; pending_days: number; taken_days: number
}

// ---- errors ----
export interface ApiErrorBody { error: { code: string; message: string; details?: Record<string, string>; request_id?: string } }

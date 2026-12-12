import { http } from './client'
import type { PresignedFile } from './types'

const A = '/admin/people'
const M = '/people'
const T = '/people/team'
const F = '/admin/fnf'
const big = { page_size: 100 }

// ---- performance ----
export type CycleStatus = 'DRAFT' | 'ACTIVE' | 'CLOSED'
export interface Cycle {
  id: string; name: string; period_start: string; period_end: string; self_review_deadline: string; manager_review_deadline: string
  status: CycleStatus; reviews: number; completed: number
}
export interface CycleInput { name: string; period_start: string; period_end: string; self_review_deadline: string; manager_review_deadline: string }
export interface Goal {
  id: string; cycle_id: string; employee_id: string; title: string; description: string; target_metric: string
  weightage_pct: number; progress_pct: number; status: 'IN_PROGRESS' | 'COMPLETED' | 'CANCELLED'
}
export interface GoalInput { cycle_id: string; employee_id: string; title: string; description: string; target_metric: string; weightage_pct: number }
export interface Review {
  id: string; cycle_id: string; cycle_name: string; employee_id: string; emp_code: string; employee_name: string; reviewer_id: string | null
  self_rating: number | null; self_comments: string; manager_rating: number | null; manager_comments: string; final_rating: number | null
  status: 'PENDING_SELF' | 'PENDING_MANAGER' | 'COMPLETED'; submitted_at: string | null; reviewed_at: string | null
  goals?: Goal[]; goal_score_pct?: number | null
}

// ---- insurance ----
export type PolicyType = 'GROUP_HEALTH' | 'GROUP_ACCIDENT' | 'TERM_LIFE' | 'CUSTOM'
export interface Policy {
  id: string; policy_number: string; provider_name: string; policy_type: PolicyType; sum_insured_paise: number
  employee_premium_paise: number; employer_premium_paise: number; valid_from: string; valid_to: string; is_active: boolean; enrolled: number
}
export interface PolicyInput {
  policy_number: string; provider_name: string; policy_type: string; sum_insured_paise: number; employee_premium_paise: number
  employer_premium_paise: number; valid_from: string; valid_to: string; is_active?: boolean
}
export interface Dependent { name: string; relation: string; dob?: string }
export interface Enrollment {
  id: string; policy_id: string; policy_number: string; provider_name: string; policy_type: PolicyType; sum_insured_paise: number
  employee_premium_paise: number; valid_from: string; valid_to: string; employee_id: string; emp_code: string; employee_name: string
  member_card_number: string; nominee_name: string; nominee_relation: string; dependents: Dependent[]; status: 'ACTIVE' | 'EXPIRED' | 'CANCELLED'; enrolled_at: string
}

// ---- announcements, tickets, documents ----
export interface Announcement {
  id: string; title: string; body: string; priority: 'NORMAL' | 'URGENT'; target_department_id: string | null; target_department?: string
  published_at: string; expires_at: string | null; is_active: boolean
}
export interface AnnouncementInput { title: string; body: string; priority: string; target_department_id?: string | null; expires_at?: string | null }
export type TicketStatus = 'OPEN' | 'IN_PROGRESS' | 'RESOLVED' | 'CLOSED'
export interface TicketMessage { id: string; author_role: string; message: string; created_at: string }
export interface Ticket {
  id: string; ticket_number: string; employee_id: string; employee_name: string; emp_code: string; category: string; subject: string; description: string
  priority: 'LOW' | 'NORMAL' | 'HIGH'; status: TicketStatus; assigned_to: string | null; has_attachment: boolean; created_at: string; updated_at: string
  messages?: TicketMessage[]
}
export const TICKET_CATEGORIES = ['PAYROLL', 'ATTENDANCE', 'LEAVE', 'UNIFORM', 'DOCUMENTS', 'OTHER']
export const DOC_TYPES = ['PAN', 'GOV_ID', 'DRIVING_LICENCE', 'OFFER_LETTER', 'APPOINTMENT_LETTER', 'EXPERIENCE_LETTER', 'OTHER']
export interface EmployeeDocument {
  id: string; employee_id: string; emp_code: string; employee_name: string; doc_type: string; title: string; content_type: string
  size_bytes: number; is_verified: boolean; verified_at: string | null; uploaded_by: string; created_at: string
}

// ---- full and final ----
export interface FnfBreakdown {
  leave: { code: string; name: string; balance_days: number; max_encashable_days: number; encashed_days: number; amount_paise: number }[]
  loans: { id: string; head: string; outstanding_paise: number; salary_advance?: boolean; interest_waived_paise?: number }[]
  advances: { label: string; amount_paise: number }[]
  uniform: { label: string; amount_paise: number }[]
}
export interface Fnf {
  id: string; employee_id: string; emp_code: string; employee_name: string; designation: string; doj: string; status: 'DRAFT' | 'APPROVED' | 'SETTLED'
  last_working_day: string; exit_reason: string; encashment_basis: 'BASIC_26' | 'GROSS_30'; monthly_gross_paise: number; monthly_basic_da_paise: number
  required_notice_days: number; notice_served_days: number; notice_shortfall_days: number; notice_recovery_paise: number
  completed_years: number; gratuity_eligible: boolean; gratuity_paise: number; leave_encashment_days: number; leave_encashment_paise: number
  loan_recovery_paise: number; advance_recovery_paise: number; uniform_recovery_paise: number
  manual_adjustment_paise: number; manual_adjustment_reason: string; total_earnings_paise: number; total_recoveries_paise: number; net_payable_paise: number
  breakdown: FnfBreakdown; approved_at: string | null; settled_at: string | null; has_pdf: boolean; created_at: string
}
export interface FnfInput {
  employee_id: string; last_working_day: string; exit_reason: string; notice_served_days?: number; encashment_basis?: string
  manual_adjustment_paise: number; manual_adjustment_reason: string
}
export interface NoticePolicy { designation_id: string; code: string; name: string; required_notice_days: number; is_default: boolean }
export interface EncashmentRule { leave_type_id: string; code: string; name: string; max_encashable_days: number }

const form = (file: File, fields: Record<string, string> = {}) => { const f = new FormData(); Object.entries(fields).forEach(([k, v]) => f.append(k, v)); f.append('file', file); return f }

export const peopleApi = {
  // performance — admin
  cycles: () => http.get<{ items: Cycle[] }>(`${A}/performance/cycles`, big),
  saveCycle: (id: string | undefined, b: CycleInput) => (id ? http.put<Cycle>(`${A}/performance/cycles/${id}`, b) : http.post<Cycle>(`${A}/performance/cycles`, b)),
  cycleAction: (id: string, a: 'activate' | 'close') => http.post<Cycle>(`${A}/performance/cycles/${id}/${a}`),
  overview: (id: string) => http.get<{ cycle: Cycle; items: Review[] }>(`${A}/performance/cycles/${id}/overview`, big),
  // performance — supervisor
  team: (cycle: string) => http.get<{ items: Review[] }>(`${T}/performance`, { cycle_id: cycle }),
  assignGoal: (b: GoalInput) => http.post<Goal>(`${T}/performance/goals`, b),
  updateTeamGoal: (id: string, b: { progress_pct?: number; status?: string }) => http.put<Goal>(`${T}/performance/goals/${id}`, b),
  score: (review: string, b: { manager_rating: number; manager_comments: string }) => http.post<Review>(`${T}/performance/reviews/${review}/score`, b),
  // performance — self
  myPerformance: () => http.get<{ items: Review[] }>(`${M}/performance`),
  myGoalProgress: (id: string, progress_pct: number) => http.put<Goal>(`${M}/performance/goals/${id}/progress`, { progress_pct }),
  selfReview: (cycle: string, b: { self_rating: number; self_comments: string }) => http.post<Review>(`${M}/performance/cycles/${cycle}/self-review`, b),

  // insurance
  policies: () => http.get<{ items: Policy[] }>(`${A}/insurance/policies`, big),
  savePolicy: (id: string | undefined, b: PolicyInput) => (id ? http.put<Policy>(`${A}/insurance/policies/${id}`, b) : http.post<Policy>(`${A}/insurance/policies`, b)),
  enrollments: (policy?: string) => http.get<{ items: Enrollment[] }>(`${A}/insurance/enrollments`, { ...big, policy_id: policy }),
  enroll: (b: { policy_id: string; employee_id: string; member_card_number?: string; nominee_name?: string; nominee_relation?: string }) => http.post<Enrollment>(`${A}/insurance/enrollments`, b),
  cancelEnrollment: (id: string) => http.post<Enrollment>(`${A}/insurance/enrollments/${id}/cancel`),
  myInsurance: () => http.get<{ items: Enrollment[] }>(`${M}/insurance`),
  saveNominee: (id: string, b: { nominee_name: string; nominee_relation: string; dependents: Dependent[] }) => http.put<Enrollment>(`${M}/insurance/${id}/nominee`, b),

  // announcements
  announcements: () => http.get<{ items: Announcement[] }>(`${A}/announcements`, big),
  saveAnnouncement: (id: string | undefined, b: AnnouncementInput) => (id ? http.put<Announcement>(`${A}/announcements/${id}`, b) : http.post<Announcement>(`${A}/announcements`, b)),
  withdrawAnnouncement: (id: string) => http.post<Announcement>(`${A}/announcements/${id}/withdraw`),
  feed: () => http.get<{ items: Announcement[] }>(`${M}/announcements`, big),

  // tickets
  tickets: (scope: 'admin' | 'mine', status?: string) => http.get<{ items: Ticket[] }>(scope === 'admin' ? `${A}/tickets` : `${M}/tickets`, { ...big, status }),
  ticket: (scope: 'admin' | 'mine', id: string) => http.get<Ticket>(`${scope === 'admin' ? A : M}/tickets/${id}`),
  createTicket: (b: { category: string; subject: string; description: string; priority: string }) => http.post<Ticket>(`${M}/tickets`, b),
  attachToTicket: (id: string, file: File) => http.upload<Ticket>(`${M}/tickets/${id}/attachment`, form(file)),
  ticketAttachment: (scope: 'admin' | 'mine', id: string) => http.get<PresignedFile>(`${scope === 'admin' ? A : M}/tickets/${id}/attachment`),
  reply: (scope: 'admin' | 'mine', id: string, message: string) => http.post<Ticket>(`${scope === 'admin' ? A : M}/tickets/${id}/messages`, { message }),
  updateTicket: (id: string, b: { status?: string; priority?: string }) => http.put<Ticket>(`${A}/tickets/${id}`, b),

  // documents
  documents: (scope: 'admin' | 'mine', q: { verified?: string; employee_id?: string } = {}) => http.get<{ items: EmployeeDocument[] }>(scope === 'admin' ? `${A}/documents` : `${M}/documents`, { ...big, ...q }),
  uploadDocument: (file: File, docType: string, title: string) => http.upload<EmployeeDocument>(`${M}/documents`, form(file, { doc_type: docType, title })),
  uploadForEmployee: (employee: string, file: File, docType: string, title: string) => http.upload<EmployeeDocument>(`${A}/employee-documents/${employee}`, form(file, { doc_type: docType, title })),
  documentUrl: (scope: 'admin' | 'mine', id: string) => http.get<PresignedFile>(`${scope === 'admin' ? A : M}/documents/${id}/url`),
  verifyDocument: (id: string, verify: boolean) => http.post<EmployeeDocument>(`${A}/documents/${id}/${verify ? 'verify' : 'unverify'}`),
  deleteDocument: (id: string) => http.del<void>(`${M}/documents/${id}`),

  // full and final
  fnfList: (status?: string) => http.get<{ items: Fnf[] }>(F, { ...big, status }),
  fnf: (id: string) => http.get<Fnf>(`${F}/${id}`),
  fnfCreate: (b: FnfInput) => http.post<Fnf>(F, b),
  fnfRecalc: (id: string, b: FnfInput) => http.put<Fnf>(`${F}/${id}`, b),
  fnfApprove: (id: string) => http.post<Fnf>(`${F}/${id}/approve`),
  fnfSettle: (id: string) => http.post<Fnf>(`${F}/${id}/settle`),
  fnfPdf: (id: string) => http.get<PresignedFile>(`${F}/${id}/pdf`),
  noticePolicies: () => http.get<{ items: NoticePolicy[] }>(`${F}/notice-policies`),
  setNotice: (designation: string, days: number) => http.put<NoticePolicy>(`${F}/notice-policies/${designation}`, { required_notice_days: days }),
  encashmentRules: () => http.get<{ items: EncashmentRule[] }>(`${F}/encashment-rules`),
  setEncashment: (leaveType: string, days: number) => http.put<EncashmentRule>(`${F}/encashment-rules/${leaveType}`, { max_encashable_days: days }),
}

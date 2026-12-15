import { http } from './client'
import type { PresignedFile } from './types'

export type LoanStatus = 'PENDING_SUPERVISOR' | 'PENDING_ADMIN' | 'APPROVED' | 'DISBURSED' | 'CLOSED' | 'REJECTED'
export interface LoanHead {
  id: string; code: string; name: string; category: 'LOAN' | 'SALARY_ADVANCE'; max_amount_paise: number; max_tenure_months: number
  annual_interest_rate_bps: number; interest_method: 'FLAT' | 'REDUCING'; min_service_months: number; is_active: boolean
}
export interface LoanHeadInput {
  code?: string; name: string; category: string; max_amount_paise: number; max_tenure_months: number; annual_interest_rate_bps: number
  interest_method: string; min_service_months: number; is_active?: boolean
}
export interface Installment {
  installment_no: number; due_month: number; due_year: number; principal_component_paise: number; interest_component_paise: number
  emi_paise: number; paid_paise: number; status: 'PENDING' | 'DEDUCTED' | 'SKIPPED' | 'PREPAID'
}
export interface Loan {
  id: string; employee_id: string; emp_code: string; employee_name: string; head_id: string; head_code: string; head_name: string; category: string
  requested_paise: number; principal_paise: number; interest_rate_bps: number; interest_method: string; tenure_months: number; emi_amount_paise: number
  total_payable_paise: number; outstanding_paise: number; payoff_paise?: number; disbursement_date: string | null; start_deduction_month: number | null; start_deduction_year: number | null
  reason: string | null; status: LoanStatus; supervisor_notes: string | null; admin_notes: string | null; created_at: string; schedule?: Installment[]
}

export interface ExpenseHead {
  id: string; code: string; name: string; expense_type: ExpenseType; rate_per_km_paise: number; fixed_allowance_paise: number
  max_limit_paise: number; requires_receipt: boolean; is_active: boolean
}
export type ExpenseType = 'GENERAL_REIMBURSEMENT' | 'TRAVEL_ACTUAL' | 'TRAVEL_PER_KM' | 'TRAVEL_FIXED_ALLOWANCE' | 'FOOD' | 'MATERIAL_PURCHASE'
export interface ExpenseHeadInput {
  code?: string; name: string; expense_type: string; rate_per_km_paise: number; fixed_allowance_paise: number; max_limit_paise: number
  requires_receipt: boolean; is_active?: boolean
}
export type AdvanceStatus = 'PENDING_SUPERVISOR' | 'PENDING_ADMIN' | 'DISBURSED' | 'PARTIALLY_ADJUSTED' | 'SETTLED' | 'REJECTED'
export interface Advance {
  id: string; employee_id: string; emp_code: string; employee_name: string; program_name: string; purpose: string | null
  requested_paise: number; approved_paise: number; adjusted_paise: number; balance_paise: number; status: AdvanceStatus
  settlement_mode: string | null; payment_ref: string | null; supervisor_notes: string | null; admin_notes: string | null; created_at: string
}
export type ClaimStatus = string
export interface ClaimLine {
  id: string; expense_head_id: string; head_code: string; head_name: string; expense_type: ExpenseType; expense_date: string; description: string | null
  distance_km: number | null; claimed_paise: number; approved_paise: number; has_receipt: boolean; receipt_filename: string | null
}
export interface Claim {
  id: string; claim_no: number; employee_id: string; emp_code: string; employee_name: string; project_code?: string; title: string; program_advance_id: string | null
  program_name: string | null; status: ClaimStatus; total_claimed_paise: number; total_approved_paise: number; advance_adjusted_paise: number
  net_payable_paise: number; payment_ref: string | null; supervisor_notes: string | null; admin_notes: string | null; created_at: string; lines?: ClaimLine[]
}
export interface ClaimLineInput { expense_head_id: string; expense_date: string; description?: string; distance_km?: number; amount_paise?: number }

type Scope = 'admin' | 'team' | 'mine'
const P: Record<Scope, string> = { admin: '/admin/finance', team: '/finance/team', mine: '/finance' }

export const financeApi = {
  loanHeads: (scope: Scope = 'admin') => http.get<{ items: LoanHead[] }>(`${P[scope]}/loan-heads`),
  saveLoanHead: (id: string | undefined, b: LoanHeadInput) => (id ? http.put<LoanHead>(`${P.admin}/loan-heads/${id}`, b) : http.post<LoanHead>(`${P.admin}/loan-heads`, b)),
  expenseHeads: (scope: Scope = 'admin') => http.get<{ items: ExpenseHead[] }>(`${P[scope]}/expense-heads`),
  saveExpenseHead: (id: string | undefined, b: ExpenseHeadInput) => (id ? http.put<ExpenseHead>(`${P.admin}/expense-heads/${id}`, b) : http.post<ExpenseHead>(`${P.admin}/expense-heads`, b)),

  loans: (scope: 'admin' | 'team', status?: string) => http.get<{ items: Loan[] }>(`${P[scope]}/loans`, { status }),
  loan: (scope: Scope, id: string) => http.get<Loan>(scope === 'mine' ? `${P.mine}/my-loans/${id}` : `${P[scope]}/loans/${id}`),
  myLoans: () => http.get<{ items: Loan[] }>(`${P.mine}/my-loans`),
  applyLoan: (b: { head_id: string; principal_paise: number; tenure_months: number; reason?: string }) => http.post<Loan>(`${P.mine}/my-loans`, b),
  reviewLoan: (id: string, b: { approve: boolean; notes?: string }) => http.post<Loan>(`${P.team}/loans/${id}/review`, b),
  decideLoan: (id: string, b: { approve: boolean; principal_paise?: number; tenure_months?: number; notes?: string }) => http.post<Loan>(`${P.admin}/loans/${id}/decide`, b),
  disburse: (id: string, b: { disbursement_date?: string; start_deduction_month?: number; start_deduction_year?: number }) => http.post<Loan>(`${P.admin}/loans/${id}/disburse`, b),
  skip: (id: string, no: number, reason: string) => http.post<Loan>(`${P.admin}/loans/${id}/installments/${no}/skip`, { reason }),
  prepay: (id: string, b: { amount_paise?: number; foreclose?: boolean; note?: string }) => http.post<Loan>(`${P.admin}/loans/${id}/prepay`, b),

  advances: (scope: Scope, status?: string, project_id?: string) => http.get<{ items: Advance[] }>(scope === 'mine' ? `${P.mine}/my-advances` : `${P[scope]}/program-advances`, { status, project_id }),
  requestAdvance: (b: { program_name: string; purpose?: string; requested_paise: number }) => http.post<Advance>(`${P.mine}/my-advances`, b),
  reviewAdvance: (id: string, b: { approve: boolean; notes?: string }) => http.post<Advance>(`${P.team}/program-advances/${id}/review`, b),
  decideAdvance: (id: string, b: { approve: boolean; approved_paise?: number; payment_ref?: string; notes?: string }) => http.post<Advance>(`${P.admin}/program-advances/${id}/decide`, b),
  settleAdvance: (id: string, b: { mode: 'REFUND' | 'PAYROLL'; note?: string }) => http.post<Advance>(`${P.admin}/program-advances/${id}/settle`, b),

  claims: (scope: Scope, status?: string, project_id?: string) => http.get<{ items: Claim[] }>(scope === 'mine' ? `${P.mine}/my-claims` : `${P[scope]}/expense-claims`, { status, project_id }),
  claim: (scope: Scope, id: string) => http.get<Claim>(scope === 'mine' ? `${P.mine}/my-claims/${id}` : `${P[scope]}/expense-claims/${id}`),
  createClaim: (b: { title: string; program_advance_id?: string | null; lines: ClaimLineInput[] }) => http.post<Claim>(`${P.mine}/my-claims`, b),
  submitClaim: (id: string) => http.post<Claim>(`${P.mine}/my-claims/${id}/submit`, {}),
  uploadReceipt: (claim: string, line: string, file: File) => { const f = new FormData(); f.append('file', file); return http.upload<Claim>(`${P.mine}/my-claims/${claim}/lines/${line}/receipt`, f) },
  reviewClaim: (id: string, b: { approve: boolean; notes?: string; lines?: { id: string; approved_paise: number }[] }) => http.post<Claim>(`${P.team}/expense-claims/${id}/review`, b),
  decideClaim: (id: string, b: { approve: boolean; notes?: string; lines?: { id: string; approved_paise: number }[] }) => http.post<Claim>(`${P.admin}/expense-claims/${id}/decide`, b),
  reimburse: (id: string, payment_ref: string) => http.post<Claim>(`${P.admin}/expense-claims/${id}/reimburse`, { payment_ref }),
  receipt: (scope: Scope, line: string) => http.get<PresignedFile & { filename?: string }>(`${P[scope]}/receipts/${line}`),
}

/** Per-km claims are calculated by the server from the head's rate; this mirrors it for the live preview only. */
export const perKmAmount = (km: number, ratePaise: number) => Math.round(km * ratePaise)

import { sessionStore } from '@/lib/auth/session'
import { ApiError } from './errors'
import { http } from './client'

const BASE = `${(import.meta.env.VITE_API_BASE_URL as string | undefined)?.replace(/\/$/, '') ?? ''}/api/v1`

/** Authenticated file download: a plain link would not carry the bearer token. */
export async function downloadFile(path: string, query: Record<string, string | undefined>, fallbackName: string) {
  const q = new URLSearchParams()
  Object.entries(query).forEach(([k, v]) => { if (v) q.set(k, v) })
  const res = await fetch(`${BASE}${path}?${q}`, { headers: { Authorization: `Bearer ${sessionStore.access}` } })
  if (!res.ok) throw ApiError.from(res.status, await res.json().catch(() => undefined))
  const name = /filename="([^"]+)"/.exec(res.headers.get('Content-Disposition') ?? '')?.[1] ?? fallbackName
  const a = document.createElement('a')
  a.href = URL.createObjectURL(await res.blob())
  a.download = name
  a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 2000)
}

export type RunReport = 'epf-ecr' | 'esic' | 'pt-lwf' | 'register' | 'statutory' | 'tds-24q'
export type FileFormat = 'csv' | 'xlsx' | 'txt' | 'pdf'

export interface AnnualLine { code: string; name: string; type: string; amount_paise: number }
export interface AnnualMonth { pay_month: number; pay_year: number; paid_days: number; lop_days: number; gross_paise: number; total_deductions_paise: number; net_paise: number; tds_paise: number; lines: AnnualLine[] }
export interface AnnualHead { code: string; name: string; type: string }
export interface Form16 {
  regime: string; gross_salary_paise: number; taxable_gross_paise: number; projected_annual_gross_paise: number; taxable_income_paise: number
  tax_payable_paise: number; tds_deducted_paise: number; balance_tax_paise: number; months_covered: number; computed_after_month: string
}
export interface AnnualStatement {
  financial_year: string; emp_code: string; employee_name: string; designation: string; pan: string
  heads: AnnualHead[]; months: AnnualMonth[]; totals: AnnualMonth; head_totals_paise: Record<string, number>; form16_part_b: Form16
}

/** Financial years from the current one back `n` years, newest first: ["2026-27", "2025-26", ...]. */
export function financialYears(n = 4, now = new Date()): string[] {
  const start = now.getMonth() >= 3 ? now.getFullYear() : now.getFullYear() - 1
  return Array.from({ length: n }, (_, i) => `${start - i}-${String((start - i + 1) % 100).padStart(2, '0')}`)
}

export interface Approvals { leaves: number; regularizations: number; loans: number; advances: number; expenses: number; replacements: number; open_tickets: number; total: number }
export interface DashboardSummary {
  role: string; as_of: string
  headcount?: { active: number; on_notice: number; exited: number }
  team_size?: number
  attendance?: { present: number; half_day: number; late: number; absent: number; auto_absent: number; on_leave: number; not_checked_in: number; total_workforce: number }
  approvals?: Approvals
  payroll?: { month: number; year: number; status: string; employees: number; gross_paise: number; deductions_paise: number; net_paise: number }
  appraisal?: { cycle_id: string; cycle: string; total: number; completed: number; pending_self: number; pending_manager: number }
  check_in?: { state: 'NOT_CHECKED_IN' | 'CHECKED_IN' | 'CHECKED_OUT' | 'ON_LEAVE'; check_in_at: string | null; check_out_at: string | null; worked_min: number; elapsed_sec: number }
  leave_balances?: { code: string; name: string; balance: number }[]
  loan_outstanding_paise?: number; pending_expense_claims?: number; urgent_announcements?: number; open_tickets?: number
}
export interface SearchHit { type: 'EMPLOYEE' | 'TICKET' | 'ANNOUNCEMENT' | 'MODULE'; id?: string; title: string; subtitle?: string; route: string }

export const reportsApi = {
  annual: (fy: string) => http.get<AnnualStatement>('/payroll/annual-statement', { fy }),
  annualFor: (emp: string, fy: string) => http.get<AnnualStatement>(`/admin/payroll/employees/${emp}/annual-statement`, { fy }),
  summary: () => http.get<DashboardSummary>('/dashboard/summary'),
  search: (q: string, signal?: AbortSignal) => http.get<{ query: string; results: SearchHit[] }>('/search', { q }, { signal }),
  runReport: (runId: string, type: RunReport, format: FileFormat, project_id?: string) => downloadFile(`/admin/payroll/runs/${runId}/export/${type}`, { format, project_id }, `${type}.${format}`),
  bonus: (fy: string, format: 'csv' | 'xlsx') => downloadFile('/admin/payroll/reports/bonus', { fy, format }, `bonus-register-${fy}.${format}`),
  annualFile: (fy: string, format: 'csv' | 'pdf', emp?: string) =>
    downloadFile(emp ? `/admin/payroll/employees/${emp}/annual-statement` : '/payroll/annual-statement', { fy, format }, `annual-statement-${fy}.${format}`),
}

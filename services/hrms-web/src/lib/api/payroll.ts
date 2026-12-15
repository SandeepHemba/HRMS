import { sessionStore } from '@/lib/auth/session'
import { ApiError } from './errors'
import { http, refreshSession } from './client'

export interface DispatchItem {
  item_id: string; employee_id: string; emp_code: string; employee_name: string; email: string; payout_status: string
  status: 'NOT_SENT' | 'SENT' | 'FAILED'; sending: boolean; sent_at: string | null; error: string; attempts: number
}
export interface DispatchView { configured: boolean; recipients: number; sent: number; failed: number; sending: number; on_hold: number; no_email: number; items: DispatchItem[] }
export interface Settings { id: string; location_id: string | null; days_basis: string; rounding_mode: string; attendance_cutoff_day: number; default_tax_regime: 'NEW' | 'OLD'; ot_multiplier_bp: number }
export interface Head {
  id: string; code: string; name: string; head_type: 'EARNING' | 'DEDUCTION' | 'EMPLOYER_CONTRIBUTION'; calculation_type: 'FIXED' | 'PERCENTAGE_OF_HEAD' | 'FORMULA' | 'STATUTORY'
  formula_expression: string | null; is_taxable: boolean; is_pf_wage: boolean; is_esi_wage: boolean; is_pt_wage: boolean; rounding_mode: string | null
  display_order: number; is_system: boolean; is_active: boolean
}
export interface HeadInput { code?: string; name: string; head_type: string; calculation_type: string; formula_expression?: string | null; is_taxable?: boolean; is_pf_wage?: boolean; is_esi_wage?: boolean; is_pt_wage?: boolean; rounding_mode?: string | null; display_order?: number; is_active?: boolean }
export interface FormulaCheck { valid: boolean; error?: string; references: string[]; unknown_heads: string[]; result_paise?: number }
export interface Statutory { id: string; config_type: string; state_code: string; area_code: string; effective_from: string; effective_to: string | null; rules_json: unknown }
export interface Slab { id: string; financial_year: string; regime: 'NEW' | 'OLD'; from_paise: number; to_paise: number | null; rate_bp: number }
export interface TaxParams { financial_year: string; regime: 'NEW' | 'OLD'; std_deduction_paise: number; rebate_limit_paise: number; rebate_max_paise: number; marginal_relief: boolean; cess_bp: number }
export interface Line { code: string; name: string; type: 'EARNING' | 'DEDUCTION' | 'EMPLOYER_CONTRIBUTION' | string; amount_paise: number; note?: string }
export interface Component { head_id?: string; head_code: string; head_name?: string; amount_paise: number; formula_override?: string | null }
export interface Structure { id: string; effective_from: string; effective_to: string | null; annual_ctc_paise: number; monthly_gross_paise: number; monthly_net_paise: number; note: string | null; components?: Component[] }
export interface Preview { monthly_gross_paise: number; monthly_deductions_paise: number; monthly_net_paise: number; employer_contribution_paise: number; annual_ctc_paise: number; lines: Line[]; warnings: string[] }
export interface SalaryTemplate {
  id: string; code: string; name: string; description: string; scope: 'GLOBAL' | 'SCOPED'
  project_id: string | null; project: string | null; location_id: string | null; location: string | null
  department_id: string | null; department: string | null; designation_id: string | null; designation: string | null
  area_code: string; annual_ctc_paise: number; monthly_gross_paise: number; is_active: boolean; updated_at: string; components?: Component[]
}
export interface TemplateInput {
  code?: string; name: string; description: string; project_id: string | null; location_id: string | null; department_id: string | null; designation_id: string | null
  area_code: string; is_active?: boolean; components: Component[]
}
export interface BulkFilters { project_id?: string; location_id?: string; department_id?: string; designation_id?: string; area_code?: string }
export interface BulkInput extends BulkFilters { effective_from: string; overwrite_existing: boolean; exclude_employee_ids: string[]; note: string }
export interface BulkRow {
  employee_id: string; emp_code: string; name: string; department: string; designation: string; project: string; location: string
  action: 'APPLY' | 'SKIP'; skip_reason?: string; has_structure: boolean; current_from: string | null; current_ctc_paise: number | null; current_gross_paise: number | null
  proposed_ctc_paise: number; proposed_gross_paise: number; proposed_net_paise: number; delta_ctc_paise: number
  in_draft_run: boolean; arrears_periods: number; warnings: string[]; lines?: Line[]
}
export interface BulkPreview { template_id: string; effective_from: string; total: number; will_apply: number; skipped: number; in_draft_run: number; rows: BulkRow[] }
export interface BulkResult { application_id: string; template_id: string; effective_from: string; applied: number; skipped: number; rows: BulkRow[] }
export interface TemplateApplication { id: string; template_id: string; effective_from: string; applied_count: number; skipped_count: number; overwrite: boolean; note: string; applied_by: string; created_at: string }
export interface StructureDoc { employee_id: string; current: Structure | null; history: Structure[]; preview?: Preview }
export interface Profile { employee_id: string; pan: string | null; uan: string | null; esic_no: string | null; state_code: string | null; bank_name: string | null; bank_account_last4: string | null; ifsc: string | null }
export interface DeclDoc { sec_80c_paise: number; sec_80d_paise: number; nps_80ccd1b_paise: number; hra_rent_annual_paise: number; hra_metro: boolean; other_paise: number; hra_exemption_paise?: number; landlord_pan?: string }
export type TaxSection = '80C' | '80D' | 'HRA' | '80CCD' | 'OTHER'
export type ProofMode = 'OFF' | 'Q4' | 'ON'
export interface TaxProof { id: string; section: TaxSection; file_name: string; content_type: string; size_bytes: number; uploaded_at: string }
export interface DeclLine { section: TaxSection; declared_paise: number; declared_eligible_paise: number; status: 'PENDING' | 'APPROVED' | 'REJECTED'; verified_paise: number | null; verified_eligible_paise: number | null; reviewer_remarks: string | null; reviewed_by_name?: string; reviewed_at: string | null; proofs: TaxProof[] }
export interface Decl { id: string; employee_id: string; emp_code?: string; employee_name?: string; financial_year: string; regime: 'NEW' | 'OLD'; declarations: DeclDoc; verified: DeclDoc; declared_total_paise: number; verified_total_paise: number; verification_status: 'PENDING' | 'VERIFIED' | 'REJECTED'; remarks: string | null; updated_at: string; lines?: DeclLine[] }
export interface Projection { regime: string; annual_taxable_gross_paise: number; taxable_income_paise: number; annual_tax_paise: number; monthly_tds_paise: number }
export interface MyDecl { financial_year: string; declaration: Decl | null; projection: Projection[]; has_structure: boolean; proof_mode: ProofMode; proof_required: boolean }
export interface Run { id: string; pay_month: number; pay_year: number; cutoff_start_date: string; cutoff_end_date: string; status: 'DRAFT' | 'PROCESSED' | 'LOCKED' | 'PAID'; total_employees: number; total_gross_paise: number; total_deductions_paise: number; total_net_paise: number; processed_at: string | null; locked_at: string | null; paid_at: string | null }
export interface PaySegment { effective_from: string; from: string; to: string; paid_days: number; lop_days: number; monthly_gross_paise: number }
export interface RunItem { id: string | null; employee_id: string; emp_code: string; employee_name: string; project_id?: string; project_code?: string; paid_days: number; lop_days: number; overtime_minutes: number; basis_days: number; gross_paise: number; total_deductions_paise: number; net_paise: number; tds_paise: number; employer_cost_paise: number; arrears_net_paise: number; status: string; payout_status: 'PAYABLE' | 'ON_HOLD' | 'RELEASED'; hold_reason?: string; release_method?: 'DIRECT' | 'NEXT_RUN'; released_at?: string; release_paid?: boolean; has_payslip: boolean; warnings: string[]; lines?: Line[]; segments?: PaySegment[]; payments?: PaymentView[]; retro_adjustments?: RetroBreakdown[] }
export interface RunDetail { run: Run | null; cutoff_start_date: string; cutoff_end_date: string; items: RunItem[]; skipped: { employee_id: string; emp_code: string; employee_name: string; reason: string }[]; overrides?: ManualLine[]; totals: { employees: number; gross_paise: number; deductions_paise: number; net_paise: number; tds_paise: number; employer_cost_paise: number; held_employees?: number; held_net_paise?: number } }
export interface ManualLine { id: string; employee_id: string; line_type: 'EARNING' | 'DEDUCTION'; head_code: string | null; label: string; amount_paise: number; note: string }
export interface ManualInput { employee_id: string; line_type: 'EARNING' | 'DEDUCTION'; head_code?: string; label?: string; amount_paise: number; note: string }
export interface Arrear { id: string; employee_id: string; emp_code: string; employee_name: string; kind: string; source_month: number; source_year: number; reason: string; lop_delta: number; delta_paise: number; status: string }
export interface Payslip {
  id: string; pay_month: number; pay_year: number; paid_days: number; lop_days: number; gross_paise: number; total_deductions_paise: number; net_paise: number; has_pdf: boolean; lines?: Line[]; segments?: PaySegment[]
  /** Present only when the payslip has payment records / missed-attendance recoveries; absent on a standard payslip. */
  payments?: PaymentView[]; retro_adjustments?: RetroBreakdown[]
}
export const PAYMENT_MODES = ['BANK_TRANSFER', 'NEFT', 'RTGS', 'IMPS', 'UPI', 'CHEQUE', 'CASH', 'OTHER'] as const
export type PaymentMode = (typeof PAYMENT_MODES)[number]
export interface PaymentView {
  id: string; kind: 'REGULAR_RUN' | 'OFF_CYCLE_RETRO'; amount_paise: number; payment_mode: string; payment_reference: string; paid_on?: string; status: string
  note?: string; recorded_by?: string; paid_by?: string; run_id?: string; retro_adjustment_id?: string; created_at: string
}
export interface RetroDay {
  business_date: string; old_status: string; new_status: string; settled_lop_days: number; current_lop_days: number; payable_days_delta: number; source: string
  verified_by?: string; verified_by_name?: string; verified_at?: string; verification_note?: string; client_reference?: string
}
export type RetroStatus = 'PENDING' | 'QUEUED_NEXT_RUN' | 'PAID' | 'VOID' | 'CANCELLED'
export interface RetroBreakdown {
  adjustment_id: string; role: 'INCLUDED_IN_THIS_PAYSLIP' | 'SOURCE_OF_THIS_PAYSLIP'; source_month: number; source_year: number; source_period: string; status: string
  settlement?: 'REGULAR_RUN' | 'OFF_CYCLE_RETRO'; payable_days_delta: number; original_net_paise: number | null; gross_paise: number | null; statutory_paise: number | null
  tds_paise: number | null; net_paise: number | null; taxable_paise: number | null; applied_run_id?: string; applied_period?: string; payment?: PaymentView; paid_at?: string; days: RetroDay[]
}
export interface RetroAdjustment {
  id: string; employee_id: string; emp_code: string; employee_name: string; run_id: string; source_month: number; source_year: number; status: RetroStatus
  payable_days_delta: number; dates_count: number; original_net_paise: number | null; gross_paise: number | null; statutory_paise: number | null; tds_paise: number | null
  net_paise: number | null; taxable_paise: number | null; employer_cost_paise: number | null; priced_at: string | null; stale: boolean
  last_verified_by?: string; last_verified_at?: string; disbursement?: 'NEXT_RUN' | 'OFF_CYCLE'; applied_run_id?: string; payment_record_id?: string; paid_at?: string; days?: RetroDay[]
  held_run_status?: string; cancel_reason?: string; pricing?: { error?: string }
}
/** The employee's own statutory and bank identifiers, masked by the server. */
export interface MyPayrollProfile { pan: string | null; uan: string | null; esic_no: string | null; bank_name: string | null; bank_account_last4: string | null; ifsc: string | null }
export interface PaidInput { payment_mode?: string; payment_reference?: string; paid_on?: string; note?: string }

const A = '/admin/payroll'
export const payrollApi = {
  settings: () => http.get<{ items: Settings[] }>(`${A}/settings`),
  putSettings: (b: Partial<Settings>) => http.put<Settings>(`${A}/settings`, b),
  heads: () => http.get<{ items: Head[] }>(`${A}/heads`),
  createHead: (b: HeadInput) => http.post<Head>(`${A}/heads`, b),
  updateHead: (id: string, b: HeadInput) => http.put<Head>(`${A}/heads/${id}`, b),
  deleteHead: (id: string) => http.del<void>(`${A}/heads/${id}`),
  validate: (expression: string, sample?: Record<string, number>) => http.post<FormulaCheck>(`${A}/heads/validate-formula`, { expression, sample }),
  statutory: () => http.get<{ items: Statutory[] }>(`${A}/statutory`),
  createStatutory: (b: unknown) => http.post<Statutory>(`${A}/statutory`, b),
  updateStatutory: (id: string, b: unknown) => http.put<Statutory>(`${A}/statutory/${id}`, b),
  taxSlabs: (financial_year?: string) => http.get<{ params: TaxParams[]; slabs: Slab[] }>(`${A}/tax-slabs`, { financial_year }),
  putParams: (b: TaxParams) => http.put<TaxParams>(`${A}/tax-params`, b),
  updateSlab: (id: string, b: Partial<Slab>) => http.put<Slab>(`${A}/tax-slabs/${id}`, b),
  templates: () => http.get<{ items: SalaryTemplate[] }>(`${A}/templates`),
  template: (id: string) => http.get<SalaryTemplate>(`${A}/templates/${id}`),
  createTemplate: (b: TemplateInput) => http.post<SalaryTemplate>(`${A}/templates`, b),
  updateTemplate: (id: string, b: TemplateInput) => http.put<SalaryTemplate>(`${A}/templates/${id}`, b),
  previewTemplate: (id: string, b: Omit<BulkInput, 'note'> & { note?: string }) => http.post<BulkPreview>(`${A}/templates/${id}/preview`, b),
  applyTemplate: (id: string, b: BulkInput) => http.post<BulkResult>(`${A}/templates/${id}/apply`, b),
  templateApplications: (id: string) => http.get<{ items: TemplateApplication[] }>(`${A}/templates/${id}/applications`),
  structure: (emp: string) => http.get<StructureDoc>(`${A}/employees/${emp}/structure`),
  previewStructure: (emp: string, b: unknown) => http.post<StructureDoc>(`${A}/employees/${emp}/structure/preview`, b),
  assignStructure: (emp: string, b: unknown) => http.post<StructureDoc>(`${A}/employees/${emp}/structure`, b),
  profile: (emp: string) => http.get<Profile>(`${A}/employees/${emp}/profile`),
  putProfile: (emp: string, b: unknown) => http.put<Profile>(`${A}/employees/${emp}/profile`, b),
  decls: (q: { status?: string; financial_year?: string }) => http.get<{ items: Decl[] }>(`${A}/tds-declarations`, q),
  decl: (id: string) => http.get<Decl>(`${A}/tds-declarations/${id}`),
  reviewLine: (id: string, section: TaxSection, b: { status: 'APPROVED' | 'REJECTED'; verified_paise?: number; remarks?: string }) => http.post<Decl>(`${A}/tds-declarations/${id}/lines/${section}/review`, b),
  proofSettings: () => http.get<{ financial_year: string; mode: ProofMode }>(`${A}/tds-proof-settings`),
  setProofSettings: (b: { financial_year: string; mode: ProofMode }) => http.put<{ financial_year: string; mode: ProofMode }>(`${A}/tds-proof-settings`, b),
  verifyDecl: (id: string, b: { status: 'VERIFIED' | 'REJECTED'; remarks?: string; verified?: DeclDoc }) => http.post<Decl>(`${A}/tds-declarations/${id}/verify`, b),
  previewRun: (month: number, year: number) => http.post<RunDetail>(`${A}/runs/preview`, { month, year }, { query: { lines: true } }),
  runs: () => http.get<{ items: Run[] }>(`${A}/runs`),
  createRun: (month: number, year: number) => http.post<RunDetail>(`${A}/runs`, { month, year }),
  run: (id: string) => http.get<RunDetail>(`${A}/runs/${id}`, { lines: true }),
  action: (id: string, a: 'process' | 'lock') => http.post<RunDetail>(`${A}/runs/${id}/${a}`, {}),
  markPaid: (id: string, b: PaidInput) => http.post<RunDetail>(`${A}/runs/${id}/mark-paid`, b),
  dispatchStatus: (id: string) => http.get<DispatchView>(`${A}/runs/${id}/dispatch`),
  dispatchPayslips: (id: string, onlyFailed: boolean) => http.post<DispatchView>(`${A}/runs/${id}/dispatch-payslips`, { only_failed: onlyFailed }),
  addOverride: (run: string, b: ManualInput) => http.post<RunDetail>(`${A}/runs/${run}/overrides`, b),
  updateOverride: (run: string, line: string, b: ManualInput) => http.put<RunDetail>(`${A}/runs/${run}/overrides/${line}`, b),
  removeOverride: (run: string, line: string) => http.del<RunDetail>(`${A}/runs/${run}/overrides/${line}`),
  holdSalary: (run: string, item: string, reason: string) => http.post<RunItem>(`${A}/runs/${run}/items/${item}/hold`, { reason }),
  removeHold: (run: string, item: string) => http.del<RunItem>(`${A}/runs/${run}/items/${item}/hold`),
  releaseSalary: (run: string, item: string, b: PaidInput & { method: 'DIRECT' | 'NEXT_RUN' }) => http.post<RunItem>(`${A}/runs/${run}/items/${item}/release`, b),
  runItem: (id: string, item: string) => http.get<RunItem>(`${A}/runs/${id}/items/${item}`),
  retro: (status?: string) => http.get<{ items: RetroAdjustment[] }>(`${A}/retro-adjustments`, { status }),
  retroOne: (id: string) => http.get<RetroAdjustment>(`${A}/retro-adjustments/${id}`),
  reprice: (id: string) => http.post<RetroAdjustment>(`${A}/retro-adjustments/${id}/reprice`, {}),
  queueRetro: (ids: string[]) => http.post<{ items: RetroAdjustment[] }>(`${A}/retro-adjustments/queue`, { ids }),
  unqueueRetro: (id: string) => http.post<RetroAdjustment>(`${A}/retro-adjustments/${id}/unqueue`, {}),
  dismissRetro: (id: string, reason: string) => http.post<RetroAdjustment>(`${A}/retro-adjustments/${id}/dismiss`, { reason }),
  payRetro: (id: string, b: PaidInput) => http.post<RetroAdjustment>(`${A}/retro-adjustments/${id}/pay-off-cycle`, b),
  payRetroBatch: (ids: string[], b: PaidInput) => http.post<{ items: RetroAdjustment[] }>(`${A}/retro-adjustments/pay-off-cycle`, { ids, ...b }),
  arrears: (status?: string) => http.get<{ items: Arrear[] }>(`${A}/arrears`, { status }),
  myProfile: () => http.get<MyPayrollProfile>('/payroll/my-profile'),
  myStructure: () => http.get<StructureDoc>('/payroll/my-structure'),
  myPayslips: () => http.get<{ items: Payslip[] }>('/payroll/my-payslips'),
  myPayslip: (id: string) => http.get<Payslip>(`/payroll/my-payslips/${id}`),
  myPayments: () => http.get<{ items: PaymentView[] }>('/payroll/my-payments'),
  myPayslipPdf: (id: string) => http.get<{ url: string; expires_at: string; filename: string }>(`/payroll/my-payslips/${id}/pdf`),
  myDecl: () => http.get<MyDecl>('/payroll/my-tax-declaration'),
  uploadProof: (fy: string, section: TaxSection, file: File) => {
    const form = new FormData()
    form.append('financial_year', fy); form.append('section', section); form.append('file', file)
    return http.upload<Decl>('/payroll/my-tax-declaration/proofs', form)
  },
  removeProof: (id: string) => http.del<void>(`/payroll/my-tax-declaration/proofs/${id}`),
  submitDecl: (b: { regime: string; declarations: DeclDoc }) => http.post<Decl>('/payroll/my-tax-declaration', b),
}

/** Authenticated file download (the exports need the bearer token, so a plain link will not do). */
export async function downloadExport(runId: string, type: 'register' | 'bank-advice' | 'statutory' | 'tds-24q', format: 'csv' | 'xlsx', projectId?: string) {
  const base = `${(import.meta.env.VITE_API_BASE_URL as string | undefined)?.replace(/\/$/, '') ?? ''}/api/v1`
  const res = await fetch(`${base}${A}/runs/${runId}/export/${type}?format=${format}${projectId ? `&project_id=${projectId}` : ''}`, { headers: { Authorization: `Bearer ${sessionStore.access}` } })
  if (!res.ok) throw ApiError.from(res.status, await res.json().catch(() => undefined))
  const blob = await res.blob()
  const a = document.createElement('a')
  a.href = URL.createObjectURL(blob)
  a.download = `${type}.${format}`
  a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 2000)
}

/** Authenticated PDF download of an off-cycle missed-salary receipt (HR copy, or the employee's own copy). */
/** The bytes of a tax proof; the request carries the session, so it is shown from a blob URL. */
export async function fetchProof(id: string, own: boolean): Promise<Blob> {
  const path = own ? `/payroll/my-tax-declaration/proofs/${id}` : `/admin/payroll/tds-proofs/${id}`
  const base = `${(import.meta.env.VITE_API_BASE_URL as string | undefined)?.replace(/\/$/, '') ?? ''}/api/v1`
  const get = () => fetch(`${base}${path}`, { headers: { Authorization: `Bearer ${sessionStore.access}` } })
  let res = await get()
  if (res.status === 401 && (await refreshSession())) res = await get()
  if (!res.ok) throw new Error('Could not open the file.')
  return res.blob()
}

export async function downloadRetroReceipt(id: string, own: boolean, name = 'missed-salary-receipt.pdf') {
  const base = `${(import.meta.env.VITE_API_BASE_URL as string | undefined)?.replace(/\/$/, '') ?? ''}/api/v1`
  const path = own ? `/payroll/my-retro-adjustments/${id}/pdf` : `${A}/retro-adjustments/${id}/pdf`
  const res = await fetch(`${base}${path}`, { headers: { Authorization: `Bearer ${sessionStore.access}` } })
  if (!res.ok) throw ApiError.from(res.status, await res.json().catch(() => undefined))
  const a = document.createElement('a')
  a.href = URL.createObjectURL(await res.blob())
  a.download = /filename="([^"]+)"/.exec(res.headers.get('Content-Disposition') ?? '')?.[1] ?? name
  a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 2000)
}

import { sessionStore } from '@/lib/auth/session'
import { ApiError } from './errors'
import { http } from './client'

export interface BulkRow { row: number; name: string; status: 'OK' | 'ERROR' | 'CREATED' | 'FAILED'; errors?: Record<string, string>; emp_code?: string; temporary_password?: string }
export interface BulkResult { mode: 'preview' | 'commit'; total: number; valid: number; invalid: number; created: number; rows: BulkRow[] }

export interface AdminUser {
  id: string; full_name: string; email: string | null; mobile: string | null; employee_code: string | null; role: string; status: string; totp_enabled: boolean
  failed_attempts: number; locked_until: string | null; locked: boolean; must_change_password: boolean; last_login_at: string | null; created_at: string
}
export interface UserPage { items: AdminUser[]; total: number; page: number; page_size: number }
export interface RoleView { role: string; users: number; permissions: { code: string; description: string }[] }
export interface AuditRow {
  id: string; created_at: string; actor_user_id: string | null; actor_name: string | null; actor_role: string; action: string; entity_type: string; entity_id: string
  previous_values: Record<string, unknown> | null; new_values: Record<string, unknown> | null; reason: string | null; ip_address: string | null; user_agent: string | null
}
export interface AuditPage { items: AuditRow[]; total: number; page: number; page_size: number }
export interface AuditQuery { from_date?: string; to_date?: string; actor_user_id?: string; entity_type?: string; action?: string; q?: string; page?: number; page_size?: number }

const BASE = `${(import.meta.env.VITE_API_BASE_URL as string | undefined)?.replace(/\/$/, '') ?? ''}/api/v1`

export const adminApi = {
  bulk: (file: File, mode: 'preview' | 'commit') => { const f = new FormData(); f.append('file', file); return http.upload<BulkResult>(`/employees/bulk-import?mode=${mode}`, f) },
  users: (q: Record<string, string | number | boolean | undefined>) => http.get<UserPage>('/admin/users', q),
  setRole: (id: string, role: string, reason?: string) => http.put<AdminUser>(`/admin/users/${id}/role`, { role, reason }),
  unlock: (id: string) => http.post<AdminUser>(`/admin/users/${id}/unlock`, {}),
  resetPassword: (id: string) => http.post<AdminUser & { temporary_password: string }>(`/admin/users/${id}/reset-password`, {}),
  disableTotp: (id: string, reason: string) => http.post<AdminUser>(`/admin/users/${id}/totp/disable`, { reason }),
  roles: () => http.get<{ items: RoleView[] }>('/admin/roles'),
  audit: (q: AuditQuery) => http.get<AuditPage>('/admin/audit-logs', q as Record<string, string | number | undefined>),
  auditFacets: () => http.get<{ actions: string[]; entity_types: string[] }>('/admin/audit-logs/facets'),
}

/** Authenticated download of the CSV template (a plain link would not carry the bearer token). */
export async function downloadImportTemplate() {
  const res = await fetch(`${BASE}/employees/bulk-import/template`, { headers: { Authorization: `Bearer ${sessionStore.access}` } })
  if (!res.ok) throw ApiError.from(res.status, undefined)
  const a = document.createElement('a')
  a.href = URL.createObjectURL(await res.blob()); a.download = 'employee-import-template.csv'; a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 2000)
}

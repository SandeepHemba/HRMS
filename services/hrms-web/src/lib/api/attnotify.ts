import { http } from './client'

export type Role = 'EMPLOYEE' | 'SUPERVISOR' | 'ADMIN'
export type Timing = 'SHIFT_START' | 'SHIFT_END' | 'CHECK_IN' | 'CLOCK'

/** One notification type with the company's current setting for it. */
export interface NotifyRule {
  type: string
  label: string
  description: string
  timing: Timing
  frequencies: string[]
  roles: Role[]
  enabled: boolean
  frequency: string
  send_time: string // HH:MM, 24-hour
  offset_min: number
  week_day: number
  month_day: number
  recipients: Role[]
  is_default: boolean
  updated_at: string
}
export interface RuleInput { enabled: boolean; frequency: string; send_time: string; offset_min: number; week_day: number; month_day: number; recipients: Role[] }

export interface NotifyLog {
  id: string
  notification_type: string
  trigger_event: string
  recipient_email: string
  recipient_role: Role
  employee_id: string | null
  employee_name: string
  emp_code: string
  attendance_date: string | null
  channel: string
  subject: string
  status: 'PENDING' | 'SENT' | 'FAILED' | 'SKIPPED'
  error_message: string
  sent_at: string | null
  created_at: string
}
export interface LogQuery { from?: string; to?: string; type?: string; status?: string; q?: string; limit?: number; offset?: number }

export const attNotifyApi = {
  rules: () => http.get<{ items: NotifyRule[] }>('/attendance/admin/notifications/rules'),
  saveRule: (type: string, b: RuleInput) => http.put<NotifyRule>(`/attendance/admin/notifications/rules/${type}`, b),
  logs: (q: LogQuery) => http.get<{ items: NotifyLog[]; total: number }>('/attendance/admin/notifications/logs', q as Record<string, string | number | undefined>),
  run: () => http.post<{ queued: number; skipped: number; duplicates: number }>('/attendance/admin/notifications/run'),
}

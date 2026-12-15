import { http } from './client'
import type * as T from './types'

export const authApi = {
  login: (i: T.LoginInput) => http.post<T.Session>('/auth/login', i, { auth: false }),
  logout: () => http.post<void>('/auth/logout'),
  me: () => http.get<T.UserView>('/auth/me'),
  changePassword: (current_password: string, new_password: string) =>
    http.post<void>('/auth/change-password', { current_password, new_password }),
  forgotPassword: (i: { company_code?: string; identifier: string }) =>
    http.post<{ message: string; dev_otp?: string }>('/auth/forgot-password', i, { auth: false }),
  resetPassword: (i: { company_code?: string; identifier: string; otp: string; new_password: string }) =>
    http.post<{ message: string }>('/auth/reset-password', i, { auth: false }),
  totpSetup: () => http.post<T.TotpSetup>('/auth/totp/setup'),
  totpEnable: (code: string) => http.post<{ access_token: string; totp_enabled: boolean }>('/auth/totp/enable', { code }),
  totpDisable: (password: string, code: string) => http.post<void>('/auth/totp/disable', { password, code }),
}

export const onboardingApi = {
  step1: (f: FormData) => http.upload<T.Step1Result>('/onboarding/company', f, { auth: false }),
  step2: (b: { onboarding_token: string; full_name: string; email: string; mobile: string; password: string }) =>
    http.post<T.Step2Result>('/onboarding/admin', b, { auth: false }),
}

export const platformApi = {
  companies: (status?: string, limit = 25, offset = 0) =>
    http.get<{ items: T.CompanyView[]; limit: number; offset: number }>('/platform/companies', { status, limit, offset }),
  company: (id: string) => http.get<T.CompanyView>(`/platform/companies/${id}`),
  certificate: (id: string) => http.get<T.PresignedFile>(`/platform/companies/${id}/gst-certificate`),
  approve: (id: string) => http.post<T.CompanyView>(`/platform/companies/${id}/approve`, {}),
  reject: (id: string, reason: string) => http.post<T.CompanyView>(`/platform/companies/${id}/reject`, { reason }),
}

export const orgApi = {
  list: <V>(kind: 'departments' | 'designations' | 'locations' | 'shifts' | 'projects') => http.get<T.Items<V>>(`/org/${kind}`),
  create: <V>(kind: string, body: unknown) => http.post<V>(`/org/${kind}`, body),
  update: <V>(kind: string, id: string, body: unknown) => http.put<V>(`/org/${kind}/${id}`, body),
}

export const employeeApi = {
  list: (q: { q?: string; status?: string; department_id?: string; project_id?: string; supervisor_id?: string; page?: number; page_size?: number }) =>
    http.get<T.EmployeePage>('/employees', q),
  get: (id: string) => http.get<T.Employee>(`/employees/${id}`),
  me: () => http.get<T.Employee>('/employees/me'),
  create: (b: T.EmployeeInput) => http.post<T.EmployeeCreated>('/employees', b),
  update: (id: string, b: T.EmployeeInput) => http.put<T.Employee>(`/employees/${id}`, b),
  setStatus: (id: string, b: { status: T.EmployeeStatus; exit_date?: string; reason?: string }) =>
    http.post<T.Employee>(`/employees/${id}/status`, b),
  resetPassword: (id: string) => http.post<T.EmployeeCreated>(`/employees/${id}/reset-password`, {}),
  movements: (id: string | 'me') => http.get<T.Items<T.Movement>>(`/employees/${id}/transfers`),
  recordMovement: (id: string, b: T.MovementInput) => http.post<T.Employee>(`/employees/${id}/transfers`, b),
}

export const attendanceApi = {
  today: () => http.get<T.Today>('/attendance/today'),
  checkIn: (pos?: { lat: number; lng: number }) => http.post<T.AttSession>('/attendance/check-in', pos),
  checkOut: (pos?: { lat: number; lng: number }) => http.post<T.AttSession>('/attendance/check-out', pos),
  mine: (from?: string, to?: string) => http.get<T.Items<T.DayRow>>('/attendance/me', { from, to }),
  team: (q: { from?: string; to?: string; employee_id?: string; project_id?: string }) => http.get<T.Items<T.DayRow>>('/attendance/team', q),
  autoAbsent: (from?: string, to?: string) => http.get<T.Items<T.AutoAbsent>>('/attendance/auto-absent', { from, to }),
  verifyDay: (b: { employee_id: string; business_date: string; note?: string }) => http.post<T.EntryResult>('/attendance/team/verify', b),
  teamEntry: (b: T.EntryInput) => http.put<T.EntryResult>('/attendance/team/entry', b),
  adminEntry: (b: T.EntryInput) => http.put<T.EntryResult>('/attendance/admin/entry', b),
  otSlots: (from: string, to: string) => http.get<T.Items<T.OtSlot>>('/attendance/ot-slots', { from, to }),
  assignOt: (b: T.OtSlotInput) => http.post<T.OtSlot>('/attendance/ot-slots', b),
  cancelOt: (id: string) => http.del<void>(`/attendance/ot-slots/${id}`),
  closedPeriod: (date: string) => http.get<{ closed: boolean } & Partial<T.ClosedPeriod>>('/payroll/closed-period', { date }),
  settleRetro: (b: { choice: T.SettleChoice; items: { employee_id?: string; emp_code?: string; date: string }[] }) =>
    http.post<{ items: { employee_id: string; date: string; outcome: T.SettleOutcome }[] }>('/payroll/retro-settlement', b),
  importFile: (file: File, mode: 'preview' | 'commit', reason?: string) => {
    const f = new FormData()
    f.append('file', file)
    if (reason?.trim()) f.append('reason', reason.trim())
    return http.upload<T.ImportResult>('/attendance/admin/import', f, { query: { mode } })
  },
  regs: (q: { status?: string; mine?: boolean }) => http.get<T.Items<T.Regularization>>('/attendance/regularizations', q),
  requestReg: (b: { business_date: string; req_in: string; req_out: string; reason: string }) =>
    http.post<T.Regularization>('/attendance/regularizations', b),
  cancelReg: (id: string) => http.post<T.Regularization>(`/attendance/regularizations/${id}/cancel`),
  decideReg: (id: string, approve: boolean, remarks?: string) =>
    http.post<T.Regularization>(`/attendance/regularizations/${id}/${approve ? 'approve' : 'reject'}`, { remarks }),
}

export const notificationApi = {
  inbox: () => http.get<T.Inbox>('/notifications'),
  markRead: (ids?: string[]) => http.post<void>('/notifications/read', ids ? { ids } : {}),
}

export const leaveApi = {
  types: () => http.get<T.Items<T.LeaveType>>('/leave/types'),
  createType: (b: T.LeaveTypeInput) => http.post<T.LeaveType>('/leave/types', b),
  updateType: (id: string, b: T.LeaveTypeInput) => http.put<T.LeaveType>(`/leave/types/${id}`, b),
  adjust: (b: { employee_id: string; leave_type_id: string; year: number; days: number; reason: string }) => http.post<unknown>('/leave/balances/adjust', b),
  holidays: (year?: number) => http.get<T.Items<T.Holiday>>('/leave/holidays', { year }),
  addHoliday: (b: { date: string; name: string; kind?: string; location_id?: string | null }) => http.post<T.Holiday>('/leave/holidays', b),
  deleteHoliday: (id: string) => http.del<void>(`/leave/holidays/${id}`),
  preview: (b: { leave_type_id: string; from_date: string; to_date?: string; half_day?: string; reason?: string }) =>
    http.post<T.LeavePreview>('/leave/applications/preview', { reason: 'preview', ...b }),
  apply: (b: { leave_type_id: string; from_date: string; to_date?: string; half_day?: string; reason: string }) =>
    http.post<T.LeaveApplication>('/leave/applications', b),
  list: (q: { status?: string; mine?: boolean; from?: string; to?: string; employee_id?: string }) =>
    http.get<T.Items<T.LeaveApplication>>('/leave/applications', q),
  decide: (id: string, approve: boolean, remarks?: string) =>
    http.post<T.LeaveApplication>(`/leave/applications/${id}/${approve ? 'approve' : 'reject'}`, { remarks }),
  cancel: (id: string, reason?: string) => http.post<T.LeaveApplication>(`/leave/applications/${id}/cancel`, { reason }),
  balances: (employee_id?: string, year?: number) => http.get<{ year: number; items: T.LeaveBalance[] }>('/leave/balances', { employee_id, year }),
}

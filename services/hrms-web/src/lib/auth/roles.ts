import type { Role } from '@/lib/api/types'

export const ROLE_LABEL: Record<Role, string> = {
  PLATFORM_ADMIN: 'Platform Admin', COMPANY_ADMIN: 'Company Admin', SUPERVISOR: 'Supervisor', EMPLOYEE: 'Employee',
}

/** Landing page of each role's dashboard. */
export const ROLE_HOME: Record<Role, string> = {
  PLATFORM_ADMIN: '/platform', COMPANY_ADMIN: '/admin', SUPERVISOR: '/supervisor', EMPLOYEE: '/employee',
}

export const isApprover = (r?: Role) => r === 'COMPANY_ADMIN' || r === 'SUPERVISOR'

import {
  Building2, CalendarCheck, CalendarDays, CalendarRange, ClipboardCheck, ClipboardList, Clock, FileCheck2, Fingerprint, LayoutDashboard,
  MapPin, Network, Settings2, ShieldCheck, Timer, UserCog, UserRound, Users, Briefcase, type LucideIcon,
} from 'lucide-react'
import type { Role } from '@/lib/api/types'

export interface NavItem { label: string; to?: string; icon: LucideIcon; children?: NavItem[] }

const employeeSelf: NavItem[] = [
  { label: 'My Attendance', to: '/employee/attendance', icon: Fingerprint },
  { label: 'My Leave', to: '/employee/leave', icon: CalendarDays },
  { label: 'My Profile', to: '/employee/profile', icon: UserRound },
]

const NAV: Record<Role, NavItem[]> = {
  PLATFORM_ADMIN: [
    { label: 'Dashboard', to: '/platform', icon: LayoutDashboard },
    { label: 'Company Approvals', to: '/platform/companies', icon: ShieldCheck },
  ],
  COMPANY_ADMIN: [
    { label: 'Dashboard', to: '/admin', icon: LayoutDashboard },
    {
      label: 'Master Data', icon: Network, children: [
        { label: 'Department', to: '/admin/masters/departments', icon: Building2 },
        { label: 'Designation', to: '/admin/masters/designations', icon: Briefcase },
        { label: 'Work Location', to: '/admin/masters/locations', icon: MapPin },
        { label: 'Shift', to: '/admin/masters/shifts', icon: Clock },
        { label: 'Holiday', to: '/admin/masters/holidays', icon: CalendarRange },
        { label: 'Attendance Policy', to: '/admin/masters/attendance-policy', icon: Settings2 },
      ],
    },
    { label: 'Employees', to: '/admin/employees', icon: Users },
    { label: 'Attendance', to: '/admin/attendance', icon: ClipboardList },
    { label: 'Approvals', to: '/admin/approvals', icon: FileCheck2 },
    { label: 'Leave Types', to: '/admin/leave-types', icon: CalendarCheck },
  ],
  SUPERVISOR: [
    { label: 'Dashboard', to: '/supervisor', icon: LayoutDashboard },
    { label: 'My Team', to: '/supervisor/team', icon: Users },
    { label: 'Team Attendance', to: '/supervisor/attendance', icon: ClipboardList },
    { label: 'Approvals', to: '/supervisor/approvals', icon: ClipboardCheck },
    { label: 'Self Service', icon: UserCog, children: [
      { label: 'My Attendance', to: '/employee/attendance', icon: Timer },
      { label: 'My Leave', to: '/employee/leave', icon: CalendarDays },
      { label: 'My Profile', to: '/employee/profile', icon: UserRound },
    ] },
  ],
  EMPLOYEE: [{ label: 'Dashboard', to: '/employee', icon: LayoutDashboard }, ...employeeSelf],
}

export const navFor = (role: Role): NavItem[] => NAV[role]

export function flatten(items: NavItem[]): NavItem[] {
  return items.flatMap((i) => (i.children ? flatten(i.children) : [i]))
}

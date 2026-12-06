import {
  Building2, CalendarCheck, CalendarDays, CalendarRange, ClipboardCheck, ClipboardList, Clock, FileCheck2, Fingerprint, LayoutDashboard,
  MapPin, Network, Settings2, ShieldCheck, Timer, UserCog, UserRound, Users, Briefcase, Banknote, Calculator, Boxes, Shirt, Package, Receipt, Repeat, BarChart3, ReceiptText, Wallet, HandCoins, Plane, FileUp, FileSpreadsheet, History, Target, HeartPulse, Megaphone, LifeBuoy, FolderOpen, DoorOpen, type LucideIcon,
} from 'lucide-react'
import type { Role } from '@/lib/api/types'

export interface NavItem { label: string; to?: string; icon: LucideIcon; children?: NavItem[] }

const employeeSelf: NavItem[] = [
  { label: 'My Attendance', to: '/employee/attendance', icon: Fingerprint },
  { label: 'My Leave', to: '/employee/leave', icon: CalendarDays },
  { label: 'My Payslips', to: '/employee/payslips', icon: ReceiptText },
  { label: 'My Salary & Tax', to: '/employee/salary', icon: Wallet },
  { label: 'My Uniforms', to: '/employee/uniforms', icon: Shirt },
  { label: 'My Loans & Advances', to: '/employee/loans', icon: HandCoins },
  { label: 'My Expenses & Travel', to: '/employee/expenses', icon: Plane },
  { label: 'My Profile', to: '/employee/profile', icon: UserRound },
  { label: 'My Performance', to: '/employee/performance', icon: Target },
  { label: 'My Insurance', to: '/employee/insurance', icon: HeartPulse },
  { label: 'My Documents', to: '/employee/documents', icon: FolderOpen },
  { label: 'Announcements', to: '/employee/announcements', icon: Megaphone },
  { label: 'Help Desk', to: '/employee/tickets', icon: LifeBuoy },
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
    { label: 'Bulk Import', to: '/admin/employees/import', icon: FileUp },
    { label: 'Attendance', to: '/admin/attendance', icon: ClipboardList },
    { label: 'Approvals', to: '/admin/approvals', icon: FileCheck2 },
    { label: 'Leave Types', to: '/admin/leave-types', icon: CalendarCheck },
    { label: 'Payroll', icon: Banknote, children: [
      { label: 'Setup', to: '/admin/payroll/setup', icon: Settings2 },
      { label: 'Salary Fixation', to: '/admin/payroll/salary', icon: Wallet },
      { label: 'Payroll Runs', to: '/admin/payroll/runs', icon: Calculator },
      { label: 'TDS Declarations', to: '/admin/payroll/tds', icon: FileCheck2 },
      { label: 'Statutory & Tax Reports', to: '/admin/payroll/reports', icon: FileSpreadsheet },
    ] },
    { label: 'Loans & Expenses', icon: HandCoins, children: [
      { label: 'Loan & Expense Heads', to: '/admin/finance/heads', icon: Settings2 },
      { label: 'Loans & Advances', to: '/admin/finance/loans', icon: HandCoins },
      { label: 'Expenses & Travel', to: '/admin/finance/expenses', icon: Plane },
    ] },
    { label: 'Uniform & Inventory', icon: Boxes, children: [
      { label: 'Masters', to: '/admin/inventory/masters', icon: Settings2 },
      { label: 'Stock', to: '/admin/inventory/stock', icon: Package },
      { label: 'Issue & Returns', to: '/admin/inventory/issue', icon: Shirt },
      { label: 'Replacements', to: '/admin/inventory/requests', icon: Repeat },
      { label: 'Vouchers', to: '/admin/inventory/vouchers', icon: Receipt },
      { label: 'Statements', to: '/admin/inventory/statements', icon: BarChart3 },
    ] },
    { label: 'People & Support', icon: Users, children: [
      { label: 'Performance', to: '/admin/performance', icon: Target },
      { label: 'Group Insurance', to: '/admin/insurance', icon: HeartPulse },
      { label: 'Announcements', to: '/admin/announcements', icon: Megaphone },
      { label: 'HR Tickets', to: '/admin/tickets', icon: LifeBuoy },
      { label: 'Document Vault', to: '/admin/documents', icon: FolderOpen },
      { label: 'Full & Final', to: '/admin/fnf', icon: DoorOpen },
    ] },
    { label: 'Administration', icon: UserCog, children: [
      { label: 'Users & Roles', to: '/admin/users', icon: ShieldCheck },
      { label: 'Audit Log', to: '/admin/audit', icon: History },
    ] },
  ],
  SUPERVISOR: [
    { label: 'Dashboard', to: '/supervisor', icon: LayoutDashboard },
    { label: 'My Team', to: '/supervisor/team', icon: Users },
    { label: 'Team Attendance', to: '/supervisor/attendance', icon: ClipboardList },
    { label: 'Approvals', to: '/supervisor/approvals', icon: ClipboardCheck },
    { label: 'Loans & Expenses', to: '/supervisor/finance', icon: HandCoins },
    { label: 'Team Performance', to: '/supervisor/performance', icon: Target },
    { label: 'Self Service', icon: UserCog, children: [
      { label: 'My Attendance', to: '/employee/attendance', icon: Timer },
      { label: 'My Leave', to: '/employee/leave', icon: CalendarDays },
      { label: 'My Payslips', to: '/employee/payslips', icon: ReceiptText },
      { label: 'My Salary & Tax', to: '/employee/salary', icon: Wallet },
      { label: 'My Uniforms', to: '/employee/uniforms', icon: Shirt },
      { label: 'My Loans & Advances', to: '/employee/loans', icon: HandCoins },
      { label: 'My Expenses & Travel', to: '/employee/expenses', icon: Plane },
      { label: 'My Profile', to: '/employee/profile', icon: UserRound },
    { label: 'My Performance', to: '/employee/performance', icon: Target },
    { label: 'My Insurance', to: '/employee/insurance', icon: HeartPulse },
    { label: 'My Documents', to: '/employee/documents', icon: FolderOpen },
    { label: 'Announcements', to: '/employee/announcements', icon: Megaphone },
    { label: 'Help Desk', to: '/employee/tickets', icon: LifeBuoy },
    ] },
  ],
  EMPLOYEE: [{ label: 'Dashboard', to: '/employee', icon: LayoutDashboard }, ...employeeSelf],
}

export const navFor = (role: Role): NavItem[] => NAV[role]

export function flatten(items: NavItem[]): NavItem[] {
  return items.flatMap((i) => (i.children ? flatten(i.children) : [i]))
}

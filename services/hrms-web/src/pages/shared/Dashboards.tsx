import { useQuery } from '@tanstack/react-query'
import { CalendarClock, CalendarOff, ClipboardCheck, ClipboardList, HandCoins, LifeBuoy, Megaphone, Plane, Shirt, Target, UserCheck, UserX, Users, Wallet } from 'lucide-react'
import { useNavigate } from 'react-router-dom'
import { StatCard } from '@/components/data/StatCard'
import { PageHeader } from '@/components/layout/PageHeader'
import { Card, CardBody, CardHeader } from '@/components/ui/Card'
import { StatusBadge } from '@/components/ui/Badge'
import { useAuth } from '@/lib/auth/AuthContext'
import { leaveApi } from '@/lib/api/endpoints'
import { reportsApi, type DashboardSummary } from '@/lib/api/reports'
import { fmtDate } from '@/lib/format'
import { fmtPaise, monthLabel } from '@/lib/money'
import { Progress } from '@/pages/people/shared'
import { CheckInCard } from '../employee/CheckInCard'
import { BalanceCards } from '../employee/BalanceCards'

const ic = 'size-7'
const grid = 'grid grid-cols-1 gap-x-4 gap-y-8 pt-6 sm:grid-cols-2 xl:grid-cols-4'

function useSummary() {
  return useQuery({ queryKey: ['dashboard', 'summary'], queryFn: reportsApi.summary, refetchInterval: 60_000 })
}

function AttendanceBreakdown({ a, title }: { a: NonNullable<DashboardSummary['attendance']>; title: string }) {
  const items: [string, number, string][] = [['Present', a.present, 'text-success'], ['Half day', a.half_day, 'text-success'], ['Late', a.late, 'text-warning'], ['Absent', a.absent, 'text-danger'],
    ['Auto-absent', a.auto_absent, 'text-danger'], ['On leave', a.on_leave, 'text-info'], ['Not checked in', a.not_checked_in, 'text-ink-muted']]
  return (
    <Card><CardHeader title={title} subtitle={`${a.total_workforce} working today`} /><CardBody>
      <ul className="grid grid-cols-2 gap-3 sm:grid-cols-4 xl:grid-cols-7">
        {items.map(([l, n, tone]) => <li key={l} className="rounded border border-line-soft p-3 text-center"><p className={`text-h6 font-medium tabular-nums ${tone}`}>{n}</p><p className="text-caption text-ink-muted">{l}</p></li>)}
      </ul></CardBody></Card>
  )
}

function AppraisalCard({ s }: { s: DashboardSummary }) {
  const nav = useNavigate()
  const a = s.appraisal
  if (!a) return null
  const pct = a.total ? Math.round((a.completed / a.total) * 100) : 0
  return (
    <Card><CardHeader title="Appraisal progress" subtitle={a.cycle} action={<button type="button" className="text-small text-primary hover:underline" onClick={() => nav(s.role === 'COMPANY_ADMIN' ? '/admin/performance' : '/supervisor/performance')}>Open</button>} />
      <CardBody className="space-y-2"><Progress pct={pct} label="Appraisals completed" />
        <p className="text-small text-ink-muted">{a.completed} of {a.total} completed · {a.pending_self} awaiting self review · {a.pending_manager} awaiting manager</p></CardBody></Card>
  )
}

/** Admin and supervisor dashboards share one body: scope comes from the backend (everyone vs. own team). */
export function ManagerDashboard({ base }: { base: '/admin' | '/supervisor' }) {
  const { user } = useAuth()
  const nav = useNavigate()
  const q = useSummary()
  const s = q.data
  const a = s?.attendance
  const ap = s?.approvals
  const admin = base === '/admin'
  const loading = q.isLoading
  const money = (n: number | undefined, to: string, label: string, icon: JSX.Element, hint?: string) => (
    <StatCard label={label} value={n ?? 0} tone={n ? 'warning' : 'info'} icon={icon} loading={loading} hint={hint} onClick={() => nav(to)} />)
  return (
    <>
      <PageHeader title={admin ? 'Admin Dashboard' : 'Supervisor Dashboard'} subtitle={`Welcome, ${user?.full_name}${s ? ` · ${fmtDate(s.as_of)}` : ''}`} />
      <div className={grid}>
        <StatCard label={admin ? 'Active employees' : 'My team'} value={admin ? s?.headcount?.active ?? 0 : s?.team_size ?? 0} icon={<Users className={ic} />} loading={loading}
          hint={admin ? `${s?.headcount?.on_notice ?? 0} on notice` : undefined} onClick={() => nav(admin ? '/admin/employees' : '/supervisor/team')} />
        <StatCard label="Present today" value={(a?.present ?? 0) + (a?.half_day ?? 0)} tone="success" icon={<UserCheck className={ic} />} loading={loading} hint={`${a?.late ?? 0} late`} onClick={() => nav(`${base}/attendance`)} />
        <StatCard label="Absent today" value={(a?.absent ?? 0) + (a?.auto_absent ?? 0)} tone="danger" icon={<UserX className={ic} />} loading={loading} hint={`${a?.auto_absent ?? 0} auto-absent`} onClick={() => nav(`${base}/attendance`)} />
        <StatCard label="On leave today" value={a?.on_leave ?? 0} tone="info" icon={<CalendarOff className={ic} />} loading={loading} onClick={() => nav(`${base}/attendance`)} />
      </div>

      <h2 className="pt-8 text-h6">Needs your action</h2>
      <div className={grid.replace('pt-6', 'pt-5')}>
        {money(ap?.leaves, `${base}/approvals`, 'Leave requests', <CalendarClock className={ic} />)}
        {money(ap?.regularizations, `${base}/approvals`, 'Regularizations', <ClipboardCheck className={ic} />)}
        {money((ap?.loans ?? 0) + (ap?.advances ?? 0), admin ? '/admin/finance/loans' : '/supervisor/finance', 'Loans & advances', <HandCoins className={ic} />, `${ap?.loans ?? 0} loans · ${ap?.advances ?? 0} advances`)}
        {money(ap?.expenses, admin ? '/admin/finance/expenses' : '/supervisor/finance', 'Expense claims', <Plane className={ic} />)}
        {admin && money(ap?.replacements, '/admin/inventory/requests', 'Uniform replacements', <Shirt className={ic} />)}
        {admin && money(ap?.open_tickets, '/admin/tickets', 'Open HR tickets', <LifeBuoy className={ic} />)}
      </div>

      <div className="grid grid-cols-1 gap-4 pt-8 xl:grid-cols-2 [&>*]:min-w-0">
        {a && <AttendanceBreakdown a={a} title={admin ? 'Attendance today' : 'Team attendance today'} />}
        {admin && s?.payroll && (
          <Card><CardHeader title="Latest payroll" subtitle={monthLabel(s.payroll.month, s.payroll.year)} action={<StatusBadge status={s.payroll.status} />} />
            <CardBody>
              <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4">
                <div><dt className="text-caption text-ink-muted">Employees</dt><dd className="text-h6">{s.payroll.employees}</dd></div>
                <div><dt className="text-caption text-ink-muted">Gross</dt><dd className="text-h6 tabular-nums">{fmtPaise(s.payroll.gross_paise)}</dd></div>
                <div><dt className="text-caption text-ink-muted">Deductions</dt><dd className="text-h6 tabular-nums">{fmtPaise(s.payroll.deductions_paise)}</dd></div>
                <div><dt className="text-caption text-ink-muted">Net pay</dt><dd className="text-h6 tabular-nums">{fmtPaise(s.payroll.net_paise)}</dd></div>
              </dl>
              <button type="button" className="mt-3 inline-flex min-h-8 items-center text-small text-primary hover:underline" onClick={() => nav('/admin/payroll/runs')}>Open payroll runs</button></CardBody></Card>)}
        {s && <AppraisalCard s={s} />}
      </div>
      {!admin && <div className="mt-6"><CheckInCard /></div>}
    </>
  )
}

export function EmployeeDashboard() {
  const { user } = useAuth()
  const nav = useNavigate()
  const q = useSummary()
  const s = q.data
  const bal = useQuery({ queryKey: ['leave', 'balances', 'me'], queryFn: () => leaveApi.balances() })
  const loading = q.isLoading
  return (
    <>
      <PageHeader title="My Dashboard" subtitle={`Welcome, ${user?.full_name}`} />
      <div className="space-y-4">
        <CheckInCard />
        <div className={grid.replace('pt-6', 'pt-4')}>
          <StatCard label="Loan outstanding" value={fmtPaise(s?.loan_outstanding_paise ?? 0)} icon={<Wallet className={ic} />} loading={loading} onClick={() => nav('/employee/loans')} />
          <StatCard label="Pending expense claims" value={s?.pending_expense_claims ?? 0} tone="info" icon={<Plane className={ic} />} loading={loading} onClick={() => nav('/employee/expenses')} />
          <StatCard label="Urgent announcements" value={s?.urgent_announcements ?? 0} tone={s?.urgent_announcements ? 'danger' : 'info'} icon={<Megaphone className={ic} />} loading={loading} onClick={() => nav('/employee/announcements')} />
          <StatCard label="Open HR tickets" value={s?.open_tickets ?? 0} tone={s?.open_tickets ? 'warning' : 'info'} icon={<LifeBuoy className={ic} />} loading={loading} onClick={() => nav('/employee/tickets')} />
        </div>
        <Card><CardHeader title="Leave balances" action={<button className="inline-flex min-h-8 items-center text-small text-primary hover:underline" onClick={() => nav('/employee/leave')}><CalendarClock className="mr-1 inline size-4" />Apply</button>} />
          <CardBody><BalanceCards items={bal.data?.items} loading={bal.isLoading} /></CardBody></Card>
        <div className="flex flex-wrap gap-4 text-small">
          <button type="button" className="inline-flex min-h-8 items-center gap-1 text-primary hover:underline" onClick={() => nav('/employee/performance')}><Target className="size-4" />My goals & appraisal</button>
          <button type="button" className="inline-flex min-h-8 items-center gap-1 text-primary hover:underline" onClick={() => nav('/employee/payslips?tab=annual')}><ClipboardList className="size-4" />Annual statement & Form 16</button>
        </div>
      </div>
    </>
  )
}

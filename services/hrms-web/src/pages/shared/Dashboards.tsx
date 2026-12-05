import { useQuery } from '@tanstack/react-query'
import { CalendarClock, ClipboardCheck, HandCoins, Plane, UserCheck, UserX, Users } from 'lucide-react'
import { useNavigate } from 'react-router-dom'
import { StatCard } from '@/components/data/StatCard'
import { PageHeader } from '@/components/layout/PageHeader'
import { useAuth } from '@/lib/auth/AuthContext'
import { attendanceApi, employeeApi, leaveApi } from '@/lib/api/endpoints'
import { Card, CardBody, CardHeader } from '@/components/ui/Card'
import { CheckInCard } from '../employee/CheckInCard'
import { BalanceCards } from '../employee/BalanceCards'
import { todayIso } from '@/lib/format'
import { financeApi } from '@/lib/api/finance'

const ic = 'size-7'

/** Admin and supervisor dashboards share one body: scope comes from the backend (everyone vs. own team). */
export function ManagerDashboard({ base }: { base: '/admin' | '/supervisor' }) {
  const { user } = useAuth()
  const nav = useNavigate()
  const day = todayIso()
  const emps = useQuery({ queryKey: ['employees', 'list', 'ACTIVE', ''], queryFn: () => employeeApi.list({ status: 'ACTIVE', page_size: 100 }) })
  const att = useQuery({ queryKey: ['attendance', 'team', day, day], queryFn: () => attendanceApi.team({ from: day, to: day }) })
  const leave = useQuery({ queryKey: ['leave', 'PENDING', 'queue'], queryFn: () => leaveApi.list({ status: 'PENDING' }) })
  const regs = useQuery({ queryKey: ['regs', 'PENDING', 'queue'], queryFn: () => attendanceApi.regs({ status: 'PENDING' }) })
  const scope = base === '/admin' ? 'admin' : 'team'
  const waiting = base === '/admin' ? 'PENDING_ADMIN' : 'PENDING_SUPERVISOR'
  const loans = useQuery({ queryKey: ['fin', 'loans', scope, waiting], queryFn: () => financeApi.loans(scope, waiting) })
  const claims = useQuery({ queryKey: ['fin', 'claims', scope, waiting], queryFn: () => financeApi.claims(scope, waiting) })
  const advs = useQuery({ queryKey: ['fin', 'advances', scope, waiting], queryFn: () => financeApi.advances(scope, waiting) })
  const present = att.data?.items.filter((r) => r.status === 'PRESENT' || r.status === 'HALF_DAY').length ?? 0
  const absent = att.data?.items.filter((r) => r.status === 'ABSENT' || r.status === 'AUTO_ABSENT').length ?? 0
  const pending = (leave.data?.items.length ?? 0) + (regs.data?.items.length ?? 0)
  return (
    <>
      <PageHeader title={base === '/admin' ? 'Admin Dashboard' : 'Supervisor Dashboard'} subtitle={`Welcome, ${user?.full_name}`} />
      <div className="grid gap-x-4 gap-y-8 pt-6 sm:grid-cols-2 xl:grid-cols-4">
        <StatCard label={base === '/admin' ? 'Active employees' : 'My team'} value={emps.data?.total ?? 0} icon={<Users className={ic} />} loading={emps.isLoading} onClick={() => nav(base === '/admin' ? '/admin/employees' : '/supervisor/team')} />
        <StatCard label="Present today" value={present} tone="success" icon={<UserCheck className={ic} />} loading={att.isLoading} onClick={() => nav(`${base}/attendance`)} />
        <StatCard label="Absent today" value={absent} tone="danger" icon={<UserX className={ic} />} loading={att.isLoading} onClick={() => nav(`${base}/attendance`)} />
        <StatCard label="Pending approvals" value={pending} tone="warning" icon={<ClipboardCheck className={ic} />} loading={leave.isLoading || regs.isLoading} hint={`${leave.data?.items.length ?? 0} leave · ${regs.data?.items.length ?? 0} regularization`} onClick={() => nav(`${base}/approvals`)} />
      </div>
      <div className="grid gap-x-4 gap-y-8 pt-8 sm:grid-cols-2">
        <StatCard label="Pending loans & advances" value={loans.data?.items.length ?? 0} tone="info" icon={<HandCoins className={ic} />} loading={loans.isLoading} onClick={() => nav(base === '/admin' ? '/admin/finance/loans' : '/supervisor/finance')} />
        <StatCard label="Pending expenses & travel" value={(claims.data?.items.length ?? 0) + (advs.data?.items.length ?? 0)} tone="info" icon={<Plane className={ic} />} loading={claims.isLoading || advs.isLoading}
          hint={`${claims.data?.items.length ?? 0} claims · ${advs.data?.items.length ?? 0} program advances`} onClick={() => nav(base === '/admin' ? '/admin/finance/expenses' : '/supervisor/finance')} />
      </div>
      {base === '/supervisor' && <div className="mt-6"><CheckInCard /></div>}
    </>
  )
}

export function EmployeeDashboard() {
  const { user } = useAuth()
  const bal = useQuery({ queryKey: ['leave', 'balances', 'me'], queryFn: () => leaveApi.balances() })
  const nav = useNavigate()
  return (
    <>
      <PageHeader title="My Dashboard" subtitle={`Welcome, ${user?.full_name}`} />
      <div className="space-y-4">
        <CheckInCard />
        <Card><CardHeader title="Leave balances" action={<button className="text-small text-primary hover:underline" onClick={() => nav('/employee/leave')}><CalendarClock className="mr-1 inline size-4" />Apply</button>} />
          <CardBody><BalanceCards items={bal.data?.items} loading={bal.isLoading} /></CardBody></Card>
      </div>
    </>
  )
}

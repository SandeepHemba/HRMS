import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowRightLeft, KeyRound, Pencil } from 'lucide-react'
import { useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { z } from 'zod'
import { Badge, StatusBadge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { Card, CardBody, CardHeader } from '@/components/ui/Card'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { EmptyState } from '@/components/ui/EmptyState'
import { Modal } from '@/components/ui/Modal'
import { PageLoader } from '@/components/ui/Skeleton'
import { useToast } from '@/components/ui/Toast'
import { FormBuilder } from '@/components/data/Form'
import { Can } from '@/components/layout/RoleGuard'
import { PageHeader } from '@/components/layout/PageHeader'
import { employeeApi, leaveApi } from '@/lib/api/endpoints'
import type { EmployeeCreated, EmployeeStatus } from '@/lib/api/types'
import { fmtDate, fullName, todayIso } from '@/lib/format'
import { useAuth } from '@/lib/auth/AuthContext'
import { BalanceAdjustModal } from '../admin/BalanceAdjustModal'
import { TempPasswordModal } from '../admin/EmployeeFormPage'
import { BalanceCards } from '../employee/BalanceCards'
import { MovementTimeline, RecordMovementModal } from './EmployeeMovements'
import { StatutoryBankCard, TwoFactorCard } from './SelfSecurityCards'

const statusSchema = z.object({ status: z.enum(['ACTIVE', 'ON_NOTICE', 'SUSPENDED', 'EXITED']), exit_date: z.string().optional(), reason: z.string().trim().max(500).optional() })
  .refine((v) => v.status === 'ACTIVE' || (v.reason?.length ?? 0) >= 5, { path: ['reason'], message: 'Give a reason (at least 5 characters)' })
  .refine((v) => v.status !== 'EXITED' || !!v.exit_date, { path: ['exit_date'], message: 'Exit date is required' })
type SF = z.infer<typeof statusSchema>

const Row = ({ k, v }: { k: string; v?: string | null }) => <div><dt className="text-small text-ink-muted">{k}</dt><dd className="text-body font-medium">{v || '—'}</dd></div>

/** Own profile (`/employee/profile`) or, for admins, any employee by id. */
export function ProfilePage({ self, base = '/admin/employees' }: { self?: boolean; base?: string }) {
  const { id } = useParams()
  const nav = useNavigate()
  const qc = useQueryClient()
  const toast = useToast()
  const [statusOpen, setStatusOpen] = useState(false)
  const [resetOpen, setResetOpen] = useState(false)
  const [temp, setTemp] = useState<EmployeeCreated | null>(null)
  const [adjusting, setAdjusting] = useState(false)
  const [moving, setMoving] = useState(false)
  const isAdmin = useAuth().user?.role === 'COMPANY_ADMIN'
  const q = useQuery({ queryKey: ['employees', self ? 'me' : id], queryFn: () => (self ? employeeApi.me() : employeeApi.get(id!)) })
  const e = q.data
  const bal = useQuery({ queryKey: ['leave', 'balances', e?.id], queryFn: () => leaveApi.balances(self ? undefined : e!.id), enabled: !!e })
  const setStatus = useMutation({
    mutationFn: (v: SF) => employeeApi.setStatus(e!.id, { status: v.status as EmployeeStatus, exit_date: v.exit_date || undefined, reason: v.reason || undefined }),
    onSuccess: () => { toast.success('Status updated'); setStatusOpen(false); void qc.invalidateQueries({ queryKey: ['employees'] }) },
  })
  const reset = useMutation({ mutationFn: () => employeeApi.resetPassword(e!.id), onSuccess: (r) => { setResetOpen(false); setTemp(r) }, onError: toast.error })
  if (q.isLoading) return <PageLoader />
  if (!e) {
    return (
      <>
        <PageHeader title={self ? 'My Profile' : 'Employee'} crumbs={self ? [] : [{ label: 'Employees', to: base }]} />
        <Card><EmptyState title="Employee not found or access denied" description="The record does not exist, or your role cannot open it."
          action={self ? undefined : <Button variant="outlined" onClick={() => nav(base)}>Back to the list</Button>} /></Card>
      </>
    )
  }
  return (
    <>
      <PageHeader title={self ? 'My Profile' : fullName(e)} crumbs={self ? [] : [{ label: 'Employees', to: base }]} subtitle={e.emp_code}
        actions={<Can roles={['COMPANY_ADMIN']}>{!self && <>
          <Button variant="outlined" icon={<Pencil className="size-4" />} onClick={() => nav(`${base}/${e.id}/edit`)}>Edit</Button>
          {e.status !== 'EXITED' && <Button variant="outlined" icon={<ArrowRightLeft className="size-4" />} onClick={() => setMoving(true)}>Record Transfer / Promotion</Button>}
          <Button variant="outlined" icon={<KeyRound className="size-4" />} onClick={() => setResetOpen(true)}>Reset password</Button>
          <Button onClick={() => setStatusOpen(true)}>Change status</Button></>}</Can>} />
      <div className="grid gap-4 lg:grid-cols-3">
        <Card className="lg:col-span-2">
          <CardHeader title="Details" action={<StatusBadge status={e.status} />} />
          <CardBody>
            <dl className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
              <Row k="Employee ID" v={e.emp_code} /><Row k="Name" v={fullName(e)} /><Row k="Role" v={e.role.replace('_', ' ').toLowerCase()} />
              <Row k="Email" v={e.email} /><Row k="Mobile" v={e.mobile} /><Row k="Gender" v={e.gender?.toLowerCase()} />
              <Row k="Date of birth" v={e.dob && fmtDate(e.dob)} /><Row k="Date of joining" v={fmtDate(e.doj)} /><Row k="Department" v={e.department} />
              <Row k="Designation" v={e.designation} /><Row k="Location" v={e.location} /><Row k="Project" v={e.project_code ? `${e.project_code} · ${e.project}` : undefined} /><Row k="Shift" v={e.shift} />
              <Row k="Reports to" v={e.supervisor_name && `${e.supervisor_name} (${e.supervisor_code})`} />
              {e.exit_date && <Row k="Exit date" v={fmtDate(e.exit_date)} />}{e.exit_reason && <Row k="Exit reason" v={e.exit_reason} />}
            </dl>
            <div className="mt-4"><Badge tone={e.account_status === 'ACTIVE' ? 'success' : 'warning'}>Account {e.account_status.toLowerCase()}</Badge></div>
          </CardBody>
        </Card>
        <Card><CardHeader title="Leave balances" action={isAdmin && !self ? <Button size="sm" variant="text" onClick={() => setAdjusting(true)}>Adjust</Button> : undefined} />
          <CardBody><BalanceCards items={bal.data?.items} loading={bal.isLoading} compact /></CardBody></Card>
        <MovementTimeline who={self ? 'me' : e.id} />
        {self && <><StatutoryBankCard /><TwoFactorCard /></>}
      </div>
      <Modal open={statusOpen} onClose={() => setStatusOpen(false)} title="Change status"
        footer={<><Button variant="text" onClick={() => setStatusOpen(false)}>Cancel</Button><Button type="submit" form="status-form" loading={setStatus.isPending}>Update</Button></>}>
        {statusOpen && <FormBuilder<SF> id="status-form" hideActions columns={1} schema={statusSchema} defaultValues={{ status: e.status, exit_date: todayIso(), reason: '' }} onSubmit={(v) => setStatus.mutateAsync(v)}
          fields={[{ name: 'status', label: 'Status', kind: 'select', required: true, options: ['ACTIVE', 'ON_NOTICE', 'SUSPENDED', 'EXITED'].map((s) => ({ value: s, label: s.replace('_', ' ').toLowerCase() })) },
            { name: 'exit_date', label: 'Exit date', kind: 'date', hint: 'Only used for exits' }, { name: 'reason', label: 'Reason', kind: 'textarea', rows: 2, hint: 'Required unless reactivating' }]} />}
      </Modal>
      <ConfirmDialog open={resetOpen} title="Reset password?" message="A new temporary password is generated and every active session of this employee is signed out." confirmLabel="Reset"
        loading={reset.isPending} onCancel={() => setResetOpen(false)} onConfirm={() => reset.mutate()} />
      {moving && <RecordMovementModal employee={e} onClose={() => setMoving(false)} />}
      {adjusting && <BalanceAdjustModal employeeId={e.id} onClose={() => setAdjusting(false)} />}
      <TempPasswordModal result={temp} onClose={() => setTemp(null)} />
    </>
  )
}

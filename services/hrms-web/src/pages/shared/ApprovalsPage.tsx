import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Check, X } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { StatusBadge } from '@/components/ui/Badge'
import { Button, IconButton } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { Select } from '@/components/ui/Select'
import { Tabs } from '@/components/ui/Tabs'
import { useToast } from '@/components/ui/Toast'
import { DataTable } from '@/components/data/DataTable'
import { PageHeader } from '@/components/layout/PageHeader'
import { attendanceApi, leaveApi } from '@/lib/api/endpoints'
import type { LeaveApplication, Regularization } from '@/lib/api/types'
import { useAuth } from '@/lib/auth/AuthContext'
import { fmtDate, fmtTime } from '@/lib/format'
import { LeaveTrail, leaveTrail } from './LeaveTrail'

type Target = { kind: 'leave'; row: LeaveApplication; approve: boolean } | { kind: 'reg'; row: Regularization; approve: boolean }

/** Pending leave + regularization queue; identical for supervisors (their team) and admins (everyone). */
export function ApprovalsPage() {
  const qc = useQueryClient()
  const [query] = useSearchParams()
  const toast = useToast()
  const [status, setStatus] = useState('PENDING')
  const [target, setTarget] = useState<Target | null>(null)
  const isAdmin = useAuth().user?.role === 'COMPANY_ADMIN'
  const [cancelling, setCancelling] = useState<LeaveApplication | null>(null)
  const cancelLeave = useMutation({
    mutationFn: ({ id, reason }: { id: string; reason: string }) => leaveApi.cancel(id, reason),
    onSuccess: () => { toast.success('Leave cancelled'); setCancelling(null); void qc.invalidateQueries({ queryKey: ['leave'] }) },
    onError: toast.error,
  })
  const leave = useQuery({ queryKey: ['leave', status, 'queue'], queryFn: () => leaveApi.list({ status: status || undefined }) })
  const regs = useQuery({ queryKey: ['regs', status, 'queue'], queryFn: () => attendanceApi.regs({ status: status || undefined }) })
  const decide = useMutation({
    mutationFn: async ({ t, remarks }: { t: Target; remarks: string }): Promise<unknown> => t.kind === 'leave' ? leaveApi.decide(t.row.id, t.approve, remarks || undefined) : attendanceApi.decideReg(t.row.id, t.approve, remarks || undefined),
    onSuccess: (_, { t }) => { toast.success(t.approve ? 'Approved' : 'Rejected'); setTarget(null); void qc.invalidateQueries({ queryKey: ['leave'] }); void qc.invalidateQueries({ queryKey: ['regs'] }) },
    onError: toast.error,
  })
  const who = { id: 'who', header: 'Employee', accessorFn: (r: { emp_code?: string; employee_name?: string }) => `${r.employee_name ?? ''} (${r.emp_code ?? ''})`, meta: { filter: 'text' as const } }
  const leaveCols = useMemo<ColumnDef<LeaveApplication>[]>(() => [who, { accessorKey: 'leave_type', header: 'Type' },
    { accessorKey: 'from_date', header: 'From', cell: (c) => fmtDate(c.getValue<string>()) }, { accessorKey: 'to_date', header: 'To', cell: (c) => fmtDate(c.getValue<string>()) },
    { accessorKey: 'days', header: 'Days' }, { accessorKey: 'reason', header: 'Reason' }, { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
    { id: 'trail', header: 'History', accessorFn: (r) => leaveTrail(r).join('; '), cell: (c) => <LeaveTrail row={c.row.original} /> }], []) // eslint-disable-line react-hooks/exhaustive-deps
  const regCols = useMemo<ColumnDef<Regularization>[]>(() => [who, { accessorKey: 'business_date', header: 'Date', cell: (c) => fmtDate(c.getValue<string>()) },
    { accessorKey: 'req_in', header: 'In', cell: (c) => fmtTime(c.getValue<string>()) }, { accessorKey: 'req_out', header: 'Out', cell: (c) => fmtTime(c.getValue<string>()) },
    { accessorKey: 'reason', header: 'Reason' }, { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> }], []) // eslint-disable-line react-hooks/exhaustive-deps
  const actions = (kind: 'leave' | 'reg') => (r: LeaveApplication | Regularization) => r.status === 'PENDING' ? (
    <>
      <IconButton label="Approve" onClick={() => setTarget({ kind, row: r, approve: true } as Target)}><Check className="size-4 text-success" /></IconButton>
      <IconButton label="Reject" onClick={() => setTarget({ kind, row: r, approve: false } as Target)}><X className="size-4 text-danger" /></IconButton>
    </>) : isAdmin && kind === 'leave' && r.status === 'APPROVED' ? (
    <Button size="sm" variant="outlined" onClick={() => setCancelling(r as LeaveApplication)}>Cancel leave</Button>
  ) : null
  const filter = <Select label="Status" value={status} onChange={(e) => setStatus(e.target.value)} placeholder="All" wrapperClassName="w-full sm:w-40" options={['PENDING', 'APPROVED', 'REJECTED', 'CANCELLED'].map((v) => ({ value: v, label: v.toLowerCase() }))} />
  return (
    <>
      <PageHeader title="Approvals" crumbs={[{ label: 'Workflow' }]} />
      <Tabs key={query.get('tab') ?? 'leave'} initial={query.get('tab') === 'reg' ? 'reg' : 'leave'} tabs={[
        { id: 'leave', label: 'Leave', badge: status === 'PENDING' ? leave.data?.items.length : undefined, content: <DataTable<LeaveApplication> columns={leaveCols} data={leave.data?.items ?? []} loading={leave.isLoading} getRowId={(r) => r.id} toolbar={filter} rowActions={actions('leave') as (r: LeaveApplication) => React.ReactNode} exportName="Leave requests" emptyTitle="No leave requests" /> },
        { id: 'reg', label: 'Regularization', badge: status === 'PENDING' ? regs.data?.items.length : undefined, content: <DataTable<Regularization> columns={regCols} data={regs.data?.items ?? []} loading={regs.isLoading} getRowId={(r) => r.id} toolbar={filter} rowActions={actions('reg') as (r: Regularization) => React.ReactNode} exportName="Regularizations" emptyTitle="No regularization requests" /> },
      ]} />
      <ConfirmDialog open={!!target} title={target?.approve ? 'Approve request?' : 'Reject request?'} confirmLabel={target?.approve ? 'Approve' : 'Reject'}
        reasonLabel={target?.approve ? 'Remarks (optional)' : 'Reason for rejection'} reasonMin={target?.approve ? 0 : 3}
        loading={decide.isPending} onCancel={() => setTarget(null)} onConfirm={(remarks) => decide.mutate({ t: target!, remarks })} />
      <ConfirmDialog open={!!cancelling} title="Cancel this approved leave?" confirmLabel="Cancel leave" reasonLabel="Cancellation reason" reasonMin={3}
        message={cancelling ? `${cancelling.employee_name}: ${cancelling.leave_type}, ${fmtDate(cancelling.from_date)} to ${fmtDate(cancelling.to_date)}. The days go back to the balance.` : ''}
        loading={cancelLeave.isPending} onCancel={() => setCancelling(null)} onConfirm={(reason) => cancelLeave.mutate({ id: cancelling!.id, reason })} />
    </>
  )
}

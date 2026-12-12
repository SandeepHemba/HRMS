import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { useMemo, useState } from 'react'
import { useWatch } from 'react-hook-form'
import { z } from 'zod'
import { StatusBadge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { Card, CardBody, CardHeader } from '@/components/ui/Card'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { Modal } from '@/components/ui/Modal'
import { useToast } from '@/components/ui/Toast'
import { DataTable } from '@/components/data/DataTable'
import { Form, FormField, applyServerErrors, useZodForm } from '@/components/data/Form'
import { PageHeader } from '@/components/layout/PageHeader'
import { leaveApi } from '@/lib/api/endpoints'
import type { LeaveApplication } from '@/lib/api/types'
import { fmtDate } from '@/lib/format'
import { LeaveTrail, leaveTrail } from '../shared/LeaveTrail'
import { BalanceCards } from './BalanceCards'

const schema = z.object({
  leave_type_id: z.string().min(1, 'Select a leave type'), from_date: z.string().min(1, 'Required'), to_date: z.string().optional(),
  half_day: z.string().optional(), reason: z.string().trim().min(3, 'Give a reason').max(500),
}).refine((v) => !v.to_date || v.to_date >= v.from_date, { path: ['to_date'], message: 'Must be on or after the start date' })
type F = z.infer<typeof schema>

function ApplyModal({ open, onClose }: { open: boolean; onClose: () => void }) {
  const qc = useQueryClient()
  const toast = useToast()
  const types = useQuery({ queryKey: ['leave', 'types'], queryFn: leaveApi.types })
  const bal = useQuery({ queryKey: ['leave', 'balances', 'me'], queryFn: () => leaveApi.balances(), enabled: open })
  const avail = (id: string) => bal.data?.items.find((b) => b.leave_type_id === id)
  const form = useZodForm<F>(schema, { leave_type_id: '', from_date: '', to_date: '', half_day: '', reason: '' })
  const v = useWatch({ control: form.control })
  const ready = !!v.leave_type_id && !!v.from_date && (!v.to_date || v.to_date >= v.from_date)
  const preview = useQuery({
    queryKey: ['leave', 'preview', v.leave_type_id, v.from_date, v.to_date, v.half_day], enabled: ready, retry: false,
    queryFn: () => leaveApi.preview({ leave_type_id: v.leave_type_id!, from_date: v.from_date!, to_date: v.to_date || undefined, half_day: v.half_day || undefined }),
  })
  const apply = useMutation({
    mutationFn: (f: F) => leaveApi.apply({ ...f, to_date: f.to_date || undefined, half_day: f.to_date && f.to_date !== f.from_date ? undefined : f.half_day || undefined }),
    onSuccess: () => { toast.success('Leave applied'); form.reset(); onClose(); void qc.invalidateQueries({ queryKey: ['leave'] }) },
    onError: (e) => { if (!applyServerErrors(form, e)) toast.error(e) },
  })
  const sel = types.data?.items.find((t) => t.id === v.leave_type_id)
  const single = !v.to_date || v.to_date === v.from_date
  const close = () => { form.reset(); onClose() }
  return (
    <Modal open={open} onClose={close} title="Apply for leave"
      footer={<><Button variant="text" onClick={close}>Cancel</Button><Button type="submit" form="leave-form" loading={apply.isPending} disabled={preview.isError}>Apply</Button></>}>
      <Form id="leave-form" form={form} onSubmit={(f) => apply.mutate(f)} className="grid gap-4 sm:grid-cols-2">
        <FormField<F> name="leave_type_id" label="Leave type" kind="select" required full options={(types.data?.items ?? []).filter((t) => t.active).map((t) => { const b = avail(t.id); return { value: t.id, label: b?.tracked ? `${t.name} (${b.balance} ${b.balance === 1 ? 'day' : 'days'} available)` : t.name } })} />
        <FormField<F> name="from_date" label="From" kind="date" required />
        <FormField<F> name="to_date" label="To" kind="date" hint="Leave empty for a single day" />
        {sel?.half_day_allowed && single && <FormField<F> name="half_day" label="Half day" kind="select" placeholder="Full day" full options={[{ value: 'FIRST', label: 'First half' }, { value: 'SECOND', label: 'Second half' }]} />}
        <FormField<F> name="reason" label="Reason" kind="textarea" required full rows={3} />
        <div className="rounded border border-line bg-primary-50 px-3 py-2 text-small sm:col-span-2" aria-live="polite">
          {!ready ? 'Pick a type and dates to preview the days.' : preview.isFetching ? 'Calculating…' : preview.isError ? <span className="text-danger">{(preview.error as Error).message}</span> :
            preview.data && <>This request counts as <b>{preview.data.days}</b> day(s){preview.data.tracked && preview.data.remaining !== undefined && <> · balance after: <b>{preview.data.remaining}</b></>}.</>}
        </div>
      </Form>
    </Modal>
  )
}

export function MyLeavePage() {
  const qc = useQueryClient()
  const toast = useToast()
  const [apply, setApply] = useState(false)
  const [cancel, setCancel] = useState<LeaveApplication | null>(null)
  const bal = useQuery({ queryKey: ['leave', 'balances', 'me'], queryFn: () => leaveApi.balances() })
  const apps = useQuery({ queryKey: ['leave', 'mine'], queryFn: () => leaveApi.list({ mine: true }) })
  const cancelM = useMutation({ mutationFn: ({ a, r }: { a: LeaveApplication; r: string }) => leaveApi.cancel(a.id, r || undefined), onSuccess: () => { toast.success('Leave cancelled'); setCancel(null); void qc.invalidateQueries({ queryKey: ['leave'] }) }, onError: toast.error })
  const cols = useMemo<ColumnDef<LeaveApplication>[]>(() => [
    { accessorKey: 'leave_type', header: 'Type' },
    { accessorKey: 'from_date', header: 'From', cell: (c) => fmtDate(c.getValue<string>()), meta: { exportValue: (r) => r.from_date } },
    { accessorKey: 'to_date', header: 'To', cell: (c) => fmtDate(c.getValue<string>()), meta: { exportValue: (r) => r.to_date } },
    { accessorKey: 'days', header: 'Days' }, { accessorKey: 'reason', header: 'Reason' },
    { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
    { id: 'trail', header: 'History', accessorFn: (r) => leaveTrail(r).join('; '), cell: (c) => <LeaveTrail row={c.row.original} /> },
  ], [])
  return (
    <>
      <PageHeader title="My Leave" crumbs={[{ label: 'Self service' }]} actions={<Button onClick={() => setApply(true)}>Apply for leave</Button>} />
      <div className="space-y-4">
        <Card><CardHeader title={`Balances ${bal.data?.year ?? ''}`} /><CardBody><BalanceCards items={bal.data?.items} loading={bal.isLoading} /></CardBody></Card>
        <DataTable<LeaveApplication> columns={cols} data={apps.data?.items ?? []} loading={apps.isLoading} getRowId={(r) => r.id} exportName="My leave"
          rowActions={(r) => (r.status === 'PENDING' || r.status === 'APPROVED') ? <Button variant="text" size="sm" onClick={() => setCancel(r)}>Cancel</Button> : null} />
      </div>
      <ApplyModal open={apply} onClose={() => setApply(false)} />
      <ConfirmDialog open={!!cancel} title="Cancel this leave?" confirmLabel="Cancel leave" reasonLabel="Reason (optional)" loading={cancelM.isPending} onCancel={() => setCancel(null)} onConfirm={(r) => cancelM.mutate({ a: cancel!, r })} />
    </>
  )
}

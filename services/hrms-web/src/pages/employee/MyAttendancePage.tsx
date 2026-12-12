import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { useMemo, useState } from 'react'
import { z } from 'zod'
import { StatusBadge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { Card, CardHeader } from '@/components/ui/Card'
import { DatePicker } from '@/components/ui/DatePicker'
import { Modal } from '@/components/ui/Modal'
import { useToast } from '@/components/ui/Toast'
import { DataTable } from '@/components/data/DataTable'
import { FormBuilder } from '@/components/data/Form'
import { PageHeader } from '@/components/layout/PageHeader'
import { attendanceApi } from '@/lib/api/endpoints'
import type { DayRow, Regularization } from '@/lib/api/types'
import { fmtDate, fmtMinutes, fmtTime, isoDate } from '@/lib/format'
import { SOURCE_LABEL, SourceBadge, sourceOf } from '../shared/AttendanceEntry'
import { CheckInCard } from './CheckInCard'
import { OvertimeSlotList } from '@/pages/shared/OvertimeSlots'

const WINDOW_DAYS = 14 // the server's limit for self-service requests
const WINDOW_HINT = 'Self-service regularization is limited to the last 14 days; ask your supervisor to correct older dates'
const daysAgo = (n: number) => { const d = new Date(); d.setDate(d.getDate() - n); return isoDate(d) }

const schema = z.object({ business_date: z.string().min(1, 'Pick the date').refine((v) => !v || v >= daysAgo(WINDOW_DAYS), WINDOW_HINT).refine((v) => v <= daysAgo(0), 'The date cannot be in the future'), req_in: z.string().min(1, 'Required'), req_out: z.string().min(1, 'Required'), reason: z.string().trim().min(5, 'Explain briefly (5+ characters)').max(500) })
  .refine((v) => !v.req_in || !v.req_out || new Date(v.req_out) > new Date(v.req_in), { path: ['req_out'], message: 'Must be after the in time' })
type F = z.infer<typeof schema>

const dayCols: ColumnDef<DayRow>[] = [
  { accessorKey: 'business_date', header: 'Date', cell: (c) => fmtDate(c.getValue<string>()), meta: { exportValue: (r) => r.business_date } },
  { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
  { accessorKey: 'first_in', header: 'In', cell: (c) => fmtTime(c.getValue<string>()), meta: { exportValue: (r) => fmtTime(r.first_in) } },
  { accessorKey: 'last_out', header: 'Out', cell: (c) => fmtTime(c.getValue<string>()), meta: { exportValue: (r) => fmtTime(r.last_out) } },
  { accessorKey: 'worked_min', header: 'Worked', cell: (c) => fmtMinutes(c.getValue<number>()), meta: { exportValue: (r) => fmtMinutes(r.worked_min) } },
  { accessorKey: 'late_min', header: 'Late (min)' },
  { id: 'ot', header: 'Approved OT', accessorFn: (r) => (r.approved_ot_minutes ? fmtMinutes(r.approved_ot_minutes) : '—') },
  { id: 'source', header: 'Source', accessorFn: (r) => { const s = sourceOf(r); return s ? SOURCE_LABEL[s] : '' }, cell: (c) => <SourceBadge row={c.row.original} /> },
]

export function MyAttendancePage() {
  const qc = useQueryClient()
  const toast = useToast()
  const now = new Date()
  const [from, setFrom] = useState(isoDate(new Date(now.getFullYear(), now.getMonth(), 1)))
  const [to, setTo] = useState(isoDate(now))
  const [reg, setReg] = useState(false)
  const days = useQuery({ queryKey: ['attendance', 'mine', from, to], queryFn: () => attendanceApi.mine(from, to) })
  const regs = useQuery({ queryKey: ['regs', 'mine'], queryFn: () => attendanceApi.regs({ mine: true }) })
  const inval = () => { void qc.invalidateQueries({ queryKey: ['regs'] }); void qc.invalidateQueries({ queryKey: ['attendance'] }) }
  const request = useMutation({
    mutationFn: (f: F) => attendanceApi.requestReg({ ...f, req_in: new Date(f.req_in).toISOString(), req_out: new Date(f.req_out).toISOString() }),
    onSuccess: () => { toast.success('Regularization requested'); setReg(false); inval() },
  })
  const cancel = useMutation({ mutationFn: (id: string) => attendanceApi.cancelReg(id), onSuccess: () => { toast.success('Request cancelled'); inval() }, onError: toast.error })
  const regCols = useMemo<ColumnDef<Regularization>[]>(() => [
    { accessorKey: 'business_date', header: 'Date', cell: (c) => fmtDate(c.getValue<string>()) },
    { accessorKey: 'req_in', header: 'In', cell: (c) => fmtTime(c.getValue<string>()) },
    { accessorKey: 'req_out', header: 'Out', cell: (c) => fmtTime(c.getValue<string>()) },
    { accessorKey: 'reason', header: 'Reason' },
    { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
    { accessorKey: 'remarks', header: 'Remarks' },
  ], [])
  return (
    <>
      <PageHeader title="My Attendance" crumbs={[{ label: 'Self service' }]} actions={<Button variant="outlined" onClick={() => setReg(true)}>Request regularization</Button>} />
      <div className="space-y-4">
        <CheckInCard />
        <DataTable<DayRow> columns={dayCols} data={days.data?.items ?? []} loading={days.isLoading} getRowId={(r) => r.business_date} exportName="My attendance" searchPlaceholder="Search days…"
          toolbar={<><DatePicker label="From" value={from} onChange={(e) => setFrom(e.target.value)} wrapperClassName="w-full sm:w-44" /><DatePicker label="To" value={to} onChange={(e) => setTo(e.target.value)} wrapperClassName="w-full sm:w-44" /></>} />
        <Card>
          <CardHeader title="Overtime / extra work approved for you" />
          <OvertimeSlotList from={from} to={daysAgo(-60)} />
        </Card>
        <Card>
          <CardHeader title="Regularization requests" />
          <DataTable<Regularization> columns={regCols} data={regs.data?.items ?? []} loading={regs.isLoading} getRowId={(r) => r.id}
            rowActions={(r) => r.status === 'PENDING' ? <Button variant="text" size="sm" onClick={() => cancel.mutate(r.id)}>Cancel</Button> : null} />
        </Card>
      </div>
      <Modal open={reg} onClose={() => setReg(false)} title="Request regularization"
        footer={<><Button variant="text" onClick={() => setReg(false)}>Cancel</Button><Button type="submit" form="reg-form" loading={request.isPending}>Submit</Button></>}>
        {reg && <FormBuilder<F> id="reg-form" hideActions columns={1} schema={schema} defaultValues={{ business_date: '', req_in: '', req_out: '', reason: '' }} onSubmit={(f) => request.mutateAsync(f)}
          fields={[{ name: 'business_date', label: 'Date', kind: 'date', required: true, min: daysAgo(WINDOW_DAYS), max: daysAgo(0), hint: WINDOW_HINT }, { name: 'req_in', label: 'Actual in', kind: 'datetime-local', required: true },
            { name: 'req_out', label: 'Actual out', kind: 'datetime-local', required: true }, { name: 'reason', label: 'Reason', kind: 'textarea', required: true, rows: 3 }]} />}
      </Modal>
    </>
  )
}

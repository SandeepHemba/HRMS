import { useMutation, useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { z } from 'zod'
import { FormBuilder, type FieldDef } from '@/components/data/Form'
import { DataTable } from '@/components/data/DataTable'
import { Button } from '@/components/ui/Button'
import { Modal } from '@/components/ui/Modal'
import { useToast } from '@/components/ui/Toast'
import { attendanceApi, employeeApi } from '@/lib/api/endpoints'
import type { OtSlot } from '@/lib/api/types'
import { fmtDate, fmtMinutes, fmtTime, isoDate } from '@/lib/format'

const schema = z.object({
  employee_id: z.string().min(1, 'Choose the employee'),
  date: z.string().min(1, 'Pick the date'),
  start_time: z.string().min(1, 'Required'),
  end_time: z.string().min(1, 'Required'),
  max_minutes: z.string().regex(/^\d*$/, 'Minutes, digits only').optional(),
  reason: z.string().trim().min(3, 'Give a reason (3 to 500 characters)').max(500),
})
type F = z.infer<typeof schema>

/** Approve a window of overtime / extra work for one employee-day. `team` limits the list to direct reports. */
export function AssignOvertimeDialog({ mode, onClose }: { mode: 'team' | 'admin'; onClose: () => void }) {
  const toast = useToast()
  const me = useQuery({ queryKey: ['employees', 'me'], queryFn: employeeApi.me, enabled: mode === 'team' })
  const people = useQuery({
    queryKey: ['employees', 'entry-picker', mode, me.data?.id],
    queryFn: () => employeeApi.list({ page_size: 100, status: 'ACTIVE', ...(mode === 'team' ? { supervisor_id: me.data!.id } : {}) }),
    enabled: mode === 'admin' || !!me.data,
  })
  const options = useMemo(() => (people.data?.items ?? []).filter((e) => e.id !== me.data?.id).map((e) => ({ value: e.id, label: `${e.emp_code} · ${e.first_name} ${e.last_name ?? ''}`.trim() })), [people.data, me.data])
  const save = useMutation({
    mutationFn: (f: F) => attendanceApi.assignOt({ employee_id: f.employee_id, date: f.date, start_time: f.start_time, end_time: f.end_time, max_approved_minutes: f.max_minutes ? Number(f.max_minutes) : null, reason: f.reason.trim() }),
    onSuccess: () => { toast.success('Overtime slot approved'); onClose() },
  })
  const fields: FieldDef<F>[] = [
    { name: 'employee_id', label: 'Employee', kind: 'select', options, required: true, full: true, placeholder: people.isLoading ? 'Loading…' : 'Select employee…' },
    { name: 'date', label: 'Date', kind: 'date', required: true },
    { name: 'max_minutes', label: 'Max approved minutes', kind: 'text', hint: 'Blank = the whole slot' },
    { name: 'start_time', label: 'Start time', kind: 'time', required: true },
    { name: 'end_time', label: 'End time', kind: 'time', required: true, hint: 'At or before the start means the next day' },
    { name: 'reason', label: 'Reason', kind: 'textarea', required: true, rows: 3, maxLength: 500, full: true },
  ]
  return (
    <Modal open onClose={onClose} title="Assign overtime / extra work"
      footer={<><Button variant="text" onClick={onClose}>Cancel</Button><Button type="submit" form="ot-form" loading={save.isPending}>Approve slot</Button></>}>
      <p className="mb-3 text-small text-ink-muted">Only time actually worked inside this window is paid as overtime. Without a slot, staying late adds no overtime.</p>
      <FormBuilder<F> id="ot-form" hideActions columns={2} schema={schema} fields={fields}
        defaultValues={{ employee_id: '', date: isoDate(new Date()), start_time: '', end_time: '', max_minutes: '', reason: '' }} onSubmit={(f) => save.mutateAsync(f)} />
    </Modal>
  )
}

/** Approved slots in a date range; the server scopes them to what the caller may see. */
export function OvertimeSlotList({ from, to, canCancel }: { from: string; to: string; canCancel?: boolean }) {
  const toast = useToast()
  const q = useQuery({ queryKey: ['attendance', 'ot-slots', from, to], queryFn: () => attendanceApi.otSlots(from, to) })
  const cancel = useMutation({ mutationFn: (id: string) => attendanceApi.cancelOt(id), onSuccess: () => toast.success('Slot cancelled'), onError: toast.error })
  return (
    <DataTable<OtSlot> data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} emptyTitle="No overtime slots in this period" columns={[
      { accessorKey: 'emp_code', header: 'Emp ID' }, { accessorKey: 'employee_name', header: 'Name' },
      { accessorKey: 'date', header: 'Date', cell: (c) => fmtDate(c.getValue<string>()), meta: { exportValue: (r) => fmtDate(r.date) } },
      { id: 'window', header: 'Slot', accessorFn: (r) => `${fmtTime(r.starts_at)} – ${fmtTime(r.ends_at)}` },
      { accessorKey: 'max_approved_minutes', header: 'Approved up to', cell: (c) => fmtMinutes(c.getValue<number>()), meta: { exportValue: (r) => fmtMinutes(r.max_approved_minutes) } },
      { accessorKey: 'approved_ot_minutes', header: 'Payable so far', cell: (c) => fmtMinutes(c.getValue<number>()), meta: { exportValue: (r) => fmtMinutes(r.approved_ot_minutes) } },
      { accessorKey: 'reason', header: 'Reason' },
    ]} rowActions={canCancel ? (r) => <Button size="sm" variant="text" aria-label={`Cancel overtime for ${r.employee_name} on ${fmtDate(r.date)}`} onClick={() => cancel.mutate(r.id)}>Cancel</Button> : undefined} />
  )
}

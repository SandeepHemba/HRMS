import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { BadgeCheck, Building2, FileSpreadsheet, UserCog, UserRound, UserCheck } from 'lucide-react'
import { useMemo } from 'react'
import { z } from 'zod'
import { FormBuilder, type FieldDef } from '@/components/data/Form'
import { Badge, type Tone } from '@/components/ui/Badge'
import { Modal } from '@/components/ui/Modal'
import { Button } from '@/components/ui/Button'
import { Textarea } from '@/components/ui/Input'
import { useToast } from '@/components/ui/Toast'
import { employeeApi, attendanceApi } from '@/lib/api/endpoints'
import type { AttendanceSource, ClosedPeriod, DayRow, EntryInput, EntryStatus, SettleChoice } from '@/lib/api/types'
import { fmtDate, isoDate } from '@/lib/format'
import { useState } from 'react'
import { settle, SettlementPrompt } from './SettlementPrompt'

export const SOURCE_LABEL: Record<AttendanceSource, string> = {
  EMPLOYEE_PUNCH: 'Employee Punch', SUPERVISOR_ENTRY: 'Supervisor Entry', CLIENT_IMPORT: 'Client Import', ADMIN_OVERRIDE: 'Admin Override',
}
const SOURCE_TONE: Record<AttendanceSource, Tone> = { EMPLOYEE_PUNCH: 'neutral', SUPERVISOR_ENTRY: 'info', CLIENT_IMPORT: 'primary', ADMIN_OVERRIDE: 'warning' }
const SOURCE_ICON: Record<AttendanceSource, typeof UserRound> = { EMPLOYEE_PUNCH: UserRound, SUPERVISOR_ENTRY: UserCheck, CLIENT_IMPORT: FileSpreadsheet, ADMIN_OVERRIDE: UserCog }

/** How a day was recorded. Punch-derived days carry no source, so a day with a punch reads as an employee punch. */
export const sourceOf = (r: Pick<DayRow, 'source' | 'first_in'>): AttendanceSource | undefined => r.source ?? (r.first_in ? 'EMPLOYEE_PUNCH' : undefined)

export function SourceBadge({ row }: { row: Pick<DayRow, 'source' | 'first_in' | 'verified_at' | 'verification_note'> }) {
  const s = sourceOf(row)
  if (!s && !row.verified_at) return <span className="text-ink-muted">—</span>
  const Icon = s ? SOURCE_ICON[s] : undefined
  return (
    <span className="inline-flex flex-wrap items-center gap-1.5">
      {s && Icon && <Badge tone={SOURCE_TONE[s]}><Icon className="mr-1 size-3.5" aria-hidden />{SOURCE_LABEL[s]}</Badge>}
      {row.verified_at && <span title={row.verification_note ? `Verified: ${row.verification_note}` : `Verified ${fmtDate(row.verified_at)}`} className="inline-flex items-center gap-0.5 text-caption text-success"><BadgeCheck className="size-4" aria-label="Verified" />Verified</span>}
    </span>
  )
}

export const EDITABLE_STATUS: EntryStatus[] = ['PRESENT', 'HALF_DAY', 'ABSENT', 'WEEK_OFF']
const LOOKBACK_DAYS = 45

const makeSchema = (min: string | undefined, today: string) => z.object({
  employee_id: z.string().min(1, 'Choose the employee'),
  business_date: z.string().min(1, 'Pick the date')
    .refine((d) => d <= today, 'The date cannot be in the future')
    .refine((d) => !min || d >= min, `Supervisors can only enter the last ${LOOKBACK_DAYS} days; ask your admin for older dates`),
  status: z.enum(['PRESENT', 'HALF_DAY', 'ABSENT', 'WEEK_OFF'], { error: 'Choose a status' }),
  in_time: z.string().optional(),
  out_time: z.string().optional(),
  reason: z.string().trim().min(3, 'Give a reason (3 to 500 characters)').max(500, 'At most 500 characters'),
  client_reference: z.string().trim().max(200, 'At most 200 characters').optional(),
}).refine((v) => !v.in_time || !v.out_time || new Date(v.out_time) > new Date(v.in_time), { path: ['out_time'], message: 'Must be after the in time' })
type F = z.infer<ReturnType<typeof makeSchema>>

const iso = (local?: string) => (local ? new Date(local).toISOString() : null)
const localInput = (v?: string) => {
  if (!v) return ''
  const d = new Date(v)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`
}

/** Mark / correct one employee-day. `team` is a supervisor (direct reports, last 45 days); `admin` is unrestricted in the past. */
export function EntryDialog({ mode, onClose, initial }: { mode: 'team' | 'admin'; onClose: () => void; initial?: DayRow }) {
  const toast = useToast(); const qc = useQueryClient()
  const today = isoDate(new Date())
  const min = mode === 'team' ? isoDate(new Date(Date.now() - LOOKBACK_DAYS * 86400000)) : undefined
  const me = useQuery({ queryKey: ['employees', 'me'], queryFn: employeeApi.me, enabled: mode === 'team' })
  const team = useQuery({
    queryKey: ['employees', 'entry-picker', mode, me.data?.id],
    queryFn: () => employeeApi.list({ page_size: 100, status: 'ACTIVE', ...(mode === 'team' ? { supervisor_id: me.data!.id } : {}) }),
    enabled: !initial && (mode === 'admin' || !!me.data),
  })
  const [ask, setAsk] = useState<{ body: EntryInput; period: ClosedPeriod } | null>(null)
  const save = useMutation({
    mutationFn: async ({ body, choice }: { body: EntryInput; choice?: SettleChoice }) => {
      const r = await (mode === 'team' ? attendanceApi.teamEntry(body) : attendanceApi.adminEntry(body))
      if (!choice) return { r }
      // the day is saved at this point; a failed settlement leaves a pending adjustment, which we say plainly
      try { return { r, settled: await settle(choice, [{ employee_id: body.employee_id, date: body.business_date }]) } } catch (e) { return { r, failed: e } }
    },
    onSuccess: ({ r, settled, failed }) => {
      const done = r.action === 'ADD' ? 'Attendance recorded' : 'Attendance corrected'
      toast.success(settled ? `${done}; ${settled}` : done)
      if (failed) toast.error(failed)
      void qc.invalidateQueries({ queryKey: ['attendance'] }); onClose()
    },
    onError: toast.error,
  })
  const employees = useMemo(() => (team.data?.items ?? []).filter((e) => e.id !== me.data?.id).map((e) => ({ value: e.id, label: `${e.emp_code} · ${e.first_name} ${e.last_name ?? ''}`.trim() })), [team.data, me.data])
  const fields: FieldDef<F>[] = [
    initial
      ? { name: 'employee_id', label: 'Employee', kind: 'select', options: [{ value: initial.employee_id, label: `${initial.emp_code ?? ''} · ${initial.employee_name ?? ''}`.trim() }], disabled: true, full: true }
      : { name: 'employee_id', label: 'Employee', kind: 'select', options: employees, required: true, full: true, placeholder: team.isLoading ? 'Loading…' : 'Select employee…' },
    { name: 'business_date', label: 'Date', kind: 'date', required: true, hint: mode === 'team' ? `Last ${LOOKBACK_DAYS} days only` : 'Any past date', ...(initial && { disabled: true }) },
    { name: 'status', label: 'Status', kind: 'select', required: true, options: EDITABLE_STATUS.map((s) => ({ value: s, label: { PRESENT: 'Present', HALF_DAY: 'Half day', ABSENT: 'Absent', WEEK_OFF: 'Week off' }[s] })) },
    { name: 'in_time', label: 'In time', kind: 'datetime-local' },
    { name: 'out_time', label: 'Out time', kind: 'datetime-local' },
    { name: 'reason', label: 'Reason', kind: 'textarea', required: true, rows: 3, maxLength: 500, full: true },
    { name: 'client_reference', label: 'Client reference', kind: 'text', maxLength: 200, full: true },
  ]
  const fid = `entry-${mode}`
  return (
    <Modal open onClose={onClose} size="md" title={mode === 'team' ? (initial ? 'Correct attendance' : 'Mark attendance') : 'Admin attendance override'}
      footer={<><Button variant="text" onClick={onClose}>Cancel</Button><Button type="submit" form={fid} loading={save.isPending}>{initial ? 'Save correction' : 'Save'}</Button></>}>
      {mode === 'team' && <p className="mb-3 flex items-start gap-1.5 text-small text-ink-muted"><Building2 className="mt-0.5 size-4 shrink-0" aria-hidden />You can mark or correct direct reports for the last {LOOKBACK_DAYS} days ({fmtDate(min!)} to {fmtDate(today)}). A reason is recorded on the audit trail.</p>}
      {mode === 'admin' && <p className="mb-3 text-small text-ink-muted">Overrides any day up to today, with no look-back limit. The reason is recorded on the audit trail and on payroll recoveries.</p>}
      <FormBuilder<F> id={fid} hideActions columns={2} schema={useMemo(() => makeSchema(min, today), [min, today])} fields={fields}
        defaultValues={{ employee_id: initial?.employee_id ?? '', business_date: initial?.business_date ?? today, status: (EDITABLE_STATUS.includes(initial?.status as EntryStatus) ? initial!.status : 'PRESENT') as EntryStatus,
          in_time: localInput(initial?.first_in), out_time: localInput(initial?.last_out), reason: '', client_reference: initial?.client_reference ?? '' }}
        onSubmit={async (v) => {
          const body = { employee_id: v.employee_id, business_date: v.business_date, status: v.status, in_time: iso(v.in_time), out_time: iso(v.out_time), reason: v.reason.trim(), client_reference: v.client_reference?.trim() || undefined }
          const p = await attendanceApi.closedPeriod(body.business_date)
          if (p.closed) setAsk({ body, period: p as ClosedPeriod })
          else await save.mutateAsync({ body })
        }} />
      {ask && <SettlementPrompt period={ask.period} loading={save.isPending} onCancel={() => setAsk(null)} onConfirm={(choice) => save.mutate({ body: ask.body, choice })} />}
    </Modal>
  )
}

/** Quick verify of a direct report's day, with an optional note. */
export function VerifyDialog({ row, onClose }: { row: DayRow; onClose: () => void }) {
  const toast = useToast(); const qc = useQueryClient()
  const [note, setNote] = useState('')
  const verify = useMutation({
    mutationFn: () => attendanceApi.verifyDay({ employee_id: row.employee_id, business_date: row.business_date, note: note.trim() || undefined }),
    onSuccess: () => { toast.success('Attendance verified'); void qc.invalidateQueries({ queryKey: ['attendance'] }); onClose() },
    onError: toast.error,
  })
  return (
    <Modal open onClose={onClose} size="sm" title="Verify attendance"
      footer={<><Button variant="text" onClick={onClose}>Cancel</Button><Button loading={verify.isPending} onClick={() => verify.mutate()}>Verify</Button></>}>
      <p className="mb-4 text-small">Confirm that <strong>{row.employee_name}</strong> was <strong>{row.status.replace('_', ' ').toLowerCase()}</strong> on <strong>{fmtDate(row.business_date)}</strong>.</p>
      <Textarea label="Note (optional)" rows={2} maxLength={500} value={note} onChange={(e) => setNote(e.target.value)} />
    </Modal>
  )
}

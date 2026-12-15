import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { useEffect, useState } from 'react'
import { DataTable } from '@/components/data/DataTable'
import { Badge, StatusBadge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { Card, CardBody } from '@/components/ui/Card'
import { Checkbox } from '@/components/ui/Checkbox'
import { DatePicker } from '@/components/ui/DatePicker'
import { Input } from '@/components/ui/Input'
import { Select } from '@/components/ui/Select'
import { useToast } from '@/components/ui/Toast'
import { attNotifyApi, type NotifyLog, type NotifyRule, type Role } from '@/lib/api/attnotify'
import { fmtDate, fmtDateTime } from '@/lib/format'

const ROLE_LABEL: Record<Role, string> = { EMPLOYEE: 'Employee', SUPERVISOR: 'Supervisor', ADMIN: 'Admin' }
const DAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday']
const FREQ_LABEL: Record<string, string> = { DAILY: 'Every day', WEEKLY: 'Once a week', MONTHLY: 'Once a month' }
const STATUSES = ['PENDING', 'SENT', 'FAILED', 'SKIPPED']

/** Switch each attendance reminder and report on or off, choose when it goes out and who receives it. */
export function NotificationSettings() {
  const toast = useToast()
  const qc = useQueryClient()
  const q = useQuery({ queryKey: ['att-notify', 'rules'], queryFn: attNotifyApi.rules })
  const run = useMutation({
    mutationFn: attNotifyApi.run,
    onSuccess: (r) => { toast.success(`Checked now: ${r.queued} queued, ${r.skipped} skipped, ${r.duplicates} already sent`); void qc.invalidateQueries({ queryKey: ['att-notify', 'logs'] }) },
    onError: toast.error,
  })
  return (<div className="space-y-3">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <p className="max-w-3xl text-small text-ink-muted">Each notification is off until you switch it on, except late-arrival alerts. Times follow each employee's own shift; nothing is sent on weekly offs, public holidays or approved leave. A reminder goes to a person once per cycle.</p>
      <Button variant="outlined" loading={run.isPending} onClick={() => run.mutate()}>Check and send now</Button>
    </div>
    {(q.data?.items ?? []).map((r) => <RuleCard key={r.type} rule={r} />)}
  </div>)
}

function RuleCard({ rule }: { rule: NotifyRule }) {
  const toast = useToast()
  const qc = useQueryClient()
  const [f, setF] = useState(rule)
  useEffect(() => setF(rule), [rule])
  const dirty = JSON.stringify([f.enabled, f.frequency, f.send_time, f.offset_min, f.week_day, f.month_day, [...f.recipients].sort()]) !==
    JSON.stringify([rule.enabled, rule.frequency, rule.send_time, rule.offset_min, rule.week_day, rule.month_day, [...rule.recipients].sort()])
  const save = useMutation({
    mutationFn: () => attNotifyApi.saveRule(rule.type, { enabled: f.enabled, frequency: f.frequency, send_time: f.send_time, offset_min: f.offset_min, week_day: f.week_day, month_day: f.month_day, recipients: f.recipients }),
    onSuccess: () => { toast.success(`${rule.label} saved`); void qc.invalidateQueries({ queryKey: ['att-notify', 'rules'] }) },
    onError: toast.error,
  })
  const toggleRole = (r: Role, on: boolean) => setF({ ...f, recipients: on ? [...f.recipients, r] : f.recipients.filter((x) => x !== r) })
  const when = f.timing === 'SHIFT_START' ? 'minutes after the shift starts' : f.timing === 'SHIFT_END' ? 'minutes after the shift ends' : ''
  return (
    <Card><CardBody>
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2"><h3 className="text-h6 font-medium">{rule.label}</h3>{rule.is_default && <Badge>Default</Badge>}</div>
          <p className="mt-1 text-small text-ink-muted">{rule.description}</p>
        </div>
        <Checkbox variant="switch" label={<span className="text-small">{f.enabled ? 'On' : 'Off'}<span className="sr-only"> — {rule.label}</span></span>} checked={f.enabled} onChange={(e) => setF({ ...f, enabled: e.target.checked })} />
      </div>
      <div className="mt-3 grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {f.timing === 'CLOCK' && <>
          {rule.frequencies.length > 1 && <Select label="How often" placeholder={null} value={f.frequency} onChange={(e) => setF({ ...f, frequency: e.target.value })} options={rule.frequencies.map((x) => ({ value: x, label: FREQ_LABEL[x] ?? x }))} />}
          {f.frequency === 'WEEKLY' && <Select label="On" placeholder={null} value={String(f.week_day)} onChange={(e) => setF({ ...f, week_day: Number(e.target.value) })} options={DAYS.map((d, i) => ({ value: String(i), label: d }))} />}
          {f.frequency === 'MONTHLY' && <Select label="Day of month" placeholder={null} value={String(f.month_day)} onChange={(e) => setF({ ...f, month_day: Number(e.target.value) })} options={Array.from({ length: 28 }, (_, i) => ({ value: String(i + 1), label: String(i + 1) }))} />}
          <DatePicker kind="time" label="Send at" value={f.send_time} onChange={(e) => setF({ ...f, send_time: e.target.value })} />
          {rule.type === 'PENDING_APPROVAL' && <Input label="Only if waiting at least (minutes)" inputMode="numeric" value={String(f.offset_min)} onChange={(e) => setF({ ...f, offset_min: Number(e.target.value.replace(/\D/g, '')) || 0 })} />}
        </>}
        {(f.timing === 'SHIFT_START' || f.timing === 'SHIFT_END') && <Input label={`Send (${when})`} inputMode="numeric" value={String(f.offset_min)} onChange={(e) => setF({ ...f, offset_min: Number(e.target.value.replace(/\D/g, '')) || 0 })} hint="0 to 720 minutes" />}
        {f.timing === 'CHECK_IN' && <p className="self-end pb-2 text-small text-ink-muted">Sent as soon as the late check-in is seen.</p>}
      </div>
      <fieldset className="mt-3"><legend className="text-small font-medium">Send to</legend>
        <div className="mt-1 flex flex-wrap gap-x-6 gap-y-2">
          {rule.roles.map((r) => <Checkbox key={r} label={ROLE_LABEL[r]} checked={f.recipients.includes(r)} onChange={(e) => toggleRole(r, e.target.checked)} />)}
        </div>
      </fieldset>
      <div className="mt-3 flex items-center justify-end gap-3">
        {rule.updated_at && !rule.is_default && <span className="text-caption text-ink-muted">Saved {fmtDateTime(rule.updated_at)}</span>}
        <Button disabled={!dirty} loading={save.isPending} onClick={() => save.mutate()} aria-label={`Save ${rule.label}`}>Save</Button>
      </div>
    </CardBody></Card>
  )
}

/** Every reminder and report the engine decided on: recipient, channel, outcome and why. */
export function NotificationLog() {
  const [flt, setFlt] = useState({ from: '', to: '', type: '', status: '', q: '' })
  const [applied, setApplied] = useState(flt)
  const rules = useQuery({ queryKey: ['att-notify', 'rules'], queryFn: attNotifyApi.rules })
  const label = (t: string) => rules.data?.items.find((r) => r.type === t)?.label ?? t
  const q = useQuery({ queryKey: ['att-notify', 'logs', applied], queryFn: () => attNotifyApi.logs({ ...applied, limit: 200 }) })
  const cols: ColumnDef<NotifyLog, any>[] = [
    { accessorKey: 'created_at', header: 'Logged', cell: (c) => fmtDateTime(c.getValue<string>()), meta: { exportValue: (r: NotifyLog) => fmtDateTime(r.created_at) } },
    { accessorKey: 'notification_type', header: 'Notification', cell: (c) => label(c.getValue<string>()), meta: { filter: 'text', exportValue: (r: NotifyLog) => label(r.notification_type) } },
    { accessorKey: 'trigger_event', header: 'Triggered by' },
    { id: 'employee', header: 'Employee', accessorFn: (r) => (r.employee_name ? `${r.employee_name} (${r.emp_code})` : '—'), meta: { filter: 'text' } },
    { accessorKey: 'attendance_date', header: 'Attendance date', cell: (c) => fmtDate(c.getValue<string | null>()), meta: { exportValue: (r: NotifyLog) => fmtDate(r.attendance_date) } },
    { id: 'recipient', header: 'Recipient', accessorFn: (r) => `${r.recipient_email || 'no address'} · ${ROLE_LABEL[r.recipient_role]}`, meta: { filter: 'text' } },
    { accessorKey: 'channel', header: 'Channel' },
    { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
    { accessorKey: 'sent_at', header: 'Sent', cell: (c) => fmtDateTime(c.getValue<string | null>()), meta: { exportValue: (r: NotifyLog) => fmtDateTime(r.sent_at) } },
    { accessorKey: 'error_message', header: 'Note' },
  ]
  return (<div className="space-y-3">
    <form className="grid gap-3 sm:grid-cols-2 lg:grid-cols-6" onSubmit={(e) => { e.preventDefault(); setApplied(flt) }} aria-label="Filter the notification log">
      <DatePicker label="From" value={flt.from} onChange={(e) => setFlt({ ...flt, from: e.target.value })} />
      <DatePicker label="To" value={flt.to} onChange={(e) => setFlt({ ...flt, to: e.target.value })} />
      <Select label="Notification" placeholder="All" value={flt.type} onChange={(e) => setFlt({ ...flt, type: e.target.value })} options={(rules.data?.items ?? []).map((r) => ({ value: r.type, label: r.label }))} />
      <Select label="Status" placeholder="All" value={flt.status} onChange={(e) => setFlt({ ...flt, status: e.target.value })} options={STATUSES.map((s) => ({ value: s, label: s.charAt(0) + s.slice(1).toLowerCase() }))} />
      <Input label="Employee or recipient" value={flt.q} onChange={(e) => setFlt({ ...flt, q: e.target.value })} />
      <div className="flex items-end gap-2"><Button type="submit">Apply</Button>
        <Button type="button" variant="text" onClick={() => { const z = { from: '', to: '', type: '', status: '', q: '' }; setFlt(z); setApplied(z) }}>Clear</Button></div>
    </form>
    <p role="status" className="text-small text-ink-muted">{q.data ? `${q.data.total} notification${q.data.total === 1 ? '' : 's'}${q.data.total > q.data.items.length ? `, showing the latest ${q.data.items.length}` : ''}` : 'Loading…'}</p>
    <DataTable<NotifyLog> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName="Attendance notification log" emptyTitle="No notifications match" />
  </div>)
}
